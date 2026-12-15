import AppKit
import UserNotifications

struct Notice: Decodable {
    let Sender, URL, ID, Warning: String
    let Port: Int
}

struct Link {
    let id: String
    let sender: String
    let port: Int
    let warning: String
    let raw: String
    let url: URL
    let expires = Date().addingTimeInterval(600)
}

final class Receiver: NSObject, NSApplicationDelegate, UNUserNotificationCenterDelegate {
    let center = UNUserNotificationCenter.current()
    let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    let menuIcon: NSImage? = {
        guard let url = Bundle.main.url(forResource: "icon-small", withExtension: "svg"),
              let image = NSImage(contentsOf: url) else { return nil }
        image.size = NSSize(width: 18, height: 18)
        image.accessibilityDescription = "Teleopen"
        return image
    }()
    var links = [Link]()
    var connected = false
    var needsKeychain = false
    var authorizing = false
    var core: URL {
        Bundle.main.executableURL!.deletingLastPathComponent().appendingPathComponent("teleopen-core")
    }
    var child: Process?
    var control: FileHandle?
    var stopping = false
    var alerts = false
    var statusFile: URL {
        FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Caches/local.teleopen/status")
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        center.delegate = self
        let actions = ["Open","Copy","Ignore"].map {
            UNNotificationAction(identifier: $0, title: $0, options: [])
        }
        center.setNotificationCategories([UNNotificationCategory(identifier: "LINK", actions: actions,
            intentIdentifiers: [], options: [.customDismissAction])])
        center.removeAllDeliveredNotifications()
        center.requestAuthorization(options: [.alert]) { granted, _ in
            DispatchQueue.main.async { self.alerts = granted; self.refresh() }
        }
        Timer.scheduledTimer(withTimeInterval: 15, repeats: true) { _ in
            DispatchQueue.main.async {
                let expired = self.links.filter { $0.expires <= Date() }
                self.center.removeDeliveredNotifications(withIdentifiers: expired.map(\.id))
                self.links.removeAll { $0.expires <= Date() }
                self.refresh()
            }
        }
        refresh()
        startReceiver()
    }

