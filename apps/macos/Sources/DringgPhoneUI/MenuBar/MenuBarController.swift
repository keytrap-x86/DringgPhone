import AppKit
import DringgAppCore
import DringgKit
import Observation
import os

/// The status item (AppKit `NSStatusItem`, chosen over SwiftUI `MenuBarExtra` because its icon and visibility must
/// follow the store from outside any scene, the menu is rebuilt on open from a pure model, and its creation is logged).
@MainActor
public final class MenuBarController: NSObject, NSMenuDelegate {
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "menubar")

    private var statusItem: NSStatusItem?
    private let stateProvider: @MainActor () -> AppState
    private let hangUp: @MainActor (CallID) -> Void
    private let showWindow: @MainActor () -> Void
    private let showSettings: @MainActor () -> Void
    private let quit: @MainActor () -> Void
    private let preferences: AppPreferences
    private var shown: MenuBarState?
    private var targets: [MenuActionTarget] = []

    public init(preferences: AppPreferences, stateProvider: @escaping @MainActor () -> AppState,
                hangUp: @escaping @MainActor (CallID) -> Void, showWindow: @escaping @MainActor () -> Void,
                showSettings: @escaping @MainActor () -> Void = {}, quit: @escaping @MainActor () -> Void) {
        self.preferences = preferences; self.stateProvider = stateProvider
        self.hangUp = hangUp; self.showWindow = showWindow; self.showSettings = showSettings; self.quit = quit
        super.init()
    }

    /// Creates the item (if the preference allows) and keeps its visibility in step with the preference.
    public func start() {
        let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        item.autosaveName = "\(AppIdentity.current.bundleIdentifier).statusitem"
        let menu = NSMenu()
        menu.delegate = self
        item.menu = menu
        item.isVisible = preferences.showMenuBarItem
        statusItem = item
        Self.log.info("status item created (visible: \(item.isVisible, privacy: .public))")
        update(for: stateProvider())
        trackPreference()
    }

    private func trackPreference() {
        withObservationTracking { _ = preferences.showMenuBarItem } onChange: { [weak self] in
            Task { @MainActor [weak self] in
                guard let self else { return }
                statusItem?.isVisible = preferences.showMenuBarItem
                Self.log.info("status item visible: \(self.preferences.showMenuBarItem, privacy: .public)")
                trackPreference()
            }
        }
    }

    /// Updates the icon; cheap when the aggregate state did not change.
    public func update(for state: AppState) {
        let s = MenuBarState.compute(state)
        guard s != shown, let button = statusItem?.button else { return }
        shown = s
        let image = NSImage(systemSymbolName: s.symbolName, accessibilityDescription: s.accessibilityDescription)
        image?.isTemplate = true
        button.image = image
        button.toolTip = s.accessibilityDescription
        button.setAccessibilityLabel(s.accessibilityDescription)
        if image == nil { button.title = L("Phone") }   // symbol missing on this OS: still show something
    }

    public func menuNeedsUpdate(_ menu: NSMenu) {
        menu.removeAllItems()
        targets.removeAll()
        func action(_ title: String, _ key: String = "", _ run: @escaping @MainActor () -> Void) -> NSMenuItem {
            let t = MenuActionTarget(run); targets.append(t)
            let item = NSMenuItem(title: title, action: #selector(MenuActionTarget.fire), keyEquivalent: key)
            item.target = t
            return item
        }
        for spec in MenuBarModel.items(for: stateProvider()) {
            switch spec {
            case .header(let t):
                let item = NSMenuItem(title: t, action: nil, keyEquivalent: "")
                item.isEnabled = false
                menu.addItem(item)
            case .info(let t):
                let item = NSMenuItem(title: t, action: nil, keyEquivalent: "")
                item.isEnabled = false
                item.indentationLevel = 1
                menu.addItem(item)
            case .account(let title, let status):
                let item = NSMenuItem(title: "\(title) \u{2014} \(status)", action: nil, keyEquivalent: "")
                item.isEnabled = false
                item.indentationLevel = 1
                menu.addItem(item)
            case .call(let id, let title, let status, let actionTitle):
                let item = NSMenuItem(title: "\(title) \u{2014} \(status)", action: nil, keyEquivalent: "")
                item.isEnabled = false
                item.indentationLevel = 1
                menu.addItem(item)
                let a = action(actionTitle) { [hangUp] in hangUp(id) }
                a.indentationLevel = 2
                menu.addItem(a)
            case .separator: menu.addItem(.separator())
            case .showWindow: menu.addItem(action(L("Show Window")) { [showWindow] in showWindow() })
            case .settings: menu.addItem(action(L("Settings\u{2026}")) { [showSettings] in showSettings() })
            case .quit: menu.addItem(action(L("Quit Dringg Phone"), "q") { [quit] in quit() })
            }
        }
    }
}

final class MenuActionTarget: NSObject {
    private let run: @MainActor () -> Void
    init(_ run: @escaping @MainActor () -> Void) { self.run = run }
    @MainActor @objc func fire() { run() }
}
