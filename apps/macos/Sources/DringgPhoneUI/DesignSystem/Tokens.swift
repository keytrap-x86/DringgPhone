import DringgAppCore
import SwiftUI

extension DGFontWeight {
    var swiftUI: Font.Weight {
        switch self { case .regular: .regular; case .medium: .medium; case .semibold: .semibold }
    }
}

extension DGTypeStyle {
    public var font: Font {
        // `body` (13 pt) is exactly the macOS body text style; the rest have no
        // matching macOS text style at these sizes, so they use system (SF Pro) at the spec size.
        let f: Font = name == "body" ? .body : .system(size: size, weight: weight.swiftUI)
        return tabularFigures ? f.monospacedDigit() : f
    }
}

public extension View {
    /// Applies a type-scale role (font, line spacing, tabular figures where specified).
    func dgText(_ style: DGTypeStyle) -> some View {
        font(style.font).lineSpacing(style.lineSpacing)
    }
}

extension DGMotion {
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

extension DGElevation {
    var shadow: (y: CGFloat, blur: CGFloat, light: Double, dark: Double)? { DGElevation.shadowSpec(self) }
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
