import AppKit
import DringgAppCore
import SwiftUI

extension ColorToken {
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
        let c = ColorToken.rgb(value(scheme == .dark ? .dark : .light))
        return Color(.sRGB, red: c.r, green: c.g, blue: c.b, opacity: 1)
    }

    public func hex(_ scheme: ColorScheme) -> String { hex(scheme == .dark ? DGColorScheme.dark : DGColorScheme.light) }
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
