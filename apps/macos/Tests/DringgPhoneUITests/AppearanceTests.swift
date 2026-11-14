import AppKit
import DringgAppCore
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
