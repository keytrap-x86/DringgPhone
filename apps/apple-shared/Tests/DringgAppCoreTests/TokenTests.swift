import XCTest
@testable import DringgAppCore

final class TokenTests: XCTestCase {
    func testSpacingScaleMatchesSpec() {
        XCTAssertEqual(DGSpace.scale, [0, 4, 8, 12, 16, 20, 24, 32, 40, 48])
        XCTAssertEqual([DGRadius.sm, DGRadius.md, DGRadius.lg, DGRadius.xl, DGRadius.pill], [4, 6, 8, 12, 999])
        XCTAssertEqual(DGSize.controlHeight, 28); XCTAssertEqual(DGSize.textInputHeight, 32)
        XCTAssertEqual(DGSize.row, 36); XCTAssertEqual(DGSize.pillHeight, 20)
        XCTAssertEqual(DGSize.minWindow, CGSize(width: 320, height: 480))
        XCTAssertEqual(DGSize.defaultWindow, CGSize(width: 360, height: 600))
        XCTAssertEqual(DGStroke.focusWidth, 2); XCTAssertEqual(DGStroke.focusOffset, 2)
    }

    func testTypeScaleMatchesSpec() {
        let t = DGTypeStyle.all.map { ($0.name, $0.size, $0.lineHeight, $0.tabularFigures) }
        XCTAssertEqual(t.map(\.0), ["caption", "label", "body", "title", "heading", "display"])
        XCTAssertEqual(t.map(\.1), [11, 12, 13, 15, 20, 28])
        XCTAssertEqual(t.map(\.2), [16, 16, 20, 20, 28, 36])
        XCTAssertEqual(t.map(\.3), [false, false, false, false, false, true])
        XCTAssertEqual(DGTypeStyle.label.weight, .medium)
        XCTAssertEqual(DGTypeStyle.title.weight, .semibold)
    }


    func testColourHexValuesMatchSpec() {
        let expected: [(ColorToken, String, String)] = [
            (DGColor.bg, "#F5F5F4", "#121212"), (DGColor.surface, "#FFFFFF", "#121212"),
            (DGColor.surfaceRaised, "#FFFFFF", "#1A1A1A"), (DGColor.surfaceSunken, "#F5F5F4", "#242424"),
            (DGColor.borderSubtle, "#E7E5E4", "#393939"), (DGColor.borderStrong, "#8A847F", "#737373"),
            (DGColor.text, "#0C0A09", "#F5F5F5"), (DGColor.textSecondary, "#57534E", "#D4D4D4"),
            (DGColor.textTertiary, "#635D57", "#A3A3A3"), (DGColor.accent, "#013DC4", "#8DB4FF"),
            (DGColor.onAccent, "#FFFFFF", "#0A193D"), (DGColor.accentSubtle, "#EEF3FF", "#1E2A44"),
            (DGColor.focus, "#013DC4", "#6E9BFF"), (DGColor.stateOk, "#236E4E", "#8DD7AE"),
            (DGColor.stateWarn, "#8A601B", "#EAC17C"), (DGColor.stateError, "#B22C40", "#FFA1AD"),
            (DGColor.stateIncoming, "#013DC4", "#8DB4FF"), (DGColor.stateEnded, "#635D57", "#A3A3A3"),
            (DGColor.destructive, "#B22C40", "#FFA1AD"), (DGColor.onDestructive, "#FFFFFF", "#1A0505"),
        ]
        XCTAssertEqual(expected.count, DGColor.all.count, "every token is covered")
        for (t, l, d) in expected {
            XCTAssertEqual(t.hex(.light), l, t.name); XCTAssertEqual(t.hex(.dark), d, t.name)
            XCTAssertEqual(ColorToken.parse(hex: t.hex(.light)), t.light)   // round-trip
            XCTAssertEqual(ColorToken.parse(hex: t.hex(.dark)), t.dark)
        }
        XCTAssertNil(ColorToken.parse(hex: "013DC4"))
    }

