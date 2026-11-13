import SwiftUI

/// Design tokens from docs/specifications/ui-design-system.md (sections 2, 3, 4).
/// Values are logical points (macOS: 1 pt == 1 spec px).
public enum DGSpace {
    public static let s0: CGFloat = 0
    public static let s1: CGFloat = 4
    public static let s2: CGFloat = 8
    public static let s3: CGFloat = 12
    public static let s4: CGFloat = 16
    public static let s5: CGFloat = 20
    public static let s6: CGFloat = 24
    public static let s8: CGFloat = 32
    public static let s10: CGFloat = 40
    public static let s12: CGFloat = 48
    /// The spec's scale in order, for tests and the gallery.
    public static let scale: [CGFloat] = [s0, s1, s2, s3, s4, s5, s6, s8, s10, s12]
}

public enum DGRadius {
    public static let sm: CGFloat = 4
    public static let md: CGFloat = 6
    public static let lg: CGFloat = 8
    public static let xl: CGFloat = 12
    public static let pill: CGFloat = 999
}

public enum DGStroke {
    /// 1 device pixel on high-DPI: callers use `hairline(scale:)`.
    public static let hairlinePoints: CGFloat = 1
    public static func hairline(displayScale: CGFloat) -> CGFloat { 1 / max(displayScale, 1) }
    public static let focusWidth: CGFloat = 2
    public static let focusOffset: CGFloat = 2
}

public enum DGSize {
    public static let controlHeight: CGFloat = 28       // buttons
    public static let textInputHeight: CGFloat = 32
    public static let row: CGFloat = 36
    public static let icon: CGFloat = 16
    public static let pillHeight: CGFloat = 20
    public static let pillDot: CGFloat = 8
    public static let meterHeight: CGFloat = 4
    public static let topBar: CGFloat = 40
    public static let bottomNav: CGFloat = 48
    public static let minWindow = CGSize(width: 320, height: 480)
    public static let defaultWindow = CGSize(width: 360, height: 600)
}

// MARK: Type scale

public struct DGTypeStyle: Sendable, Hashable {
    public let name: String
    public let size: CGFloat
    public let lineHeight: CGFloat
    public let weight: Font.Weight
    public let tabularFigures: Bool

    public var font: Font {
        // `body` (13 pt) is exactly the macOS body text style; the rest have no
        // matching macOS text style at these sizes, so they use system (SF Pro) at the spec size.
        let f: Font = name == "body" ? .body : .system(size: size, weight: weight)
        return tabularFigures ? f.monospacedDigit() : f
    }
    /// Extra inter-line spacing that yields the spec line height.
    public var lineSpacing: CGFloat { max(0, lineHeight - size * 1.2) }

    public static let caption = DGTypeStyle(name: "caption", size: 11, lineHeight: 16, weight: .regular, tabularFigures: false)
    public static let label = DGTypeStyle(name: "label", size: 12, lineHeight: 16, weight: .medium, tabularFigures: false)
    public static let body = DGTypeStyle(name: "body", size: 13, lineHeight: 20, weight: .regular, tabularFigures: false)
    public static let title = DGTypeStyle(name: "title", size: 15, lineHeight: 20, weight: .semibold, tabularFigures: false)
    public static let heading = DGTypeStyle(name: "heading", size: 20, lineHeight: 28, weight: .semibold, tabularFigures: false)
    public static let display = DGTypeStyle(name: "display", size: 28, lineHeight: 36, weight: .regular, tabularFigures: true)
    public static let all: [DGTypeStyle] = [.caption, .label, .body, .title, .heading, .display]
}

public extension View {
    /// Applies a type-scale role (font, line spacing, tabular figures where specified).
    func dgText(_ style: DGTypeStyle) -> some View {
        font(style.font).lineSpacing(style.lineSpacing)
    }
}

// MARK: Motion

public struct DGMotion: Sendable, Hashable {
    public let name: String
    public let milliseconds: Int
    public let curve: (Double, Double, Double, Double)

