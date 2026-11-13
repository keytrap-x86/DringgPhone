import SwiftUI
import XCTest
@testable import DringgPhoneUI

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

    func testMotionDurationsMatchSpec() {
        XCTAssertEqual([DGMotion.instant, .fast, .base, .slow].map(\.milliseconds), [0, 100, 160, 240])
        XCTAssertEqual(DGMotion.ringMilliseconds, 1200)
        XCTAssertEqual(DGMotion.ringMinOpacity, 0.6)
        XCTAssertNil(DGMotion.base.animation(reduceMotion: true))
        XCTAssertNotNil(DGMotion.base.animation(reduceMotion: false))
        // opacity cross-fades <= 100 ms survive reduced motion
        XCTAssertNotNil(DGMotion.fast.animation(reduceMotion: true, opacityOnly: true))
        XCTAssertNil(DGMotion.slow.animation(reduceMotion: true, opacityOnly: true))
    }

    func testColourHexValuesMatchSpec() {
        let expected: [(ColorToken, String, String)] = [
            (DGColor.bg, "#F4F5F7", "#121418"), (DGColor.surface, "#FFFFFF", "#1B1E23"),
            (DGColor.surfaceRaised, "#FFFFFF", "#242830"), (DGColor.surfaceSunken, "#ECEEF1", "#0E1013"),
            (DGColor.borderSubtle, "#D8DCE2", "#2D323B"), (DGColor.borderStrong, "#7C8493", "#6B7482"),
            (DGColor.text, "#1A1D21", "#ECEFF3"), (DGColor.textSecondary, "#555D6B", "#A7AFBC"),
            (DGColor.textTertiary, "#626977", "#8E97A5"), (DGColor.accent, "#2B5FD9", "#7FA5FF"),
            (DGColor.onAccent, "#FFFFFF", "#0B1020"), (DGColor.accentSubtle, "#E4ECFC", "#1F2C4A"),
            (DGColor.focus, "#2B5FD9", "#7FA5FF"), (DGColor.stateOk, "#1B7A3A", "#4CC27A"),
            (DGColor.stateWarn, "#8A5700", "#E8B04B"), (DGColor.stateError, "#C0262D", "#FF7A7A"),
            (DGColor.stateIncoming, "#2B5FD9", "#7FA5FF"), (DGColor.stateEnded, "#5E6674", "#9AA3B0"),
            (DGColor.destructive, "#C0262D", "#FF7A7A"), (DGColor.onDestructive, "#FFFFFF", "#1A0505"),
        ]
        XCTAssertEqual(expected.count, DGColor.all.count, "every token is covered")
        for (t, l, d) in expected {
            XCTAssertEqual(t.hex(.light), l, t.name); XCTAssertEqual(t.hex(.dark), d, t.name)
            XCTAssertEqual(ColorToken.parse(hex: t.hex(.light)), t.light)   // round-trip
            XCTAssertEqual(ColorToken.parse(hex: t.hex(.dark)), t.dark)
        }
        XCTAssertNil(ColorToken.parse(hex: "2B5FD9"))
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
        XCTAssertEqual(ratio(DGColor.text.light, DGColor.surface.light), 16.91, accuracy: 0.02)
        XCTAssertEqual(ratio(DGColor.text.dark, DGColor.surface.dark), 14.49, accuracy: 0.02)
        XCTAssertEqual(ratio(DGColor.accent.light, DGColor.surface.light), 5.61, accuracy: 0.02)
        XCTAssertEqual(ratio(DGColor.stateOk.dark, DGColor.surfaceSunken.dark), 8.44, accuracy: 0.02)
        for t in [DGColor.text, DGColor.textSecondary, DGColor.textTertiary, DGColor.accent, DGColor.stateOk, DGColor.stateWarn, DGColor.stateError, DGColor.stateEnded] {
            XCTAssertGreaterThanOrEqual(ratio(t.light, DGColor.surface.light), 4.5, t.name)
            XCTAssertGreaterThanOrEqual(ratio(t.dark, DGColor.surface.dark), 4.5, t.name)
        }
        XCTAssertGreaterThanOrEqual(ratio(DGColor.borderStrong.light, DGColor.surface.light), 3)
    }

    func testLevelMeterThresholds() {
        XCTAssertEqual(LevelMath.color(dB: -30), DGColor.stateOk)
        XCTAssertEqual(LevelMath.color(dB: -12), DGColor.stateOk)
        XCTAssertEqual(LevelMath.color(dB: -11.9), DGColor.stateWarn)
        XCTAssertEqual(LevelMath.color(dB: -3), DGColor.stateWarn)
        XCTAssertEqual(LevelMath.color(dB: -2.9), DGColor.stateError)
        XCTAssertEqual(LevelMath.fraction(dB: -60), 0); XCTAssertEqual(LevelMath.fraction(dB: 5), 1)
        XCTAssertEqual(LevelMath.fraction(dB: -30), 0.5, accuracy: 1e-9)
    }
}