    /// Spec 5.3 contrast ratios, recomputed so a changed hex value cannot silently break accessibility.
    func testContrastRatiosMeetSpec() {
        func lum(_ hex: UInt32) -> Double {
            let c = ColorToken.rgb(hex)
            func f(_ v: Double) -> Double { v <= 0.03928 ? v / 12.92 : pow((v + 0.055) / 1.055, 2.4) }
            return 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b)
        }
        func ratio(_ a: UInt32, _ b: UInt32) -> Double {
            let (x, y) = (lum(a), lum(b)); return (max(x, y) + 0.05) / (min(x, y) + 0.05)
        }
        XCTAssertEqual(ratio(DGColor.text.light, DGColor.surface.light), 19.76, accuracy: 0.02)
        XCTAssertEqual(ratio(DGColor.text.dark, DGColor.surface.dark), 17.18, accuracy: 0.02)
        XCTAssertEqual(ratio(DGColor.accent.light, DGColor.surface.light), 8.52, accuracy: 0.02)
        XCTAssertEqual(ratio(DGColor.stateOk.dark, DGColor.surfaceSunken.dark), 9.21, accuracy: 0.02)
        for t in [DGColor.text, DGColor.textSecondary, DGColor.textTertiary, DGColor.accent, DGColor.stateOk, DGColor.stateWarn, DGColor.stateError, DGColor.stateEnded] {
            XCTAssertGreaterThanOrEqual(ratio(t.light, DGColor.surface.light), 4.5, t.name)
            XCTAssertGreaterThanOrEqual(ratio(t.dark, DGColor.surface.dark), 4.5, t.name)
        }
        XCTAssertGreaterThanOrEqual(ratio(DGColor.onAccent.light, DGColor.stateOk.light), 4.5, "onAccent on stateOk (light)")
        XCTAssertGreaterThanOrEqual(ratio(DGColor.onAccent.dark, DGColor.stateOk.dark), 4.5, "onAccent on stateOk (dark)")
        for s in [DGColor.bg, DGColor.surface, DGColor.surfaceSunken, DGColor.surfaceRaised] {
            XCTAssertGreaterThanOrEqual(ratio(DGColor.borderStrong.light, s.light), 3, "borderStrong light on \(s.name)")
            XCTAssertGreaterThanOrEqual(ratio(DGColor.borderStrong.dark, s.dark), 3, "borderStrong dark on \(s.name)")
        }
    }

    func testHighContrastTokensAndContrastRatios() {
        func lum(_ hex: UInt32) -> Double {
            let c = ColorToken.rgb(hex)
            func f(_ v: Double) -> Double { v <= 0.03928 ? v / 12.92 : pow((v + 0.055) / 1.055, 2.4) }
            return 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b)
        }
        func ratio(_ a: UInt32, _ b: UInt32) -> Double {
            let (x, y) = (lum(a), lum(b)); return (max(x, y) + 0.05) / (min(x, y) + 0.05)
        }
        // Optional high-contrast fields fall back to default light/dark values when nil.
        let fallback = ColorToken("fallback", light: 0x112233, dark: 0xAABBCC)
        XCTAssertEqual(fallback.value(.light, highContrast: true), 0x112233)
        XCTAssertEqual(fallback.value(.dark, highContrast: true), 0xAABBCC)
        XCTAssertEqual(fallback.hex(.light, highContrast: true), "#112233")
        XCTAssertEqual(fallback.hex(.dark, highContrast: true), "#AABBCC")

        // Defined high-contrast tokens resolve to their elevated values.
        XCTAssertNotEqual(DGColor.borderStrong.value(.light, highContrast: true), DGColor.borderStrong.light)
        XCTAssertNotEqual(DGColor.borderStrong.value(.dark, highContrast: true), DGColor.borderStrong.dark)
        XCTAssertEqual(ColorToken.parse(hex: DGColor.borderStrong.hex(.light, highContrast: true)), DGColor.borderStrong.value(.light, highContrast: true))
        XCTAssertEqual(ColorToken.parse(hex: DGColor.borderStrong.hex(.dark, highContrast: true)), DGColor.borderStrong.value(.dark, highContrast: true))

        for s in [DGColor.bg, DGColor.surface, DGColor.surfaceSunken, DGColor.surfaceRaised] {
            for scheme in [DGColorScheme.light, .dark] {
                let borderStrongHC = ratio(DGColor.borderStrong.value(scheme, highContrast: true), s.value(scheme, highContrast: true))
                let borderStrongStd = ratio(DGColor.borderStrong.value(scheme), s.value(scheme))
                XCTAssertGreaterThanOrEqual(borderStrongHC, 3.0, "HC borderStrong \(scheme) on \(s.name)")
                XCTAssertGreaterThan(borderStrongHC, borderStrongStd, "HC borderStrong \(scheme) should exceed standard on \(s.name)")
                let borderSubtleHC = ratio(DGColor.borderSubtle.value(scheme, highContrast: true), s.value(scheme, highContrast: true))
                XCTAssertGreaterThanOrEqual(borderSubtleHC, 3.0, "HC borderSubtle \(scheme) on \(s.name)")
            }
        }
        for t in [DGColor.text, DGColor.textSecondary, DGColor.textTertiary, DGColor.accent, DGColor.stateOk, DGColor.stateWarn, DGColor.stateError, DGColor.stateEnded] {
            XCTAssertGreaterThanOrEqual(ratio(t.value(.light, highContrast: true), DGColor.surface.value(.light, highContrast: true)), 7.0, "HC light \(t.name)")
            XCTAssertGreaterThanOrEqual(ratio(t.value(.dark, highContrast: true), DGColor.surface.value(.dark, highContrast: true)), 7.0, "HC dark \(t.name)")
        }
    }
}

