import AppKit
import DringgKit
import SwiftUI

private struct CallDuration: View {
    let call: CallInfo
    var style: DGTypeStyle = .body
    var body: some View {
        if call.isEnded {
            Text(DurationFormat.string(call.duration(at: call.endTime ?? Date()) ?? 0)).dgText(style)
        } else {
            // One shared 1 Hz timeline per visible card; it stops when the view goes away.
            TimelineView(.periodic(from: .now, by: 1)) { ctx in
                Text(DurationFormat.string(call.duration(at: ctx.date) ?? 0)).dgText(style)
            }
        }
    }
}

private extension View {
    /// Collapses an ended card after the spec's delay, unless the presentation says it must stay.
    func autoDismiss(_ call: CallInfo, _ p: CallCardPresentation, store: AppStore) -> some View {
        task(id: call.isEnded) {
            guard call.isEnded, let d = p.autoDismissAfter else { return }
            try? await Task.sleep(for: .seconds(d))
            if !Task.isCancelled { store.dismissCall(call.id) }
        }
    }
}

/// Answer (state-ok fill) and Decline (destructive fill), >= 32 pt.
private struct FilledButtonStyle: ButtonStyle {
    let fill: ColorToken
    let foreground: ColorToken
    @Environment(\.isEnabled) private var isEnabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .dgText(.label)
            .foregroundStyle(foreground.color)
            .padding(.horizontal, DGSpace.s4)
            .frame(minHeight: 32)
            .background(RoundedRectangle(cornerRadius: DGRadius.md, style: .continuous).fill(fill.color))
            .opacity(configuration.isPressed || !isEnabled ? 0.7 : 1)
    }
}

/// In-window incoming call presentation (spec 7). System notifications are MAC-008.
struct IncomingCallBanner: View {
    let call: CallInfo
    let accountTitle: String?
    let store: AppStore

    var body: some View {
        let p = CallCardPresentation.make(call, accountTitle: accountTitle)
        VStack(alignment: .leading, spacing: DGSpace.s3) {
            HStack {
                VStack(alignment: .leading, spacing: 0) {
                    Text(p.remoteName).dgText(.title).lineLimit(1)
                    Text(p.remoteURI).dgText(.caption).foregroundStyle(Color.dg.textSecondary).lineLimit(1)
                    if let a = accountTitle { Text("to \(a)").dgText(.caption).foregroundStyle(Color.dg.textSecondary) }
                }
                Spacer(minLength: DGSpace.s2)
                CallStateBadge(presentation: p.state)
            }
            HStack(spacing: DGSpace.s2) {
                Button { Task { await store.answer(call.id) } } label: { Label("Answer", systemImage: "phone.fill") }
                    .buttonStyle(FilledButtonStyle(fill: DGColor.stateOk, foreground: DGColor.onAccent))
                    .accessibilityLabel("Answer call from \(p.remoteName)")
                Button { Task { await store.hangUp(call.id) } } label: { Label("Decline", systemImage: "phone.down.fill") }
                    .buttonStyle(FilledButtonStyle(fill: DGColor.destructive, foreground: DGColor.onDestructive))
                    .accessibilityLabel("Decline call from \(p.remoteName)")
                Spacer(minLength: 0)
            }
        }
        .padding(DGSpace.s4)
        .background(RoundedRectangle(cornerRadius: DGRadius.xl, style: .continuous).fill(Color.dg.surfaceRaised.opacity(1)))
        .dgElevation(.e2, radius: DGRadius.xl)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Incoming call from \(p.remoteName)")
    }
}

private struct CallActionButton: View {
    let symbol: String
    let title: String
    var active = false
    var destructive = false
    let action: () -> Void
    @Environment(\.isEnabled) private var isEnabled

