import Foundation

/// The two themes of the design system (independent of SwiftUI `ColorScheme` / UIKit `UIUserInterfaceStyle`).
public enum DGColorScheme: Sendable, Hashable { case light, dark }

/// A colour token with exact light and dark sRGB hex values (spec section 5) and optional Increase Contrast overrides.
public struct ColorToken: Sendable, Hashable {
    public let name: String
    public let light: UInt32
    public let dark: UInt32
    public let highContrastLight: UInt32?
    public let highContrastDark: UInt32?

    public init(
        _ name: String,
        light: UInt32,
        dark: UInt32,
        highContrastLight: UInt32? = nil,
        highContrastDark: UInt32? = nil
    ) {
        self.name = name
        self.light = light
        self.dark = dark
        self.highContrastLight = highContrastLight
        self.highContrastDark = highContrastDark
    }

    public func value(_ scheme: DGColorScheme, highContrast: Bool = false) -> UInt32 {
        switch (scheme, highContrast) {
        case (.light, true): highContrastLight ?? light
        case (.dark, true): highContrastDark ?? dark
        case (.light, false): light
        case (.dark, false): dark
        }
    }
    public func hex(_ scheme: DGColorScheme, highContrast: Bool = false) -> String {
        String(format: "#%06X", value(scheme, highContrast: highContrast))
    }
    public static func rgb(_ hex: UInt32) -> (r: Double, g: Double, b: Double) {
        (Double((hex >> 16) & 0xFF) / 255, Double((hex >> 8) & 0xFF) / 255, Double(hex & 0xFF) / 255)
    }
    /// Parses "#RRGGBB" (round-trip partner of `hex`).
    public static func parse(hex: String) -> UInt32? {
        guard hex.hasPrefix("#"), hex.count == 7 else { return nil }
        return UInt32(hex.dropFirst(), radix: 16)
    }
}

/// Every colour token of the spec. Names match the spec (kebab-case -> camelCase).
public enum DGColor {
    // 5.1 surfaces and text
    public static let bg = ColorToken("bg", light: 0xF4F5F7, dark: 0x121418, highContrastLight: 0xF4F5F7, highContrastDark: 0x0B0D10)
    public static let surface = ColorToken("surface", light: 0xFFFFFF, dark: 0x1B1E23, highContrastLight: 0xFFFFFF, highContrastDark: 0x14171C)
    public static let surfaceRaised = ColorToken("surface-raised", light: 0xFFFFFF, dark: 0x242830, highContrastLight: 0xFFFFFF, highContrastDark: 0x2C313C)
    public static let surfaceSunken = ColorToken("surface-sunken", light: 0xECEEF1, dark: 0x0E1013, highContrastLight: 0xE2E5EB, highContrastDark: 0x090B0E)
    public static let borderSubtle = ColorToken("border-subtle", light: 0xD8DCE2, dark: 0x2D323B, highContrastLight: 0x6A7280, highContrastDark: 0x7C8696)
    public static let borderStrong = ColorToken("border-strong", light: 0x7C8493, dark: 0x6B7482, highContrastLight: 0x4A5260, highContrastDark: 0x9BA5B5)
    public static let text = ColorToken("text", light: 0x1A1D21, dark: 0xECEFF3, highContrastLight: 0x000000, highContrastDark: 0xFFFFFF)
    public static let textSecondary = ColorToken("text-secondary", light: 0x555D6B, dark: 0xA7AFBC, highContrastLight: 0x2E3440, highContrastDark: 0xD3D9E3)
    public static let textTertiary = ColorToken("text-tertiary", light: 0x626977, dark: 0x8E97A5, highContrastLight: 0x3D4452, highContrastDark: 0xBCC4D0)
    public static let accent = ColorToken("accent", light: 0x2B5FD9, dark: 0x7FA5FF, highContrastLight: 0x1A45B5, highContrastDark: 0xA3C0FF)
    public static let onAccent = ColorToken("on-accent", light: 0xFFFFFF, dark: 0x0B1020)
    public static let accentSubtle = ColorToken("accent-subtle", light: 0xE4ECFC, dark: 0x1F2C4A, highContrastLight: 0xD0DFFA, highContrastDark: 0x283A63)
    public static let focus = ColorToken("focus", light: 0x2B5FD9, dark: 0x7FA5FF, highContrastLight: 0x1A45B5, highContrastDark: 0xA3C0FF)
    // 5.2 semantic state colours
    public static let stateOk = ColorToken("state-ok", light: 0x1B7A3A, dark: 0x4CC27A, highContrastLight: 0x115C2A, highContrastDark: 0x6EE09B)
    public static let stateWarn = ColorToken("state-warn", light: 0x8A5700, dark: 0xE8B04B, highContrastLight: 0x694100, highContrastDark: 0xF5C76B)
    public static let stateError = ColorToken("state-error", light: 0xC0262D, dark: 0xFF7A7A, highContrastLight: 0x99181E, highContrastDark: 0xFF9E9E)
    public static let stateIncoming = ColorToken("state-incoming", light: 0x2B5FD9, dark: 0x7FA5FF, highContrastLight: 0x1A45B5, highContrastDark: 0xA3C0FF)
    public static let stateEnded = ColorToken("state-ended", light: 0x5E6674, dark: 0x9AA3B0, highContrastLight: 0x3A414E, highContrastDark: 0xC4CCD8)
    public static let destructive = ColorToken("destructive", light: 0xC0262D, dark: 0xFF7A7A, highContrastLight: 0x99181E, highContrastDark: 0xFF9E9E)
    /// Text on a filled destructive button (spec 5.2: #FFFFFF / #1A0505).
    public static let onDestructive = ColorToken("on-destructive", light: 0xFFFFFF, dark: 0x1A0505)

    public static let all: [ColorToken] = [
        bg, surface, surfaceRaised, surfaceSunken, borderSubtle, borderStrong, text, textSecondary,
        textTertiary, accent, onAccent, accentSubtle, focus, stateOk, stateWarn, stateError,
        stateIncoming, stateEnded, destructive, onDestructive,
    ]
}