/// The mobile token set (spec: size-control-mobile, size-row-mobile, size-icon, section 3 mobile type scale, section 8
/// components, section 12 targets, layout table).
final class MobileTokenTests: XCTestCase {
    func testMobileSizesMatchSpec() {
        XCTAssertEqual(DGMobile.touchTarget, 44, "size-control-mobile: 44 pt on iOS")
        XCTAssertEqual(DGMobile.row, 56)
        XCTAssertEqual(DGMobile.icon, 20); XCTAssertEqual(DGMobile.callControlIcon, 24)
        XCTAssertEqual(DGMobile.pillHeight, 24)
        XCTAssertEqual(DGMobile.dialKeyMinimum, CGSize(width: 72, height: 56))
        XCTAssertEqual(DGMobile.callControlMinimum, 56)
        XCTAssertEqual(DGMobile.bannerButtonMinimum, 48)
        XCTAssertEqual(DGMobile.gutter, 16)
        XCTAssertEqual(DGMobile.tabletBreakpoint, 600)
        XCTAssertEqual(DGMobile.tabBarItems, ["Dial", "Calls", "History", "Settings"])
        XCTAssertGreaterThanOrEqual(DGMobile.dialKeyMinimum.height, DGMobile.touchTarget)
        XCTAssertGreaterThanOrEqual(DGMobile.row, DGMobile.touchTarget)
    }

    func testMobileTypeScaleMatchesSpec() {
        let t = DGMobile.TypeStyle.all
        XCTAssertEqual(t.map(\.name), ["caption", "label", "body", "title", "heading", "display"])
        XCTAssertEqual(t.map(\.size), [12, 13, 16, 17, 22, 34])
        XCTAssertEqual(t.map(\.lineHeight), [16, 18, 22, 24, 28, 40])
        XCTAssertEqual(t.map(\.weight), [.regular, .medium, .regular, .semibold, .semibold, .regular])
        XCTAssertEqual(t.map(\.tabularFigures), [false, false, false, false, false, true])
        XCTAssertEqual(t.map(\.dynamicType), [.caption1, nil, .body, .headline, .title2, .largeTitle],
                       "spec section 3, iOS row; the spec gives no mapping for label")
        // same roles and weights as the desktop scale, only sizes differ
        XCTAssertEqual(t.map(\.name), DGTypeStyle.all.map(\.name))
        XCTAssertEqual(t.map(\.weight), DGTypeStyle.all.map(\.weight))
        XCTAssertEqual(t.map(\.tabularFigures), DGTypeStyle.all.map(\.tabularFigures))
    }
}
