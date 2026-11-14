import AppKit
import XCTest
@testable import DringgPhoneUI

@MainActor
final class AppearanceTests: XCTestCase {
    private func suite() -> (UserDefaults, String) {
        let name = "org.dringg.phone.tests.SettingsTests-8"
        UserDefaults.standard.removePersistentDomain(forName: name)   // fixed name: no new plist per run
        return (UserDefaults(suiteName: name)!, name)
    }
    private let id = AppIdentity(bundleIdentifier: "org.dringg.phone.dev")

    func testDefaultIsSystem() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        XCTAssertEqual(AppPreferences(defaults: d, identity: id).appearance, .system)
        XCTAssertNil(d.object(forKey: "org.dringg.phone.dev.pref.appearance"), "nothing written until the user chooses")
    }

    func testRoundTripUnderBundleDerivedKey() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        for mode in AppearanceMode.allCases {
            AppPreferences(defaults: d, identity: id).appearance = mode
            XCTAssertEqual(d.string(forKey: "org.dringg.phone.dev.pref.appearance"), mode.rawValue)
            XCTAssertEqual(AppPreferences(defaults: d, identity: id).appearance, mode)
        }
        let other = AppIdentity(bundleIdentifier: "org.dringg.phone")
        XCTAssertEqual(AppPreferences(defaults: d, identity: other).appearance, .system, "other bundle ids do not share it")
    }

    func testUnknownStoredValueIsSystem() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        d.set("sepia", forKey: "org.dringg.phone.dev.pref.appearance")
        XCTAssertEqual(AppPreferences(defaults: d, identity: id).appearance, .system)
        d.set(3, forKey: "org.dringg.phone.dev.pref.appearance")
        XCTAssertEqual(AppPreferences(defaults: d, identity: id).appearance, .system)
    }

    func testMappingToAppearanceName() {
        XCTAssertNil(AppearanceMode.system.appearanceName)
        XCTAssertEqual(AppearanceMode.light.appearanceName, .aqua)
        XCTAssertEqual(AppearanceMode.dark.appearanceName, .darkAqua)
        XCTAssertEqual(AppearanceMode.allCases.map(\.title), ["System", "Light", "Dark"])
    }

    final class FakeTarget: AppearanceTarget {
        var names: [NSAppearance.Name?] = []
        func setAppearance(named name: NSAppearance.Name?) { names.append(name) }
    }

    func testApplierAppliesAtStartAndOnEveryChange() async {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        d.set("dark", forKey: "org.dringg.phone.dev.pref.appearance")
        let prefs = AppPreferences(defaults: d, identity: id)
        let target = FakeTarget()
        let applier = AppearanceApplier(target: target, preferences: prefs)
        applier.start()
        XCTAssertEqual(target.names, [.darkAqua], "applied synchronously at start")
        prefs.appearance = .light
        try? await Task.sleep(nanoseconds: 100_000_000)
        prefs.appearance = .system
        try? await Task.sleep(nanoseconds: 100_000_000)
        XCTAssertEqual(target.names, [.darkAqua, .aqua, nil])
        XCTAssertEqual(applier.applied, .system)
    }

    func testColourTokensResolveFromAppearance() {
        let token = DGColor.bg
        for (name, hex) in [(NSAppearance.Name.aqua, token.light), (.darkAqua, token.dark)] {
            var rgb: (CGFloat, CGFloat, CGFloat) = (0, 0, 0)
            NSAppearance(named: name)!.performAsCurrentDrawingAppearance {
                let c = NSColor(token.color).usingColorSpace(.sRGB)!
                rgb = (c.redComponent, c.greenComponent, c.blueComponent)
            }
            let e = ColorToken.rgb(hex)
            XCTAssertEqual(Double(rgb.0), e.r, accuracy: 0.01, "\(name)")
            XCTAssertEqual(Double(rgb.1), e.g, accuracy: 0.01, "\(name)")
            XCTAssertEqual(Double(rgb.2), e.b, accuracy: 0.01, "\(name)")
        }
    }
}

@MainActor
final class SettingsModelTests: XCTestCase {
    private func suite() -> (UserDefaults, String) {
        let name = "org.dringg.phone.tests.SettingsTests-85"
        UserDefaults.standard.removePersistentDomain(forName: name)   // fixed name: no new plist per run
        return (UserDefaults(suiteName: name)!, name)
    }
    private let id = AppIdentity(bundleIdentifier: "org.dringg.phone.dev")

    func testPaneList() {
        XCTAssertEqual(SettingsPane.allCases, [.general, .accounts, .audio])
        for p in SettingsPane.allCases {
            XCTAssertFalse(p.title.isEmpty)
            XCTAssertNotNil(NSImage(systemSymbolName: p.symbol, accessibilityDescription: nil), p.symbol)
        }
    }

    func testDefaultsToGeneralAndUnknownFallsBack() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        XCTAssertEqual(SettingsModel(defaults: d, identity: id, opener: {}).selected, .general)
        d.set("history", forKey: "org.dringg.phone.dev.pref.settingsPane")
        XCTAssertEqual(SettingsModel(defaults: d, identity: id, opener: {}).selected, .general)
    }

    func testLastSelectedPaneIsPersisted() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        SettingsModel(defaults: d, identity: id, opener: {}).selected = .audio
        XCTAssertEqual(d.string(forKey: "org.dringg.phone.dev.pref.settingsPane"), "audio")
        XCTAssertEqual(SettingsModel(defaults: d, identity: id, opener: {}).selected, .audio)
    }

    func testShowSelectsPaneAndOpensWindow() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        var opened = 0
        let m = SettingsModel(defaults: d, identity: id, opener: { opened += 1 })
        m.selected = .audio
        m.show()
        XCTAssertEqual(m.selected, .audio, "no pane given keeps the last one")
        m.show(.accounts)
        XCTAssertEqual(m.selected, .accounts)
        XCTAssertEqual(opened, 2)
    }
}

@MainActor
final class NavigationTests: XCTestCase {
    func testMainWindowHasDialCallsAndHistory() {
        XCTAssertEqual(AppTab.allCases, [.dial, .calls, .history])
        XCTAssertEqual(AppTab.allCases.map(\.title), ["Dial", "Calls", "History"])
        XCTAssertEqual(AppTab.allCases.map(\.shortcut), ["1", "2", "3"], "Cmd+1 Dial, Cmd+2 Calls, Cmd+3 History")
        XCTAssertEqual(AppTab.history.shortcut, "3")
        XCTAssertEqual(Set(AppTab.allCases.map(\.symbol)).count, 3)
    }

    func testAddAccountOpensSettingsOnAccounts() {
        var requested: [SettingsPane?] = []
        let nav = AppNavigation(settingsOpener: { requested.append($0) })
        nav.requestAddAccount()
        nav.showSettings()
        nav.showSettings(.audio)
        XCTAssertEqual(requested, [.accounts, nil, .audio])
        XCTAssertEqual(nav.tab, .dial, "the main window's tab is untouched")
    }
}
