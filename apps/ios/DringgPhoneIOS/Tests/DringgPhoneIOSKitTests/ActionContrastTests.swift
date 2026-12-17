import DringgAppCore
import UIKit
import XCTest
@testable import DringgPhoneIOSKit

@MainActor
final class ActionContrastTests: XCTestCase {
    private static let lightTraits = UITraitCollection(mutations: {
        $0.userInterfaceStyle = .light
        $0.accessibilityContrast = .normal
    })
    private static let highContrastLightTraits = UITraitCollection(mutations: {
        $0.userInterfaceStyle = .light
        $0.accessibilityContrast = .high
    })
    private static let darkTraits = UITraitCollection(mutations: {
        $0.userInterfaceStyle = .dark
        $0.accessibilityContrast = .normal
    })
    private static let highContrastDarkTraits = UITraitCollection(mutations: {
        $0.userInterfaceStyle = .dark
        $0.accessibilityContrast = .high
    })
    private static let allTraits: [(String, UITraitCollection)] = [
        ("light", lightTraits),
        ("highContrastLight", highContrastLightTraits),
        ("dark", darkTraits),
        ("highContrastDark", highContrastDarkTraits),
    ]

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

    private func assertColor(_ actual: UIColor?, matches expected: UIColor, traits: UITraitCollection,
                             _ message: String, file: StaticString = #filePath, line: UInt = #line) {
        guard let actual else {
            XCTFail("missing color: \(message)", file: file, line: line)
            return
        }
        let got = rgba(actual, traits: traits, file: file, line: line)
        let want = rgba(expected, traits: traits, file: file, line: line)
        XCTAssertEqual(got.r, want.r, accuracy: 1e-3, "\(message) red", file: file, line: line)
        XCTAssertEqual(got.g, want.g, accuracy: 1e-3, "\(message) green", file: file, line: line)
        XCTAssertEqual(got.b, want.b, accuracy: 1e-3, "\(message) blue", file: file, line: line)
        XCTAssertEqual(got.a, want.a, accuracy: 1e-3, "\(message) alpha", file: file, line: line)
    }

    private func contrastRatio(_ a: UIColor, _ b: UIColor, traits: UITraitCollection,
                               file: StaticString = #filePath, line: UInt = #line) -> Double {
        let ca = rgba(a, traits: traits, file: file, line: line)
        let cb = rgba(b, traits: traits, file: file, line: line)
        return contrastRatio(ca, cb)
    }

    private func contrastRatio(_ a: RGBA, _ b: RGBA) -> Double {
        func luminance(_ c: RGBA) -> Double {
            func linear(_ v: Double) -> Double { v <= 0.03928 ? v / 12.92 : pow((v + 0.055) / 1.055, 2.4) }
            return 0.2126 * linear(c.r) + 0.7152 * linear(c.g) + 0.0722 * linear(c.b)
        }
        let l1 = luminance(a)
        let l2 = luminance(b)
        return (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05)
    }

    private func composite(_ fg: RGBA, over bg: RGBA) -> RGBA {
        let a = fg.a
        return RGBA(
            r: fg.r * a + bg.r * (1 - a),
            g: fg.g * a + bg.g * (1 - a),
            b: fg.b * a + bg.b * (1 - a),
            a: 1
        )
    }

    func testLiquidPaletteFilledButtonsMeetWCAGAndImproveInHighContrast() {
        let pairs: [(String, UIColor, UIColor)] = [
            ("onAccent/accent", DGLiquidPalette.onAccent, DGLiquidPalette.accent),
            ("onCallGreen/callGreen", DGLiquidPalette.onCallGreen, DGLiquidPalette.callGreen),
            ("onEndRed/endRed", DGLiquidPalette.onEndRed, DGLiquidPalette.endRed),
        ]
        for (label, fg, bg) in pairs {
            for (mode, traits) in Self.allTraits {
                XCTAssertGreaterThanOrEqual(contrastRatio(fg, bg, traits: traits), 4.5, "\(label) (\(mode))")
            }
            XCTAssertGreaterThan(
                contrastRatio(fg, bg, traits: Self.highContrastLightTraits),
                contrastRatio(fg, bg, traits: Self.lightTraits),
                "\(label) HC light must improve contrast"
            )
            XCTAssertGreaterThan(
                contrastRatio(fg, bg, traits: Self.highContrastDarkTraits),
                contrastRatio(fg, bg, traits: Self.darkTraits),
                "\(label) HC dark must improve contrast"
            )
        }
    }

