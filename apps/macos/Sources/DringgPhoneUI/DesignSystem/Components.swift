import DringgKit
import SwiftUI

/// Icon for a `StatePresentation` (spinner, ring pulse or static symbol).
struct DGIconView: View {
    let icon: DGIcon
    let color: Color
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var pulse = false

    var body: some View {
        switch icon {
        case .symbol(let name):
            Image(systemName: name).symbolRenderingMode(.hierarchical).foregroundStyle(color)
                .frame(width: DGSize.icon, height: DGSize.icon)
        case .spinner:
            // A spinner is an animation; under Reduce Motion show a static glyph.
            if reduceMotion {
                Image(systemName: "ellipsis.circle").foregroundStyle(color).frame(width: DGSize.icon, height: DGSize.icon)
            } else {
                ProgressView().controlSize(.small).scaleEffect(0.7).frame(width: DGSize.icon, height: DGSize.icon)
            }
        case .ringing(let name):
            Image(systemName: name).symbolRenderingMode(.hierarchical).foregroundStyle(color)
                .frame(width: DGSize.icon, height: DGSize.icon)
                .opacity(reduceMotion || !pulse ? 1 : DGMotion.ringMinOpacity)
                .onAppear {
                    guard !reduceMotion else { return }
                    withAnimation(.easeInOut(duration: Double(DGMotion.ringMilliseconds) / 1000).repeatForever(autoreverses: true)) {
                        pulse = true
                    }
                }
        }
    }
}

/// Account status pill (spec 7): 20 pt, pill radius, 8 pt dot + label; tooltip carries SIP status and reason.
public struct AccountStatusPill: View {
    let presentation: StatePresentation
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var dim = false

    public init(state: RegistrationState, sipStatus: Int32 = 0, reason: String = "", network: NetworkStatus = .online) {
        presentation = RegistrationPresentation.make(state: state, sipStatus: sipStatus, reason: reason, network: network)
    }

    public var body: some View {
        let color = presentation.color.color
        let animates = presentation.icon == .spinner && !reduceMotion
        HStack(spacing: DGSpace.s1 + 0) {
            Circle().fill(color).frame(width: DGSize.pillDot, height: DGSize.pillDot)
                .opacity(animates && dim ? DGMotion.ringMinOpacity : 1)
            Text(presentation.text).dgText(.label).foregroundStyle(Color.dg.text).lineLimit(1)
        }
        .padding(.horizontal, DGSpace.s2)
        .frame(height: DGSize.pillHeight)
        .background(Capsule().fill(Color.dg.surfaceSunken))
        .overlay(Capsule().strokeBorder(Color.dg.borderSubtle, lineWidth: 1))
        .onAppear {
            guard animates else { return }
            withAnimation(.easeInOut(duration: 0.6).repeatForever(autoreverses: true)) { dim = true }
        }
        .help(presentation.detail ?? presentation.text)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Account status")
        .accessibilityValue(presentation.detail.map { "\(presentation.text), \($0)" } ?? presentation.text)
    }
}

/// Call-state badge: state colour + icon + text (spec 8). Never colour alone.
public struct CallStateBadge: View {
    let presentation: StatePresentation
    public init(_ input: CallPresentationInput) { presentation = CallPresentation.make(input) }
    public init(presentation: StatePresentation) { self.presentation = presentation }

    public var body: some View {
        HStack(spacing: DGSpace.s1) {
            DGIconView(icon: presentation.icon, color: presentation.color.color)
            Text(presentation.text).dgText(.label).foregroundStyle(presentation.color.color).lineLimit(1)
        }
        .help(presentation.detail ?? presentation.text)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(presentation.text)
    }
}

/// Level meter (spec 7): 4 pt bar on `surface-sunken`; fill `ok` to -12 dBFS, `warn` to -3, `error` above.
public enum LevelMath {
    public static let floorDB = -60.0
    /// Fill fraction over [-60, 0] dBFS, clamped.
    public static func fraction(dB: Double) -> Double { min(1, max(0, (dB - floorDB) / -floorDB)) }
    public static func color(dB: Double) -> ColorToken { dB <= -12 ? DGColor.stateOk : (dB <= -3 ? DGColor.stateWarn : DGColor.stateError) }
}