    public static func == (l: DGMotion, r: DGMotion) -> Bool { l.name == r.name }
    public func hash(into h: inout Hasher) { h.combine(name) }

    public var duration: Double { Double(milliseconds) / 1000 }

    public static let instant = DGMotion(name: "motion-instant", milliseconds: 0, curve: (0, 0, 1, 1))
    public static let fast = DGMotion(name: "motion-fast", milliseconds: 100, curve: (0.2, 0, 0, 1))
    public static let base = DGMotion(name: "motion-base", milliseconds: 160, curve: (0.2, 0, 0, 1))
    public static let slow = DGMotion(name: "motion-slow", milliseconds: 240, curve: (0.2, 0, 0, 1))
    /// Ringing pulse: 1200 ms loop, ease-in-out, opacity 100 % to 60 %.
    public static let ringMilliseconds = 1200
    public static let ringMinOpacity = 0.6

    /// Reduced motion: all durations become instant (opacity cross-fades <= 100 ms are the only exception,
    /// which `fast` already satisfies, so `fast` is kept for opacity-only changes via `opacityOnly`).
    public func animation(reduceMotion: Bool, opacityOnly: Bool = false) -> Animation? {
        if reduceMotion && !(opacityOnly && milliseconds <= 100) { return nil }
        if milliseconds == 0 { return nil }
        return .timingCurve(curve.0, curve.1, curve.2, curve.3, duration: duration)
    }
}

public extension View {
    /// Animates `value` changes with a motion token, honouring Reduce Motion.
    func dgAnimation<V: Equatable>(_ motion: DGMotion, value: V, opacityOnly: Bool = false) -> some View {
        modifier(DGAnimationModifier(motion: motion, value: value, opacityOnly: opacityOnly))
    }
}

private struct DGAnimationModifier<V: Equatable>: ViewModifier {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    let motion: DGMotion
    let value: V
    let opacityOnly: Bool
    func body(content: Content) -> some View {
        content.animation(motion.animation(reduceMotion: reduceMotion, opacityOnly: opacityOnly), value: value)
    }
}

// MARK: Elevation

public enum DGElevation: Sendable, CaseIterable {
    case e0, e1, e2, e3
    /// (y, blur, light alpha, dark alpha) from spec section 4.
    var shadow: (y: CGFloat, blur: CGFloat, light: Double, dark: Double)? {
        switch self {
        case .e0: nil
        case .e1: (1, 2, 0.08, 0)        // dark: no shadow, raised surface + border
        case .e2: (4, 12, 0.16, 0.40)
        case .e3: (8, 24, 0.24, 0.56)
        }
    }
    public static func shadowSpec(_ e: DGElevation) -> (y: CGFloat, blur: CGFloat, light: Double, dark: Double)? { e.shadow }
}

public extension View {
    /// Surface with the spec's elevation: elev-1 cards get a hairline border; dark themes use the raised surface.
    func dgElevation(_ e: DGElevation, radius: CGFloat = DGRadius.lg) -> some View {
        modifier(DGElevationModifier(elevation: e, radius: radius))
    }
}

private struct DGElevationModifier: ViewModifier {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.displayScale) private var displayScale
    let elevation: DGElevation
    let radius: CGFloat
    func body(content: Content) -> some View {
        let dark = scheme == .dark
        let fill: Color = (dark && elevation != .e0) ? Color.dg.surfaceRaised : Color.dg.surface
        let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
        let spec = elevation.shadow
        content
            .background(shape.fill(fill))
            .overlay {
                if elevation == .e1 { shape.strokeBorder(Color.dg.borderSubtle, lineWidth: DGStroke.hairline(displayScale: displayScale)) }
            }
            .shadow(color: .black.opacity(spec.map { dark ? $0.dark : $0.light } ?? 0),
                    radius: (spec?.blur ?? 0) / 2, x: 0, y: spec?.y ?? 0)
    }
}