    func testLiquidPaletteInkTertiaryAndMonogramsMeetWCAG() {
        for (mode, traits) in Self.allTraits {
            XCTAssertGreaterThanOrEqual(contrastRatio(DGLiquidPalette.inkTertiary, DGLiquidPalette.canvas, traits: traits), 4.5, "inkTertiary on canvas (\(mode))")
            XCTAssertGreaterThanOrEqual(contrastRatio(DGLiquidPalette.inkTertiary, DGLiquidPalette.card, traits: traits), 4.5, "inkTertiary on card (\(mode))")
        }
        for hex in DGLiquidPalette.monogramHexes + [DGLiquidPalette.missedMonogramHex] {
            let bg = DGLiquidPalette.color(hex)
            XCTAssertGreaterThanOrEqual(contrastRatio(.white, bg, traits: Self.lightTraits), 4.5, String(format: "white on monogram #%06X", hex))
        }
    }

    func testNoticeViewTintedSurfacesMeetWCAGInAllModes() {
        let cases: [(String, UIColor, UIColor)] = [
            ("error", DGLiquidPalette.missedText, DGLiquidPalette.endRed),
            ("warn", DGLiquidPalette.warnAmber, DGLiquidPalette.warnAmber),
            ("ok", DGLiquidPalette.okText, DGLiquidPalette.okText),
        ]
        for (name, fg, tint) in cases {
            for (mode, traits) in Self.allTraits {
                let alpha: CGFloat = traits.userInterfaceStyle == .dark ? 0.16 : 0.08
                let bg = composite(rgba(tint.withAlphaComponent(alpha), traits: traits), over: rgba(DGLiquidPalette.canvas, traits: traits))
                XCTAssertGreaterThanOrEqual(contrastRatio(rgba(fg, traits: traits), bg), 4.5, "Notice \(name) fg (\(mode))")
                XCTAssertGreaterThanOrEqual(contrastRatio(rgba(DGLiquidPalette.inkSecondary, traits: traits), bg), 4.5, "Notice \(name) detail (\(mode))")
                XCTAssertGreaterThanOrEqual(contrastRatio(rgba(DGLiquidPalette.accent, traits: traits), bg), 4.5, "Notice \(name) action (\(mode))")
            }
        }
    }

    func testNeutralSwipeFillContrastMeetsWCAG() {
        for (mode, traits) in Self.allTraits {
            XCTAssertGreaterThanOrEqual(contrastRatio(.white, DGLiquidPalette.neutralSwipeFill, traits: traits), 4.5, "white on neutralSwipeFill (\(mode))")
        }
        XCTAssertGreaterThanOrEqual(contrastRatio(DGLiquidPalette.neutralSwipeFill, DGLiquidPalette.card, traits: Self.darkTraits), 3.0, "neutralSwipeFill on dark card")
    }

    func testReturnBarResolvedColorsMeetContrastInLightAndDark() {
        let cfg = RootViewController.returnBarConfiguration()
        for (name, traits) in Self.allTraits {
            assertColor(cfg.baseBackgroundColor, matches: DGLiquidPalette.callGreen, traits: traits, "returnBar background (\(name))")
            assertColor(cfg.baseForegroundColor, matches: DGLiquidPalette.onCallGreen, traits: traits, "returnBar foreground (\(name))")
            guard let fg = cfg.baseForegroundColor, let bg = cfg.baseBackgroundColor else { continue }
            XCTAssertGreaterThanOrEqual(contrastRatio(fg, bg, traits: traits), 4.5, "returnBar contrast (\(name))")
        }
    }

    func testContactsPickupButtonResolvedColorsMeetContrastInLightAndDark() {
        let cfg = ContactsViewController.pickupButtonConfiguration()
        for (name, traits) in Self.allTraits {
            assertColor(cfg.baseBackgroundColor, matches: DGLiquidPalette.callGreen, traits: traits, "pickup button background (\(name))")
            assertColor(cfg.baseForegroundColor, matches: DGLiquidPalette.onCallGreen, traits: traits, "pickup button foreground (\(name))")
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
            for (name, traits) in Self.allTraits {
                assertColor(action.backgroundColor, matches: DGLiquidPalette.neutralSwipeFill, traits: traits, "settings swipe toggle background (\(name))")
                guard let bg = action.backgroundColor else { continue }
                XCTAssertGreaterThanOrEqual(contrastRatio(.white, bg, traits: traits), 4.5, "settings swipe toggle white label contrast (\(name))")
            }
        }
    }
}
