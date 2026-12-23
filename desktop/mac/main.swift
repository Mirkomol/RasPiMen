import AppKit
import Combine
import SwiftUI
import WebKit

// MARK: - Connect screen

struct ConnectView: View {
    @ObservedObject var model: Model
    @State private var useEnglish = english

    var body: some View {
        VStack(spacing: 18) {
            Image(nsImage: NSApp.applicationIconImage).resizable().frame(width: 88, height: 88)
            Text("RasPiMen").font(.largeTitle.bold())
            content.frame(width: 340)
            if let error = model.error {
                Label(error, systemImage: "exclamationmark.circle")
                    .foregroundStyle(.red).textSelection(.enabled).frame(maxWidth: 420)
            }
        }
        .padding(40)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(nsColor: .windowBackgroundColor))
        .overlay(alignment: .topTrailing) {
            Button(useEnglish ? "Özbekcha" : "English") {
                useEnglish.toggle()
                english = useEnglish
            }
            .buttonStyle(.link).padding()
        }
    }

    @ViewBuilder private var content: some View {
        switch model.phase {
        case .idle:
            VStack(spacing: 12) {
                Text(L("Raspberry Pi manzili yoki SSH nomi", "Raspberry Pi address or SSH name")).foregroundStyle(.secondary)
                TextField("pi@raspberrypi.local", text: $model.target)
                    .textFieldStyle(.roundedBorder).controlSize(.large).onSubmit(model.connect)
                if !model.suggestions.isEmpty {
                    HStack {
                        ForEach(model.suggestions.prefix(5), id: \.self) { name in
                            Button(name) {
                                model.target = name
                                model.connect()
                            }
                        }
                    }
                }
                Button(action: model.connect) { Text(L("Ulanish", "Connect")).frame(maxWidth: .infinity) }
                    .buttonStyle(.borderedProminent).controlSize(.large).keyboardShortcut(.defaultAction)
            }
        case let .working(text):
            VStack(spacing: 12) {
                ProgressView()
                Text(text).foregroundStyle(.secondary)
                Button(L("Bekor qilish", "Cancel"), action: model.disconnect)
            }
        case let .needsInstall(current):
            VStack(spacing: 12) {
                Text(current == nil ? L("Pi’ga RasPiMen serveri örnatilmagan", "The RasPiMen server is not installed on the Pi")
                    : L("Pi’dagi server (\(current!)) ilova versiyasidan (\(model.bundledVersion)) farq qiladi yoki ishlamayapti", "The server on the Pi (\(current!)) differs from this app (\(model.bundledVersion)) or is not running"))
                    .font(.headline).multilineTextAlignment(.center)
                Text(L("Bu Pi’da root huquqi bilan doimiy ishlaydigan servis yaratadi. U Pi bilan birga ishga tushadi va uy tarmogʻida 8088-portda ham ochiladi.",
                       "This creates a permanent service on the Pi that runs as root. It starts with the Pi and is also reachable on the home network at port 8088."))
                    .foregroundStyle(.secondary).multilineTextAlignment(.center)
                Button(action: model.install) { Text(current == nil ? L("Örnatish", "Install") : L("Yangilash", "Update")).frame(maxWidth: .infinity) }
                    .buttonStyle(.borderedProminent).controlSize(.large)
                if current != nil { Button(L("Shu holicha davom etish", "Continue without updating"), action: model.skipUpdate) }
                Button(L("Bekor qilish", "Cancel"), action: model.disconnect)
            }
        case .connected:
            EmptyView()
        }
    }
}

// MARK: - Panel

@MainActor
final class Panel: NSObject, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate {
    let view: WKWebView
    private let model: Model
    private var downloads: [WKDownload: URL] = [:]

    init(model: Model) {
        self.model = model
        let config = WKWebViewConfiguration()
        // The panel starts in the language of this app; its own setting wins later.
        config.userContentController.addUserScript(WKUserScript(
            source: "if (!localStorage.getItem('lang')) localStorage.setItem('lang', '\(english ? "en" : "uz")')",
            injectionTime: .atDocumentStart, forMainFrameOnly: true))
        view = WKWebView(frame: .zero, configuration: config)
        super.init()
        view.navigationDelegate = self
        view.uiDelegate = self
        view.allowsBackForwardNavigationGestures = true
    }