    var body: some View {
        Button(action: action) {
            VStack(spacing: DGSpace.s1) {
                Image(systemName: symbol).font(.system(size: 16, weight: .medium)).frame(width: 40, height: 32)
                    .background(RoundedRectangle(cornerRadius: DGRadius.md, style: .continuous)
                        .fill(destructive ? Color.dg.destructive : (active ? Color.dg.accentSubtle : Color.dg.surfaceSunken)))
                    .foregroundStyle(destructive ? Color.dg.onDestructive : (isEnabled ? Color.dg.text : Color.dg.textTertiary))
                Text(title).dgText(.caption).foregroundStyle(isEnabled ? Color.dg.textSecondary : Color.dg.textTertiary)
            }
            .frame(minWidth: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(title)
    }
}

struct CallCardView: View {
    let call: CallInfo
    let accountTitle: String?
    let store: AppStore
    @State private var showKeypad = false

    var body: some View {
        let p = CallCardPresentation.make(call, accountTitle: accountTitle)
        VStack(alignment: .leading, spacing: DGSpace.s3) {
            HStack(alignment: .firstTextBaseline) {
                VStack(alignment: .leading, spacing: 0) {
                    Text(p.remoteName).dgText(.title).lineLimit(1).truncationMode(.middle)
                    if p.remoteName != p.remoteURI && !p.remoteURI.isEmpty {
                        Text(p.remoteURI).dgText(.caption).foregroundStyle(Color.dg.textSecondary).lineLimit(1).truncationMode(.middle)
                    }
                }
                Spacer(minLength: DGSpace.s2)
                CallStateBadge(presentation: p.state)
            }
            HStack(spacing: DGSpace.s2) {
                if let a = p.accountTitle { Text(a).lineLimit(1) }
                if let codec = p.codec { Text("\u{00B7} \(codec)") }
                if let s = p.securityText {
                    HStack(spacing: DGSpace.s1) {
                        Image(systemName: p.security == .encrypted ? "lock.fill" : "lock.open.trianglebadge.exclamationmark.fill")
                        Text(s)
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityLabel(p.security == .encrypted ? "Media encrypted with SRTP" : "Media not encrypted")
                }
            }
            .dgText(.caption).foregroundStyle(Color.dg.textSecondary)

            if p.showsDuration {
                CallDuration(call: call, style: .display)
                    .foregroundStyle(call.isLocallyHeld ? Color.dg.textSecondary : Color.dg.text)
                    .accessibilityLabel("Duration")
            }

            if showKeypad && p.actions.contains(.keypad) {
                PadGrid(onKey: { k in Task { await store.sendDTMF(String(k), for: call.id) } }, keyHeight: 36)
                    .frame(maxWidth: 260)
            }

            if p.actions.contains(.dismiss) {
                Button("Dismiss") { store.dismissCall(call.id) }.buttonStyle(.dg(.secondary))
                    .accessibilityLabel("Dismiss")
            } else {
                // Order per spec: mute, hold, (transfer: later), dial pad, (add call: later), hang up last.
                HStack(spacing: DGSpace.s3) {
                    CallActionButton(symbol: p.muted ? "mic.slash.fill" : "mic.fill", title: p.muted ? "Unmute" : "Mute", active: p.muted) {
                        Task { await store.toggleMute(call.id) }
                    }
                    .disabled(!p.actions.contains(.mute)).accessibilityValue(p.muted ? "on" : "off")
                    CallActionButton(symbol: p.holdIsResume ? "play.fill" : "pause.fill", title: p.holdIsResume ? "Resume" : "Hold", active: p.holdIsResume) {
                        Task { await store.toggleHold(call.id) }
                    }
                    .disabled(!p.actions.contains(.hold))
                    CallActionButton(symbol: "circle.grid.3x3.fill", title: "Keypad", active: showKeypad) { showKeypad.toggle() }
                        .disabled(!p.actions.contains(.keypad)).accessibilityValue(showKeypad ? "shown" : "hidden")
                    Spacer(minLength: 0)
                    CallActionButton(symbol: "phone.down.fill", title: "Hang up", destructive: true) {
                        Task { await store.hangUp(call.id) }
                    }
                    .disabled(!p.actions.contains(.hangUp))
                }
            }
        }
        .padding(DGSpace.s4)
        .dgElevation(.e1)
        .accessibilityElement(children: .contain)
        .autoDismiss(call, p, store: store)
    }
}

/// Non-focused call: one row with name, state, duration and Resume/Hang up (spec 7, multi-call list).
struct CompactCallRow: View {
    let call: CallInfo
    let store: AppStore

    var body: some View {
        let p = CallCardPresentation.make(call, accountTitle: nil)
        HStack(spacing: DGSpace.s2) {
            Text(p.remoteName).dgText(.body).lineLimit(1).truncationMode(.middle)
            CallStateBadge(presentation: p.state)
            Spacer(minLength: DGSpace.s2)
            if p.showsDuration { CallDuration(call: call).foregroundStyle(Color.dg.textSecondary) }
            if p.actions.contains(.hold) {
                Button(p.holdIsResume ? "Resume" : "Hold") { Task { await store.toggleHold(call.id) } }
                    .buttonStyle(.dg(.secondary)).accessibilityLabel(p.holdIsResume ? "Resume call with \(p.remoteName)" : "Hold call with \(p.remoteName)")
            }
            if p.actions.contains(.hangUp) {
                Button("Hang up") { Task { await store.hangUp(call.id) } }.buttonStyle(.dg(.destructive))
                    .accessibilityLabel("Hang up call with \(p.remoteName)")
            }
            if p.actions.contains(.dismiss) {
                Button("Dismiss") { store.dismissCall(call.id) }.buttonStyle(.dg(.secondary))
            }
        }
        .padding(DGSpace.s3)
        .dgElevation(.e1)
        .accessibilityElement(children: .contain)
        .autoDismiss(call, p, store: store)
    }
}

/// Calls screen (U-02): the focused call expanded, others as compact rows. Incoming calls are shown by the
/// banner. Not handled here (MAC-007): choosing the focused call, swap, transfer, merge, add call, 4-call cap.
struct CallsView: View {
    let store: AppStore

    var body: some View {
        let shown = store.state.callList.filter { $0.state != .incoming }
        let focusedID = store.focusedCall.flatMap { f in shown.contains { $0.id == f.id } ? f.id : nil } ?? shown.first?.id
        if shown.isEmpty {
            VStack(spacing: DGSpace.s2) {
                Image(systemName: "phone").symbolRenderingMode(.hierarchical).font(.system(size: 28))
                    .foregroundStyle(Color.dg.textSecondary).accessibilityHidden(true)
                Text("No calls").dgText(.title)
                Text("Calls appear here.").dgText(.body).foregroundStyle(Color.dg.textSecondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ScrollView {
                VStack(spacing: DGSpace.s2) {
                    ForEach(shown) { c in
                        if c.id == focusedID {
                            CallCardView(call: c, accountTitle: accountTitle(c), store: store)
                        } else {
                            CompactCallRow(call: c, store: store)
                        }
                    }
                }
                .padding(DGSpace.s4)
            }
        }
    }

    private func accountTitle(_ c: CallInfo) -> String? { store.accountTitle(for: c) }
}
