import DringgAppCore
import DringgKit
import SwiftUI

/// Renders every token and shared component. Shown side by side in light and dark.
public struct DesignGallery: View {
    public init() {}
    public var body: some View {
        ScrollView(.horizontal) {
            HStack(alignment: .top, spacing: 0) {
                GalleryPanel().environment(\.colorScheme, .light)
                GalleryPanel().environment(\.colorScheme, .dark)
            }
        }
        .frame(minWidth: 760, minHeight: 600)
    }
}

private struct GalleryPanel: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: DGSpace.s6) {
                Text(scheme == .dark ? "Dark" : "Light").dgText(.heading)
                section("Colours") {
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 110), spacing: DGSpace.s2)], alignment: .leading, spacing: DGSpace.s2) {
                        ForEach(DGColor.all, id: \.name) { t in
                            VStack(alignment: .leading, spacing: 2) {
                                RoundedRectangle(cornerRadius: DGRadius.sm).fill(t.color(for: scheme)).frame(height: 28)
                                    .overlay(RoundedRectangle(cornerRadius: DGRadius.sm).strokeBorder(Color.dg.borderSubtle))
                                Text(t.name).dgText(.caption)
                                Text(t.hex(scheme)).dgText(.caption).foregroundStyle(Color.dg.textSecondary)
                            }
                        }
                    }
                }
                section("Type scale") {
                    ForEach(DGTypeStyle.all, id: \.name) { s in
                        Text("\(s.name) \(Int(s.size))/\(Int(s.lineHeight)) 0123456789").dgText(s)
                    }
                }
                section("Spacing and radii") {
                    HStack(alignment: .bottom, spacing: DGSpace.s2) {
                        ForEach(DGSpace.scale, id: \.self) { v in
                            Rectangle().fill(Color.dg.accent).frame(width: max(v, 1), height: 16)
                        }
                    }
                    HStack(spacing: DGSpace.s2) {
                        ForEach([DGRadius.sm, DGRadius.md, DGRadius.lg, DGRadius.xl], id: \.self) { r in
                            RoundedRectangle(cornerRadius: r).fill(Color.dg.surfaceSunken).frame(width: 40, height: 28)
                                .overlay(RoundedRectangle(cornerRadius: r).strokeBorder(Color.dg.borderStrong))
                        }
                    }
                }
                section("Elevation") {
                    HStack(spacing: DGSpace.s4) {
                        ForEach([DGElevation.e0, .e1, .e2, .e3], id: \.self) { e in
                            Text("\(String(describing: e))").dgText(.caption).frame(width: 52, height: 40).dgElevation(e)
                        }
                    }.padding(DGSpace.s2)
                }
                section("Account status pill") {
                    HStack { AccountStatusPill(state: .registered); AccountStatusPill(state: .inProgress); AccountStatusPill(state: .failed, sipStatus: 403, reason: "Forbidden") }
                    HStack { AccountStatusPill(state: .none); AccountStatusPill(state: .unknown(9)) }
                }
                section("Call state badge") {
                    let cases: [CallPresentationInput] = [
                        .init(state: .dialing), .init(state: .ringing), .init(state: .incoming, direction: .incoming),
                        .init(state: .connecting), .init(state: .active, media: .active),
                        .init(state: .active, media: .active, muted: true), .init(state: .active, media: .localHold),
                        .init(state: .active, media: .remoteHold), .init(state: .active, media: .error),
                        .init(state: .ended, sipStatus: 200, wasConnected: true), .init(state: .ended, sipStatus: 486),
                        .init(state: .ended, sipStatus: 603), .init(state: .ended, sipStatus: 404, reason: "Not Found"),
                        .init(state: .ended, direction: .incoming),
                    ]
                    VStack(alignment: .leading, spacing: DGSpace.s2) {
                        ForEach(cases.indices, id: \.self) { CallStateBadge(cases[$0]) }
                    }
                }
                section("Level meter") {
                    ForEach([-60.0, -30.0, -12.0, -6.0, -1.0], id: \.self) { v in
                        HStack { Text(String(format: "%.0f dB", v)).dgText(.caption).frame(width: 48, alignment: .leading); LevelMeter(dB: v) }
                    }
                }
                section("Buttons") {
                    HStack {
                        Button("Primary") {}.buttonStyle(.dg(.primary))
                        Button("Secondary") {}.buttonStyle(.dg(.secondary))
                        Button("Tertiary") {}.buttonStyle(.dg(.tertiary))
                        Button("Hang up") {}.buttonStyle(.dg(.destructive))
                    }
                    HStack {
                        Button("Disabled") {}.buttonStyle(.dg(.primary)).disabled(true)
                        Button("Disabled") {}.buttonStyle(.dg(.secondary)).disabled(true)
                    }
                }
            }
            .padding(DGSpace.s4)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .frame(width: 380)
        .background(Color.dg.bg)
        .foregroundStyle(Color.dg.text)
    }

    private func section<C: View>(_ title: String, @ViewBuilder _ content: () -> C) -> some View {
        VStack(alignment: .leading, spacing: DGSpace.s2) {
            Text(title).dgText(.title)
            content()
        }
    }
}

#Preview("Design gallery") { DesignGallery() }
