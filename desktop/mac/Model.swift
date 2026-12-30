import AppKit
import Foundation

/// The interface language, Uzbek unless English is chosen.
var english: Bool {
    get { UserDefaults.standard.string(forKey: "lang") == "en" }
    set { UserDefaults.standard.set(newValue ? "en" : "uz", forKey: "lang") }
}

func L(_ uz: String, _ en: String) -> String { english ? en : uz }

@MainActor
final class Model: ObservableObject {
    enum Phase: Equatable {
        case idle
        case working(String)
        case needsInstall(current: String?) // the version on the Pi, nil when missing
        case connected
    }

    @Published var phase = Phase.idle
    @Published var error: String?
    @Published var target = UserDefaults.standard.string(forKey: "target") ?? ""
    @Published var reconnecting = false
    /// Set when the panel should be loaded; contains a one-time sign-in ticket.
    @Published var page: URL?

    private(set) var ssh: SSH?
    private var sudoPassword: String?
    private var attempt: Task<Void, Never>?

    let bundledVersion = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""

    /// Names from ~/.ssh/config, offered as suggestions.
    let suggestions: [String] = {
        let path = FileManager.default.homeDirectoryForCurrentUser.appending(path: ".ssh/config")
        let text = (try? String(contentsOf: path, encoding: .utf8)) ?? ""
        return text.split(separator: "\n").flatMap { line -> [String] in
            let words = line.split(whereSeparator: { $0 == " " || $0 == "\t" || $0 == "=" }).map(String.init)
            guard words.first?.lowercased() == "host" else { return [] }
            return words.dropFirst().filter { !$0.contains("*") && !$0.contains("?") && !$0.hasPrefix("!") && $0 != "github.com" }
        }
    }()

    func connect() {
        let name = target.trimmingCharacters(in: .whitespaces)
        guard SSH.isValid(name) else {
            error = L("Pi manzilini kiriting, masalan pi@raspberrypi.local", "Enter the address of the Pi, for example pi@raspberrypi.local")
            return
        }
        target = name
        start {
            self.phase = .working(L("Pi’ga ulanmoqda…", "Connecting to the Pi…"))
            self.ssh?.close()
            let ssh = SSH(target: name, localPort: Self.freePort())
            self.ssh = ssh
            try await ssh.open(interactive: true)
            UserDefaults.standard.set(name, forKey: "target")
            ssh.onClose = { [weak self] in self?.lost() }
            let found = try await ssh.run("/usr/local/bin/raspimen version 2>/dev/null; systemctl is-active raspimen").text.split(separator: "\n").map(String.init)
            // Without the program the only line is the service state.
            let version = found.count > 1 ? found[0] : nil
            // A newer version on the Pi stays; installing ours would be a step back.
            let recent = version.map { $0.compare(self.bundledVersion, options: .numeric) != .orderedAscending } ?? false
            if recent, found.last == "active" {
                try await self.showPanel()
            } else {
                self.phase = .needsInstall(current: version)
            }
        }
    }

    func install() {
        start {
            guard let ssh = self.ssh else { return }
            self.phase = .working(L("Pi’ga örnatilmoqda…", "Installing on the Pi…"))
            let machine = try await ssh.run("getconf LONG_BIT; uname -m").text
            let asset = machine == "64\naarch64" ? "raspimen-linux-arm64" : "raspimen-linux-armv6"
            guard machine.contains("aarch64") || machine.contains("armv"),
                  let program = Bundle.main.url(forResource: asset, withExtension: nil),
                  let script = Bundle.main.url(forResource: "install", withExtension: "sh")
            else { throw Failure(message: L("Bu qurilma Raspberry Pi emas: \(machine)", "This device is not a Raspberry Pi: \(machine)")) }

            let folder = try await self.must(ssh.run("mktemp -d /tmp/raspimen.XXXXXXXX"))
            guard folder.range(of: "^/tmp/raspimen\\.[A-Za-z0-9]{8}$", options: .regularExpression) != nil else {
                throw Failure(message: folder)
            }
            _ = try await self.must(ssh.run("cat > \(folder)/raspimen", input: Data(contentsOf: program)))
            _ = try await self.must(ssh.run("cat > \(folder)/install.sh", input: Data(contentsOf: script)))
            let result = try await self.sudo("sh \(folder)/install.sh \(folder)/raspimen")
            _ = try? await ssh.run("rm -f \(folder)/raspimen \(folder)/install.sh; rmdir \(folder)")
            _ = try self.must(result)
            try await self.showPanel()
        }
    }

