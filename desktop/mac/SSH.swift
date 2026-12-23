import Foundation

struct Output {
    let status: Int32
    let text: String
    let error: String
}

struct Failure: LocalizedError {
    let message: String
    var errorDescription: String? { message }
}

/// Runs a program without a shell and collects its output.
func execute(_ path: String, _ arguments: [String], input: Data = Data(), environment: [String: String] = [:]) async throws -> Output {
    try await withCheckedThrowingContinuation { done in
        DispatchQueue.global().async {
            let process = Process()
            process.executableURL = URL(fileURLWithPath: path)
            process.arguments = arguments
            process.environment = ProcessInfo.processInfo.environment.merging(environment) { $1 }
            let stdin = Pipe(), stdout = Pipe(), stderr = Pipe()
            process.standardInput = stdin
            process.standardOutput = stdout
            process.standardError = stderr
            do { try process.run() } catch { return done.resume(throwing: error) }

            // All three pipes move at once; otherwise a full one would block.
            let group = DispatchGroup()
            var errors = Data()
            DispatchQueue.global().async(group: group) {
                try? stdin.fileHandleForWriting.write(contentsOf: input)
                try? stdin.fileHandleForWriting.close()
            }
            DispatchQueue.global().async(group: group) { errors = stderr.fileHandleForReading.readDataToEndOfFile() }
            let output = stdout.fileHandleForReading.readDataToEndOfFile()
            group.wait()
            process.waitUntilExit()
            func text(_ d: Data) -> String { String(decoding: d, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines) }
            done.resume(returning: Output(status: process.terminationStatus, text: text(output), error: text(errors)))
        }
    }
}

/// Collects output that arrives on a background thread.
private final class Log: @unchecked Sendable {
    private let lock = NSLock()
    private var data = Data()
    func append(_ chunk: Data) { lock.withLock { data.append(chunk) } }
    var text: String { lock.withLock { String(decoding: data, as: UTF8.self) }.trimmingCharacters(in: .whitespacesAndNewlines) }
}

/// One SSH connection that carries the panel's tunnel and all commands. It uses
/// the system's ssh, so existing keys, aliases and Tailscale names keep working.
final class SSH: @unchecked Sendable {
    let target: String
    let localPort: Int
    /// The address that answered. Links to apps on the Pi are opened with it.
    private(set) var address = ""
    var onClose: (() -> Void)?

    private let socket = NSTemporaryDirectory() + "rpm-\(UInt32.random(in: 0 ... .max))"
    private var master: Process?
    private let lifeline = Pipe()
    private var route: [String] = []

    static let program = "/usr/bin/ssh"

    init(target: String, localPort: Int) {
        self.target = target
        self.localPort = localPort
    }

    static func isValid(_ target: String) -> Bool {
        !target.isEmpty && !target.hasPrefix("-") && target.rangeOfCharacter(from: .whitespacesAndNewlines) == nil
    }

    /// Finds an address that answers. With Tailscale off, a Tailscale name is
    /// replaced by its home network name, still checked against the same host key.
    private func findRoute() async throws {
        let config = try await execute(Self.program, ["-G", "--", target]).text
        func option(_ name: String) -> String? {
            config.split(separator: "\n").first { $0.hasPrefix(name + " ") }.map { String($0.dropFirst(name.count + 1)) }
        }
        let host = option("hostname") ?? target
        let port = option("port") ?? "22"
        address = host
        route = []
        // A proxy or jump host cannot be tested directly.
        if option("proxyjump") != nil || option("proxycommand") != nil { return }
        if await answers(host, port) { return }
        if host.hasSuffix(".ts.net"), let name = host.split(separator: ".").first {
            let local = "\(name).local"
            if await answers(local, port) {
                address = local
                route = ["-o", "HostName=\(local)", "-o", "HostKeyAlias=\(option("hostkeyalias") ?? host)", "-o", "StrictHostKeyChecking=yes"]
                return
            }
        }
        throw Failure(message: L("\(host) javob bermadi. Pi yoniqligini va Mac shu tarmoqda yoki Tailscale yoqilganini tekshiring.",
                                 "\(host) did not answer. Check that the Pi is on, and that this Mac is on the same network or Tailscale is running."))
    }

    private func answers(_ host: String, _ port: String) async -> Bool {
        (try? await execute("/usr/bin/nc", ["-z", "-G", "3", "-w", "3", host, port]).status) == 0
    }

    func open(interactive: Bool) async throws {
        try await findRoute()
        let process = Process()
        process.executableURL = URL(fileURLWithPath: Self.program)
        process.arguments = [
            "-M", "-T", "-S", socket,
            "-o", "ControlPersist=no", "-o", "ExitOnForwardFailure=yes", "-o", "ConnectTimeout=8",
            "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=3",
            "-o", "BatchMode=\(interactive ? "no" : "yes")",
            "-L", "127.0.0.1:\(localPort):127.0.0.1:8088",
        ] + route + ["--", target, "cat"]
        // ssh asks for passwords and new host keys through this app's own dialogs.
        process.environment = ProcessInfo.processInfo.environment.merging([
            "SSH_ASKPASS": Bundle.main.executablePath ?? "", "SSH_ASKPASS_REQUIRE": "force", "RASPIMEN_ASKPASS": "1",
        ]) { $1 }
        let stderr = Pipe()
        // The remote "cat" ends when this pipe closes. So if the app crashes or is
        // killed, ssh ends too instead of staying behind.
        process.standardInput = lifeline
        process.standardOutput = FileHandle.nullDevice
        process.standardError = stderr
        let log = Log()
        stderr.fileHandleForReading.readabilityHandler = { handle in
            let chunk = handle.availableData
            if chunk.isEmpty { handle.readabilityHandler = nil }
            log.append(chunk)
        }
        try process.run()
        master = process
        while process.isRunning {
            if try await execute(Self.program, ["-S", socket, "-O", "check", "--", target]).status == 0 {
                process.terminationHandler = { [weak self] _ in DispatchQueue.main.async { self?.onClose?() } }
                if !process.isRunning { break }
                return
            }
            try await Task.sleep(for: .milliseconds(250))
        }
        let reason = log.text
        throw Failure(message: reason.isEmpty ? L("SSH ulanishi yopildi", "The SSH connection was closed") : reason)
    }

    /// Runs a command on the Pi over the open connection.
    func run(_ command: String, input: Data = Data()) async throws -> Output {
        try await execute(Self.program, ["-S", socket, "-o", "ControlMaster=no", "-o", "BatchMode=yes"] + route + ["--", target, command], input: input)
    }

    func close() {
        onClose = nil
        master?.terminationHandler = nil
        master?.terminate()
        master = nil
    }
}