    private func isPanel(_ url: URL) -> Bool {
        url.absoluteString == "about:blank" || (url.scheme == "http" && url.host == "127.0.0.1" && url.port == model.ssh?.localPort)
    }

    /// Other pages open in the browser. Links to apps on the Pi point to this
    /// Mac's end of the tunnel, so they get the Pi's real address.
    private func openOutside(_ url: URL) {
        guard url.scheme == "http" || url.scheme == "https" else { return }
        var parts = URLComponents(url: url, resolvingAgainstBaseURL: false)
        if url.host == "127.0.0.1", let address = model.ssh?.address { parts?.host = address }
        if let result = parts?.url { NSWorkspace.shared.open(result) }
    }

    func webView(_: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
        guard let url = action.request.url else { return .cancel }
        if isPanel(url) { return action.shouldPerformDownload ? .download : .allow }
        openOutside(url)
        return .cancel
    }

    func webView(_: WKWebView, decidePolicyFor response: WKNavigationResponse) async -> WKNavigationResponsePolicy {
        let kind = (response.response as? HTTPURLResponse)?.value(forHTTPHeaderField: "Content-Disposition") ?? ""
        return kind.hasPrefix("attachment") || !response.canShowMIMEType ? .download : .allow
    }

    func webView(_: WKWebView, createWebViewWith _: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures _: WKWindowFeatures) -> WKWebView? {
        if let url = action.request.url { openOutside(url) }
        return nil
    }

    func webView(_: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters, initiatedByFrame _: WKFrameInfo) async -> [URL]? {
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = parameters.allowsMultipleSelection
        return await panel.begin() == .OK ? panel.urls : nil
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { webView.reload() }
    func webView(_: WKWebView, navigationAction _: WKNavigationAction, didBecome download: WKDownload) { download.delegate = self }
    func webView(_: WKWebView, navigationResponse _: WKNavigationResponse, didBecome download: WKDownload) { download.delegate = self }

    func download(_ download: WKDownload, decideDestinationUsing _: URLResponse, suggestedFilename name: String) async -> URL? {
        let folder = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask)[0]
        var url = folder.appending(path: name)
        var number = 1
        while FileManager.default.fileExists(atPath: url.path) { // never replaces a file
            number += 1
            url = folder.appending(path: "\(number)-\(name)")
        }
        downloads[download] = url
        return url
    }

    func downloadDidFinish(_ download: WKDownload) {
        if let url = downloads.removeValue(forKey: download) { NSWorkspace.shared.activateFileViewerSelecting([url]) }
    }

    func download(_ download: WKDownload, didFailWithError error: Error, resumeData _: Data?) {
        downloads[download] = nil
        NSAlert(error: error).runModal()
    }
}

