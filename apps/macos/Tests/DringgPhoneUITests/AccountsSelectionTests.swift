import AppKit
import DringgAppCore
import DringgKit
import SwiftUI
import Testing
@testable import DringgPhoneUI

@Suite(.serialized) @MainActor
struct AccountsSelectionTests {
    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
    private func tablePlaceholder(_ host: NSView) -> NSResponder? { descendants(host).compactMap { $0 as? NSTableView }.first }
    private func settle() { RunLoop.main.run(until: Date().addingTimeInterval(0.2)) }
    private func selectNextRowByKeyboard(in table: NSTableView, window: NSWindow) throws {
        let key = String(UnicodeScalar(NSDownArrowFunctionKey)!)
        let event = try #require(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: window.windowNumber, context: nil, characters: key, charactersIgnoringModifiers: key, isARepeat: false, keyCode: 125))
        table.keyDown(with: event); settle()
    }

    /// SwiftPM is not a foreground GUI app: send native keyboard selection and accessibility switch actions.
    /// Actual pointer gesture arbitration and toolbar actions are checked separately in the bundled GUI fixture.
    @Test(arguments: [false, true])
    func nativeKeyboardSelectionAndSwitchActionsPreserveProfileScope(_ dark: Bool) async throws {
        _ = NSApplication.shared
        let engine = ContactsTestEngine(), store = AppStore(factory: { engine })
        await store.start()
        for user in ["fixture-alice", "fixture-bob"] {
            #expect(await store.saveAccount(StoredAccount(username: user, domain: "pbx.example", enabled: user == "fixture-bob"), password: nil) == nil)
        }
        let host = NSHostingView(rootView: AccountsPane(store: store, editRequest: .constant(nil)).frame(width: 480)
            .background(Color.dg.bg).environment(\.colorScheme, dark ? .dark : .light))
        let window = SelectionTestWindow(contentRect: CGRect(x: 0, y: 0, width: 480, height: 380), styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.contentView = host
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.orderFront(nil); host.layoutSubtreeIfNeeded(); settle()
        defer { window.forcedKey = false; window.orderOut(nil); window.close() }
        let table = try #require(descendants(host).compactMap { $0 as? NSTableView }.first)
        #expect(table.numberOfRows == 2 && table.selectedRowIndexes.isEmpty)
        let row = dark ? 1 : 0
        for _ in 0...row { try selectNextRowByKeyboard(in: table, window: window) }
        #expect(table.selectedRowIndexes == IndexSet(integer: row))
        let switches = descendants(host).compactMap { $0 as? NSSwitch }.sorted {
            $0.convert(.zero, to: table).y < $1.convert(.zero, to: table).y
        }
        #expect(switches.count == 2)
        let profile = store.state.profiles[row]
        _ = switches[row].accessibilityPerformPress()
        for _ in 0..<100 where store.state.profiles[row].settings.enabled == profile.settings.enabled { try await Task.sleep(for: .milliseconds(5)) }
        #expect(store.state.profiles[row].settings.enabled != profile.settings.enabled)
        #expect(table.selectedRowIndexes == IndexSet(integer: row))
        #expect(window.sheets.isEmpty, "operating the availability switch must not invoke the account editor")
        #expect(store.state.profiles.count == 2, "row selection and availability never delete an account")
        host.layoutSubtreeIfNeeded(); settle()
        let bitmap = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        let png = try #require(bitmap.representation(using: .png, properties: [:]))
        let directory = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("build/macos-accounts-selection-tests", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        try png.write(to: directory.appendingPathComponent(dark ? "selected-dark.png" : "selected-light.png"))
        await store.shutdown()
    }

}

private final class SelectionTestWindow: NSWindow {
    var forcedKey = true
    override var isKeyWindow: Bool { forcedKey || super.isKeyWindow }
}

@MainActor private final class AccountsFixtureDelegate: NSObject, NSApplicationDelegate {
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
}

// A test-only entry point for the separate ad hoc GUI fixture. Its C launcher calls this before NSApplication.run(),
// so normal AppKit and Swift concurrency event queues run exactly as in a bundled application.
@MainActor private var accountsFixtureStore: AppStore?
@MainActor private var accountsFixtureWindow: NSWindow?
@MainActor private var accountsFixtureStateTimer: Timer?
@MainActor private var accountsFixtureDelegate: AccountsFixtureDelegate?
@_cdecl("dringg_accounts_fixture_start")
@MainActor public func dringgAccountsFixtureStart() {
    Task { @MainActor in
        let engine = ContactsTestEngine(), store = AppStore(factory: { engine }, hostedDefaults: UserDefaults(suiteName: "AccountsGUI.\(UUID())")!)
        await store.start()
        for user in ["fixture-alice", "fixture-bob"] {
            _ = await store.saveAccount(StoredAccount(username: user, domain: "pbx.example", enabled: user == "fixture-bob"), password: nil)
        }
        accountsFixtureStore = store
        let delegate = AccountsFixtureDelegate(); accountsFixtureDelegate = delegate; NSApp.delegate = delegate
        let host = NSHostingView(rootView: AccountsPane(store: store, editRequest: .constant(nil)).frame(width: 480))
        let window = NSWindow(contentRect: CGRect(x: 200, y: 200, width: 480, height: 380), styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.title = "Dringg Accounts Fixture"; window.contentView = host
        accountsFixtureWindow = window; window.makeKeyAndOrderFront(nil); NSApp.activate(ignoringOtherApps: true)
        accountsFixtureStateTimer = Timer.scheduledTimer(withTimeInterval: 0.5, repeats: true) { _ in
            MainActor.assumeIsolated {
                let table = host.subviews.flatMap { $0.subviews }.compactMap { $0 as? NSTableView }.first
                let state: [String: Any] = ["pid": ProcessInfo.processInfo.processIdentifier, "time": Date().timeIntervalSince1970,
                    "engine": String(describing: store.state.engine), "windowVisible": window.isVisible, "windowKey": window.isKeyWindow,
                    "profiles": store.state.profiles.map { ["username": $0.settings.username, "enabled": $0.settings.enabled,
                        "engineID": $0.engineID?.rawValue ?? -1] }]
                if let data = try? JSONSerialization.data(withJSONObject: state) { try? data.write(to: URL(fileURLWithPath: "/private/tmp/dringg-accounts-gui-state.json"), options: .atomic) }
                _ = table
            }
        }
    }
}