    func refresh() {
        let state = connected ? "Receiver active" : (needsKeychain ? "Keychain access required" : "Starting receiver…")
        item.button?.image = menuIcon ?? NSImage(systemSymbolName: "link", accessibilityDescription: "Teleopen")
        item.button?.appearsDisabled = !connected
        item.button?.title = links.isEmpty ? (connected ? "" : "…") : " \(links.count)"
        item.button?.toolTip = "Teleopen · " + state
        let menu = NSMenu()
        menu.addItem(withTitle: state, action: nil, keyEquivalent: "")
        if needsKeychain && !authorizing {
            menu.addItem(withTitle: "Authorize Keychain Access…", action: #selector(authorize), keyEquivalent: "").target = self
        }
        if !alerts {
            menu.addItem(withTitle: "Allow notifications…", action: #selector(settings), keyEquivalent: "").target = self
        }
        for link in links {
            menu.addItem(.separator())
            menu.addItem(withTitle: link.sender + " · " + String((link.url.host ?? "").prefix(72)) + (link.port == 0 ? "" : " ↩ \(link.port)"), action: nil, keyEquivalent: "")
            if !link.warning.isEmpty {
                menu.addItem(withTitle: link.warning, action: nil, keyEquivalent: "")
            }
            for name in ["Open","Copy","Ignore"] {
                let action = menu.addItem(withTitle: name, action: #selector(selectItem(_:)), keyEquivalent: "")
                action.target = self
                action.representedObject = link.id
            }
        }
        menu.addItem(.separator())
        menu.addItem(withTitle: "Quit Teleopen", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        item.menu = menu
        let status = "connected=\(connected) pending=\(links.count) alerts=\(alerts)\n"
        try? FileManager.default.createDirectory(at: statusFile.deletingLastPathComponent(), withIntermediateDirectories: true)
        try? status.write(to: statusFile, atomically: true, encoding: .utf8)
    }

    @objc func authorize() {
        guard !authorizing else { return }
        authorizing = true
        refresh()
        let process = Process()
        process.executableURL = core
        process.arguments = ["authorize"]
        process.terminationHandler = { task in
            DispatchQueue.main.async {
                self.authorizing = false
                self.refresh()
                if task.terminationStatus != 0 && !self.connected {
                    let alert = NSAlert()
                    alert.messageText = "Keychain access was not restored"
                    alert.informativeText = "Unlock your keychain and choose Always Allow when prompted. Your pairing has not changed."
                    alert.runModal()
                }
            }
        }
        do { try process.run() } catch { authorizing = false; refresh() }
    }

    @objc func settings() {
        NSWorkspace.shared.open(URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension")!)
    }
    @objc func selectItem(_ sender: NSMenuItem) {
        if let id = sender.representedObject as? String { act(id, sender.title) }
    }
    func act(_ id: String, _ action: String) {
        guard let link = links.first(where: { $0.id == id }), link.expires > Date() else { return }
        if link.port > 0 && action != UNNotificationDefaultActionIdentifier {
            let cmd = (action == "Open" || action == "Copy") ? "go" : "stop"
            guard let control else { NSSound.beep(); return }
            do { try control.write(contentsOf: Data("\(cmd) \(id)\n".utf8)) }
            catch { NSSound.beep(); return }
        }
        switch action {
        case "Open":
            if !NSWorkspace.shared.open(link.url) { NSSound.beep(); return }
        case "Copy":
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(link.raw, forType: .string)
        case UNNotificationDefaultActionIdentifier:
            item.button?.performClick(nil)
            return
        default: break
        }
        center.removeDeliveredNotifications(withIdentifiers: [id])
        links.removeAll { $0.id == id }
        refresh()
    }
    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
        withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void) { done([.banner,.list]) }
    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
        withCompletionHandler done: @escaping () -> Void) {
        DispatchQueue.main.async {
            self.act(response.notification.request.identifier, response.actionIdentifier)
            done()
        }
    }

    func receive(_ line: String) -> Bool {
        guard let notice = try? JSONDecoder().decode(Notice.self, from: Data(line.utf8)) else { return false }
        let raw = notice.URL
        guard connected, links.count < 12, raw.utf8.count <= 32768,
              let url = URL(string: raw, encodingInvalidCharacters: false),
              ["https","http"].contains(url.scheme?.lowercased() ?? ""),
              let host = url.host, !host.isEmpty, url.user == nil, url.password == nil else { return false }
        let link = Link(id: notice.ID, sender: notice.Sender, port: notice.Port, warning: notice.Warning, raw: raw, url: url)
        links.insert(link, at: 0)
        refresh()
        let content = UNMutableNotificationContent()
        content.title = notice.Sender + " · Link received"
        content.body = (link.warning.isEmpty ? "" : link.warning + "\n") + String(host.prefix(128)) + (notice.Port == 0 ? "" : " · Callback \(notice.Port)")
        content.categoryIdentifier = "LINK"
        center.add(UNNotificationRequest(identifier: link.id, content: content, trigger: nil))
        return true
    }

    func startReceiver() {
        guard !stopping else { return }
        let process = Process(), input = Pipe(), output = Pipe()
        process.executableURL = core
        process.arguments = ["receive", "--stdio"]
        control = input.fileHandleForWriting
        process.standardInput = input
        process.standardOutput = output
        child = process
        do { try process.run() } catch { retry(); return }
        DispatchQueue.global().async {
            var buffer = Data()
            let reader = output.fileHandleForReading
            let writer = input.fileHandleForWriting
            loop: while true {
                let chunk = reader.availableData
                if chunk.isEmpty { break }
                buffer.append(chunk)
                while let end = buffer.firstIndex(of: 10) {
                    guard let line = String(data: buffer[..<end], encoding: .utf8) else { break loop }
                    buffer.removeSubrange(...end)
                    if line == "keychain-required" {
                        DispatchQueue.main.sync { self.needsKeychain = true; self.refresh() }
                        continue
                    }
                    if line == "ready" {
                        DispatchQueue.main.sync { self.needsKeychain = false; self.connected = true; self.refresh() }
                        continue
                    }
                    let ok = DispatchQueue.main.sync { self.receive(line) }
                    do { try writer.write(contentsOf: Data((ok ? "ok\n" : "no\n").utf8)) } catch { break loop }
                }
                if buffer.count > 210000 { break }
            }
            try? writer.close()
            if process.isRunning { process.terminate() }
            process.waitUntilExit()
            DispatchQueue.main.async { self.retry() }
        }
    }
    func retry() {
        connected = false
        control = nil
        center.removeDeliveredNotifications(withIdentifiers: links.filter { $0.port > 0 }.map(\.id))
        links.removeAll { $0.port > 0 }
        refresh()
        DispatchQueue.main.asyncAfter(deadline: .now()+15) { self.startReceiver() }
    }
    func applicationWillTerminate(_ notification: Notification) {
        stopping = true
        if let p = child, p.isRunning { p.terminate() }
        center.removeAllDeliveredNotifications()
        try? FileManager.default.removeItem(at: statusFile)
    }
}
signal(SIGPIPE, SIG_IGN)
let app = NSApplication.shared
let receiver = Receiver()
app.delegate = receiver
app.run()
