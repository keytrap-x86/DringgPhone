import AppKit
import SwiftUI

/// A colour token with exact light and dark sRGB hex values (spec section 5).
public struct ColorToken: Sendable, Hashable {
    public let name: String
    public let light: UInt32
    public let dark: UInt32

    public init(_ name: String, light: UInt32, dark: UInt32) {
        self.name = name; self.light = light; self.dark = dark
    }

    public func value(_ scheme: ColorScheme) -> UInt32 { scheme == .dark ? dark : light }
    public func hex(_ scheme: ColorScheme) -> String { String(format: "#%06X", value(scheme)) }
    public static func rgb(_ hex: UInt32) -> (r: Double, g: Double, b: Double) {
        (Double((hex >> 16) & 0xFF) / 255, Double((hex >> 8) & 0xFF) / 255, Double(hex & 0xFF) / 255)
    }
    /// Parses "#RRGGBB" (round-trip partner of `hex`).
    public static func parse(hex: String) -> UInt32? {
        guard hex.hasPrefix("#"), hex.count == 7 else { return nil }
        return UInt32(hex.dropFirst(), radix: 16)
    }

    /// Appearance-dynamic colour: resolves per the environment/appearance.
    public var color: Color {
        let l = light, d = dark
        return Color(nsColor: NSColor(name: nil) { appearance in
            let isDark = appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
            let c = ColorToken.rgb(isDark ? d : l)
            return NSColor(srgbRed: c.r, green: c.g, blue: c.b, alpha: 1)
        })
    }
    public func color(for scheme: ColorScheme) -> Color {
        let c = ColorToken.rgb(value(scheme))
        return Color(.sRGB, red: c.r, green: c.g, blue: c.b, opacity: 1)
    }
}

/// Every colour token of the spec. Names match the spec (kebab-case -> camelCase).
public enum DGColor {
    // 5.1 surfaces and text
    public static let bg = ColorToken("bg", light: 0xF4F5F7, dark: 0x121418)
    public static let surface = ColorToken("surface", light: 0xFFFFFF, dark: 0x1B1E23)
    public static let surfaceRaised = ColorToken("surface-raised", light: 0xFFFFFF, dark: 0x242830)
    public static let surfaceSunken = ColorToken("surface-sunken", light: 0xECEEF1, dark: 0x0E1013)
    public static let borderSubtle = ColorToken("border-subtle", light: 0xD8DCE2, dark: 0x2D323B)
    public static let borderStrong = ColorToken("border-strong", light: 0x7C8493, dark: 0x6B7482)
    public static let text = ColorToken("text", light: 0x1A1D21, dark: 0xECEFF3)
    public static let textSecondary = ColorToken("text-secondary", light: 0x555D6B, dark: 0xA7AFBC)
    public static let textTertiary = ColorToken("text-tertiary", light: 0x626977, dark: 0x8E97A5)
    public static let accent = ColorToken("accent", light: 0x2B5FD9, dark: 0x7FA5FF)
    public static let onAccent = ColorToken("on-accent", light: 0xFFFFFF, dark: 0x0B1020)
    public static let accentSubtle = ColorToken("accent-subtle", light: 0xE4ECFC, dark: 0x1F2C4A)
    public static let focus = ColorToken("focus", light: 0x2B5FD9, dark: 0x7FA5FF)
    // 5.2 semantic state colours
    public static let stateOk = ColorToken("state-ok", light: 0x1B7A3A, dark: 0x4CC27A)
    public static let stateWarn = ColorToken("state-warn", light: 0x8A5700, dark: 0xE8B04B)
    public static let stateError = ColorToken("state-error", light: 0xC0262D, dark: 0xFF7A7A)
    public static let stateIncoming = ColorToken("state-incoming", light: 0x2B5FD9, dark: 0x7FA5FF)
    public static let stateEnded = ColorToken("state-ended", light: 0x5E6674, dark: 0x9AA3B0)
    public static let destructive = ColorToken("destructive", light: 0xC0262D, dark: 0xFF7A7A)
    /// Text on a filled destructive button (spec 5.2: #FFFFFF / #1A0505).
    public static let onDestructive = ColorToken("on-destructive", light: 0xFFFFFF, dark: 0x1A0505)

    public static let all: [ColorToken] = [
        bg, surface, surfaceRaised, surfaceSunken, borderSubtle, borderStrong, text, textSecondary,
        textTertiary, accent, onAccent, accentSubtle, focus, stateOk, stateWarn, stateError,
        stateIncoming, stateEnded, destructive, onDestructive,
    ]
}

/// `Color.dg.accent` etc. All colours used by the app come from here.
public struct DGPalette: Sendable {
    public var bg: Color { DGColor.bg.color }
    public var surface: Color { DGColor.surface.color }
    public var surfaceRaised: Color { DGColor.surfaceRaised.color }
    public var surfaceSunken: Color { DGColor.surfaceSunken.color }
    public var borderSubtle: Color { DGColor.borderSubtle.color }
    public var borderStrong: Color { DGColor.borderStrong.color }
    public var text: Color { DGColor.text.color }
    public var textSecondary: Color { DGColor.textSecondary.color }
    public var textTertiary: Color { DGColor.textTertiary.color }
    public var accent: Color { DGColor.accent.color }
    public var onAccent: Color { DGColor.onAccent.color }
    public var accentSubtle: Color { DGColor.accentSubtle.color }
    public var focus: Color { DGColor.focus.color }
    public var stateOk: Color { DGColor.stateOk.color }
    public var stateWarn: Color { DGColor.stateWarn.color }
    public var stateError: Color { DGColor.stateError.color }
    public var stateIncoming: Color { DGColor.stateIncoming.color }
    public var stateEnded: Color { DGColor.stateEnded.color }
    public var destructive: Color { DGColor.destructive.color }
    public var onDestructive: Color { DGColor.onDestructive.color }
}

public extension Color {
    static let dg = DGPalette()
}