public struct LevelMeter: View {
    let dB: Double
    let label: String

    public init(dB: Double, label: String = "Level") { self.dB = dB; self.label = label }

    public var body: some View {
        GeometryReader { geo in
            ZStack(alignment: .leading) {
                Capsule().fill(Color.dg.surfaceSunken)
                Capsule().fill(LevelMath.color(dB: dB).color)
                    .frame(width: geo.size.width * LevelMath.fraction(dB: dB))
            }
        }
        .frame(height: DGSize.meterHeight)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(label)
        .accessibilityValue(String(format: "%.0f dB", dB))
    }
}

// MARK: Buttons

public enum DGButtonKind: Sendable, CaseIterable { case primary, secondary, tertiary, destructive }

/// Compact desktop button (28 pt tall, `radius-md`): primary, secondary, tertiary, destructive.
public struct DGButtonStyle: ButtonStyle {
    let kind: DGButtonKind
    public init(_ kind: DGButtonKind = .secondary) { self.kind = kind }

    public func makeBody(configuration: Configuration) -> some View {
        DGButtonBody(kind: kind, configuration: configuration)
    }
}

private struct DGButtonBody: View {
    let kind: DGButtonKind
    let configuration: ButtonStyle.Configuration
    @Environment(\.isEnabled) private var isEnabled
    @State private var hovering = false

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: DGRadius.md, style: .continuous)
        let pressed = configuration.isPressed
        configuration.label
            .dgText(.body)
            .foregroundStyle(foreground)
            .padding(.horizontal, DGSpace.s3)
            .frame(minHeight: DGSize.controlHeight)
            .background(shape.fill(fill))
            .overlay(shape.strokeBorder(stroke, lineWidth: 1))
            .opacity(pressed ? 0.85 : 1)
            .contentShape(shape)
            // Keyboard focus ring: drawn by the system, only on the control that really has focus.
            // (Reading `\.isFocused` here lit up every button, because it reports the focus of the
            // nearest focusable ANCESTOR - the root view - not of the button itself.)
            .contentShape(.focusEffect, shape)
            .onHover { hovering = $0 }
            .dgArrowPointer()
            .dgAnimation(.fast, value: pressed, opacityOnly: true)
            .dgAnimation(.fast, value: hovering, opacityOnly: true)
    }

    private var foreground: Color {
        guard isEnabled else { return Color.dg.textTertiary }
        switch kind {
        case .primary: return Color.dg.onAccent
        case .destructive: return Color.dg.onDestructive
        case .secondary: return Color.dg.text
        case .tertiary: return Color.dg.accent
        }
    }
    private var fill: Color {
        guard isEnabled else { return kind == .tertiary ? .clear : Color.dg.surfaceSunken }
        switch kind {
        case .primary: return Color.dg.accent
        case .destructive: return Color.dg.destructive
        case .secondary: return hovering ? Color.dg.surfaceSunken : Color.dg.surface
        case .tertiary: return hovering ? Color.dg.accentSubtle : .clear
        }
    }
    private var stroke: Color {
        guard isEnabled else { return kind == .secondary ? Color.dg.borderSubtle : .clear }
        return kind == .secondary ? Color.dg.borderStrong : .clear
    }
}

public extension ButtonStyle where Self == DGButtonStyle {
    static func dg(_ kind: DGButtonKind = .secondary) -> DGButtonStyle { DGButtonStyle(kind) }
}

extension View {
    /// Buttons always show the arrow pointer, also right after a text field was being edited
    /// (AppKit otherwise keeps the I-beam until the pointer crosses another cursor rect).
    @ViewBuilder func dgArrowPointer() -> some View {
        if #available(macOS 15.0, *) {
            pointerStyle(.default)
        } else {
            onHover { inside in if inside { NSCursor.arrow.set() } }
        }
    }
}
