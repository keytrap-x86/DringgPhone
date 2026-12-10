import DringgAppCore
import UIKit
import XCTest
@testable import DringgPhoneIOSKit

@MainActor
final class ActionContrastTests: XCTestCase {
    private static let lightTraits = UITraitCollection(userInterfaceStyle: .light)
    private static let darkTraits = UITraitCollection(userInterfaceStyle: .dark)

    private struct RGBA {
        let r: Double
        let g: Double
        let b: Double
        let a: Double
    }

    private func rgba(_ color: UIColor, traits: UITraitCollection, file: StaticString = #filePath, line: UInt = #line) -> RGBA {
        let resolved = color.resolvedColor(with: traits)
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        XCTAssertTrue(resolved.getRed(&r, green: &g, blue: &b, alpha: &a), "failed to read sRGB components", file: file, line: line)
        return RGBA(r: Double(r), g: Double(g), b: Double(b), a: Double(a))
    }

    private func assertColor(_ actual: UIColor?, matches token: ColorToken, traits: UITraitCollection,
                             _ message: String, file: StaticString = #filePath, line: UInt = #line) {
        guard let actual else {
            XCTFail("missing color: \(message)", file: file, line: line)
            return
        }
        let got = rgba(actual, traits: traits, file: file, line: line)
        let want = rgba(.dg(token), traits: traits, file: file, line: line)
        XCTAssertEqual(got.r, want.r, accuracy: 1e-3, "\(message) red", file: file, line: line)
        XCTAssertEqual(got.g, want.g, accuracy: 1e-3, "\(message) green", file: file, line: line)
        XCTAssertEqual(got.b, want.b, accuracy: 1e-3, "\(message) blue", file: file, line: line)
        XCTAssertEqual(got.a, want.a, accuracy: 1e-3, "\(message) alpha", file: file, line: line)
    }

    private func contrastRatio(_ a: UIColor, _ b: UIColor, traits: UITraitCollection,
                               file: StaticString = #filePath, line: UInt = #line) -> Double {
        func luminance(_ c: RGBA) -> Double {
            func linear(_ v: Double) -> Double { v <= 0.03928 ? v / 12.92 : pow((v + 0.055) / 1.055, 2.4) }
            return 0.2126 * linear(c.r) + 0.7152 * linear(c.g) + 0.0722 * linear(c.b)
        }
        let l1 = luminance(rgba(a, traits: traits, file: file, line: line))
        let l2 = luminance(rgba(b, traits: traits, file: file, line: line))
        return (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05)
    }

    func testNeutralSwipeFillContrastMeetsWCAG() {
        let fill = UIColor.dg(DGControl.neutralSwipeFill)
        XCTAssertEqual(DGControl.neutralSwipeFill.light, DGColor.stateEnded.light)
        XCTAssertEqual(DGControl.neutralSwipeFill.dark, DGColor.borderStrong.dark)
        XCTAssertGreaterThanOrEqual(contrastRatio(.white, fill, traits: Self.lightTraits), 4.5, "white on neutralSwipeFill (light)")
        XCTAssertGreaterThanOrEqual(contrastRatio(.white, fill, traits: Self.darkTraits), 4.5, "white on neutralSwipeFill (dark)")
        XCTAssertGreaterThanOrEqual(contrastRatio(fill, .dg(DGColor.surface), traits: Self.darkTraits), 3.0, "neutralSwipeFill on dark surface")
    }

    func testReturnBarResolvedColorsMeetContrastInLightAndDark() {
        let cfg = RootViewController.returnBarConfiguration()
        for (name, traits) in [("light", Self.lightTraits), ("dark", Self.darkTraits)] {
            assertColor(cfg.baseBackgroundColor, matches: DGColor.stateOk, traits: traits, "returnBar background (\(name))")
            assertColor(cfg.baseForegroundColor, matches: DGColor.onAccent, traits: traits, "returnBar foreground (\(name))")
            guard let fg = cfg.baseForegroundColor, let bg = cfg.baseBackgroundColor else { continue }
            XCTAssertGreaterThanOrEqual(contrastRatio(fg, bg, traits: traits), 4.5, "returnBar contrast (\(name))")
        }
    }

    func testContactsPickupButtonResolvedColorsMeetContrastInLightAndDark() {
        let cfg = ContactsViewController.pickupButtonConfiguration()
        for (name, traits) in [("light", Self.lightTraits), ("dark", Self.darkTraits)] {
            assertColor(cfg.baseBackgroundColor, matches: DGColor.stateOk, traits: traits, "pickup button background (\(name))")
            assertColor(cfg.baseForegroundColor, matches: DGColor.onAccent, traits: traits, "pickup button foreground (\(name))")
            guard let fg = cfg.baseForegroundColor, let bg = cfg.baseBackgroundColor else { continue }
            XCTAssertGreaterThanOrEqual(contrastRatio(fg, bg, traits: traits), 4.5, "pickup button contrast (\(name))")
        }
    }

    func testSettingsAccountToggleSwipeActionResolvedColorsMeetContrastInLightAndDark() {
        let turnOff = SettingsViewController.accountToggleSwipeAction(enabled: true) { _, _, done in done(true) }
        let turnOn = SettingsViewController.accountToggleSwipeAction(enabled: false) { _, _, done in done(true) }
        XCTAssertEqual(turnOff.style, .normal)
        XCTAssertEqual(turnOn.style, .normal)
        XCTAssertNotEqual(turnOff.title, turnOn.title)

        for action in [turnOff, turnOn] {
            for (name, traits) in [("light", Self.lightTraits), ("dark", Self.darkTraits)] {
                assertColor(action.backgroundColor, matches: DGControl.neutralSwipeFill, traits: traits, "settings swipe toggle background (\(name))")
                guard let bg = action.backgroundColor else { continue }
                XCTAssertGreaterThanOrEqual(contrastRatio(.white, bg, traits: traits), 4.5, "settings swipe toggle white label contrast (\(name))")
            }
        }
    }
}