// MARK: - Application

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private let model = Model()
    private var window: NSWindow!
    private var panel: Panel?
    private var watchers: Set<AnyCancellable> = []

    func applicationDidFinishLaunching(_: Notification) {
        NSApp.mainMenu = menu()
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1280, height: 820),
                          styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
        window.title = "RasPiMen"
        window.minSize = NSSize(width: 480, height: 560)
        window.isReleasedWhenClosed = false
        window.center()
        window.setFrameAutosaveName("main")
        showConnect()
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)

        model.$page.removeDuplicates().dropFirst().receive(on: DispatchQueue.main).sink { [weak self] in self?.show($0) }.store(in: &watchers)
        model.$reconnecting.receive(on: DispatchQueue.main).sink { [weak self] waiting in
            guard let self else { return }
            window.subtitle = waiting ? L("qayta ulanmoqda…", "reconnecting…") : model.page == nil ? "" : model.target
        }.store(in: &watchers)
        if !model.target.isEmpty { model.connect() }
    }

    private func showConnect() {
        panel = nil
        window.contentView = NSHostingView(rootView: ConnectView(model: model))
    }

    private func show(_ page: URL?) {
        window.subtitle = page == nil ? "" : model.target
        guard let page else { return showConnect() }
        let panel = Panel(model: model)
        self.panel = panel
        window.contentView = panel.view
        panel.view.load(URLRequest(url: page))
    }

    func applicationShouldTerminateAfterLastWindowClosed(_: NSApplication) -> Bool { true }
    func applicationWillTerminate(_: Notification) { model.ssh?.close() }

    @objc private func changePi() { model.disconnect() }
    @objc private func reload() { panel?.view.reload() }

    private func menu() -> NSMenu {
        let main = NSMenu()
        func add(_ title: String, _ items: [NSMenuItem]) {
            let item = NSMenuItem()
            item.submenu = NSMenu(title: title)
            items.forEach { item.submenu?.addItem($0) }
            main.addItem(item)
        }
        func item(_ title: String, _ action: Selector, _ key: String, _ target: AnyObject? = nil) -> NSMenuItem {
            let i = NSMenuItem(title: title, action: action, keyEquivalent: key)
            i.target = target
            return i
        }
        add("RasPiMen", [
            item(L("RasPiMen haqida", "About RasPiMen"), #selector(NSApplication.orderFrontStandardAboutPanel(_:)), ""),
            item(L("Boshqa Pi’ga ulanish", "Connect to another Pi"), #selector(changePi), "n", self),
            .separator(),
            item(L("Chiqish", "Quit"), #selector(NSApplication.terminate(_:)), "q"),
        ])
        add(L("Tahrir", "Edit"), [
            item(L("Bekor qilish", "Undo"), Selector(("undo:")), "z"), item(L("Qaytarish", "Redo"), Selector(("redo:")), "Z"), .separator(),
            item(L("Kesish", "Cut"), #selector(NSText.cut(_:)), "x"), item(L("Nusxalash", "Copy"), #selector(NSText.copy(_:)), "c"),
            item(L("Qöyish", "Paste"), #selector(NSText.paste(_:)), "v"), item(L("Hammasini belgilash", "Select All"), #selector(NSText.selectAll(_:)), "a"),
        ])
        add(L("Körinish", "View"), [item(L("Sahifani yangilash", "Reload"), #selector(reload), "r", self)])
        add(L("Oyna", "Window"), [
            item(L("Yigʻish", "Minimize"), #selector(NSWindow.performMiniaturize(_:)), "m"), item(L("Yopish", "Close"), #selector(NSWindow.performClose(_:)), "w"),
        ])
        return main
    }
}

// MARK: - Start

/// ssh starts this program again whenever it needs an answer from the user.
@MainActor
func answerSSH() -> Never {
    let prompt = CommandLine.arguments.dropFirst().joined(separator: " ")
    NSApplication.shared.setActivationPolicy(.accessory)
    if prompt.contains("(yes/no") {
        let alert = NSAlert()
        alert.messageText = L("Bu Pi’ga birinchi marta ulanyapsiz", "This is your first connection to this Pi")
        alert.informativeText = prompt
        alert.addButton(withTitle: L("Bekor qilish", "Cancel"))
        alert.addButton(withTitle: L("Ishonaman, ulanish", "Trust and connect"))
        NSApp.activate(ignoringOtherApps: true)
        print(alert.runModal() == .alertSecondButtonReturn ? "yes" : "no")
        exit(0)
    }
    guard let secret = askSecret(prompt) else { exit(1) }
    print(secret)
    exit(0)
}

MainActor.assumeIsolated {
    if ProcessInfo.processInfo.environment["RASPIMEN_ASKPASS"] != nil { answerSSH() }
    let app = NSApplication.shared
    let delegate = AppDelegate()
    app.delegate = delegate
    app.setActivationPolicy(.regular)
    withExtendedLifetime(delegate) { app.run() } // NSApplication keeps only a weak reference
}