    /// Continues with an older version on the Pi.
    func skipUpdate() { start { try await self.showPanel() } }

    func disconnect() {
        attempt?.cancel()
        ssh?.close()
        ssh = nil
        sudoPassword = nil
        reconnecting = false
        page = nil
        error = nil
        phase = .idle
    }

    private func start(_ work: @escaping () async throws -> Void) {
        attempt?.cancel()
        error = nil
        attempt = Task {
            do { try await work() } catch {
                if Task.isCancelled { return }
                self.ssh?.close()
                self.error = error.localizedDescription
                self.phase = .idle
            }
        }
    }

    private func showPanel() async throws {
        guard let ssh else { return }
        phase = .working(L("Panel ochilmoqda…", "Opening the panel…"))
        let ticket = try must(await sudo("/usr/local/bin/raspimen ticket"))
        page = URL(string: "http://127.0.0.1:\(ssh.localPort)/#ticket=\(ticket)")
        phase = .connected
    }

    /// The panel keeps its session, so only the tunnel has to come back, for
    /// example after sleep or a restart of the Pi.
    private func lost() {
        guard phase == .connected, let old = ssh else {
            ssh?.close()
            error = L("Pi bilan aloqa uzildi", "The connection to the Pi was lost")
            phase = .idle
            return
        }
        reconnecting = true
        attempt?.cancel()
        attempt = Task {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(3))
                if Task.isCancelled { return }
                let next = SSH(target: old.target, localPort: old.localPort)
                do {
                    try await next.open(interactive: false)
                    if Task.isCancelled { return next.close() }
                    next.onClose = { [weak self] in self?.lost() }
                    ssh = next
                    reconnecting = false
                    return
                } catch { next.close() }
            }
        }
    }

    private func must(_ output: Output) throws -> String {
        guard output.status == 0 else { throw Failure(message: output.error.isEmpty ? output.text : output.error) }
        return output.text
    }

    private func sudo(_ command: String) async throws -> Output {
        guard let ssh else { throw Failure(message: "not connected") }
        if try await ssh.run("sudo -n true").status == 0 { return try await ssh.run("sudo -n \(command)") }
        if sudoPassword == nil {
            sudoPassword = askSecret(L("Pi’dagi foydalanuvchi parolingiz (sudo uchun)", "Your user password on the Pi (for sudo)"))
        }
        guard let password = sudoPassword else { throw Failure(message: L("Bekor qilindi", "Cancelled")) }
        let input = Data((password + "\n").utf8)
        if try await ssh.run("sudo -S -p '' true", input: input).status != 0 {
            sudoPassword = nil
            throw Failure(message: L("Parol notögʻri yoki foydalanuvchida sudo huquqi yöq", "The password is wrong or the user may not use sudo"))
        }
        return try await ssh.run("sudo -S -p '' \(command)", input: input)
    }

    /// Prefers a fixed port, because the panel stores its settings per address.
    private static func freePort() -> Int {
        for port in 48088 ... 48107 {
            let fd = socket(AF_INET, SOCK_STREAM, 0)
            defer { close(fd) }
            var yes: Int32 = 1
            setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &yes, socklen_t(MemoryLayout<Int32>.size))
            var address = sockaddr_in()
            address.sin_family = sa_family_t(AF_INET)
            address.sin_port = in_port_t(port).bigEndian
            address.sin_addr.s_addr = inet_addr("127.0.0.1")
            let bound = withUnsafePointer(to: &address) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
            }
            if bound == 0 { return port }
        }
        return 48088
    }
}

/// Shows a password dialog; returns nil when it is cancelled.
func askSecret(_ prompt: String) -> String? {
    let alert = NSAlert()
    alert.messageText = "RasPiMen"
    alert.informativeText = prompt
    let field = NSSecureTextField(frame: NSRect(x: 0, y: 0, width: 260, height: 24))
    alert.accessoryView = field
    alert.addButton(withTitle: "OK")
    alert.addButton(withTitle: L("Bekor qilish", "Cancel"))
    alert.window.initialFirstResponder = field
    NSApp.activate(ignoringOtherApps: true)
    return alert.runModal() == .alertFirstButtonReturn ? field.stringValue : nil
}
