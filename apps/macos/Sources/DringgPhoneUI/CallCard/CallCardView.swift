import AppKit
import DringgAppCore
import DringgKit
import SwiftUI

struct CallDuration: View {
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

struct AutoDismissKey: Hashable { let ended: Bool; let delay: TimeInterval? }

extension View {
    /// Collapses an ended card after the spec's delay, unless the presentation says it must stay.
    func autoDismiss(_ call: CallInfo, _ p: CallCardPresentation, store: AppStore) -> some View {
        // Restarts when the card ends or when the presentation lifts its hold (a transfer message was dismissed).
        task(id: AutoDismissKey(ended: call.isEnded, delay: p.autoDismissAfter)) {
            guard call.isEnded, let d = p.autoDismissAfter else { return }
            try? await Task.sleep(for: .seconds(d))
            if !Task.isCancelled { store.dismissCall(call.id) }
        }
    }
}

/// Answer (state-ok fill) and Decline (destructive fill), >= 32 pt.
struct FilledButtonStyle: ButtonStyle {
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
                    if let a = accountTitle { Text(L("to \(a)")).dgText(.caption).foregroundStyle(Color.dg.textSecondary) }
                }
                Spacer(minLength: DGSpace.s2)
                CallStateBadge(presentation: p.state)
            }
            HStack(spacing: DGSpace.s2) {
                Button { Task { await store.answer(call.id) } } label: { Label(L("Answer"), systemImage: "phone.fill") }
                    .buttonStyle(FilledButtonStyle(fill: DGColor.stateOk, foreground: DGColor.onAccent))
                    .accessibilityLabel(L("Answer call from \(p.remoteName)"))
                Button { Task { await store.hangUp(call.id) } } label: { Label(L("Decline"), systemImage: "phone.down.fill") }
                    .buttonStyle(FilledButtonStyle(fill: DGColor.destructive, foreground: DGColor.onDestructive))
                    .accessibilityLabel(L("Decline call from \(p.remoteName)"))
                Spacer(minLength: 0)
            }
        }
        .padding(DGSpace.s4)
        .background(RoundedRectangle(cornerRadius: DGRadius.xl, style: .continuous).fill(Color.dg.surfaceRaised.opacity(1)))
        .dgElevation(.e2, radius: DGRadius.xl)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(L("Incoming call from \(p.remoteName)"))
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
    var contacts: ContactsModel? = nil
    @State private var showKeypad = false
    @State private var transferSheet: TransferSheetModel?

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
                    .accessibilityLabel(p.security == .encrypted ? L("Media encrypted with SRTP") : L("Media not encrypted"))
                }
            }
            .dgText(.caption).foregroundStyle(Color.dg.textSecondary)

            if !p.remoteURI.isEmpty {
                Button {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(p.remoteURI, forType: .string)
                } label: { Label(L("Copy address"), systemImage: "doc.on.doc") }
                    .buttonStyle(.dg(.tertiary)).accessibilityLabel(L("Copy address"))
            }

            if p.showsDuration {
                CallDuration(call: call, style: .display)
                    .foregroundStyle(call.isLocallyHeld ? Color.dg.textSecondary : Color.dg.text)
                    .accessibilityLabel(L("Duration"))
            }

            if let t = p.transfer {
                TransferStatusLine(transfer: t) { store.dismissTransferFailure(call.id) }
            }
            if let session = store.supervisedTransfer, session.sourceID == call.id {
                SupervisedTransferPanel(store: store, session: session)
            }

            if showKeypad && p.actions.contains(.keypad) {
                PadGrid(onKey: { k in Task { await store.sendDTMF(String(k), for: call.id) } }, keyHeight: 36)
                    .frame(maxWidth: 260)
            }

            if p.actions.contains(.dismiss) {
                Button(L("Dismiss")) { store.dismissCall(call.id) }.buttonStyle(.dg(.secondary))
                    .accessibilityLabel(L("Dismiss"))
            } else {
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 76), spacing: DGSpace.s2)], spacing: DGSpace.s3) {
                    CallActionButton(symbol: p.muted ? "mic.slash.fill" : "mic.fill", title: p.muted ? L("Unmute") : L("Mute"), active: p.muted) {
                        Task { await store.toggleMute(call.id) }
                    }
                    .disabled(!p.actions.contains(.mute)).accessibilityValue(p.muted ? L("on") : L("off"))
                    CallActionButton(symbol: p.holdIsResume ? "play.fill" : "pause.fill", title: p.holdIsResume ? L("Resume") : L("Hold"), active: p.holdIsResume) {
                        Task { await store.toggleHold(call.id) }
                    }
                    .disabled(!p.actions.contains(.hold) || store.supervisedTransfer?.sourceID == call.id)
                    CallActionButton(symbol: "phone.arrow.right", title: L("Transfer\u{2026}")) {
                        transferSheet = TransferSheetModel(store: store, callID: call.id, remoteName: p.remoteName, contacts: contacts)
                    }
                    .disabled(!p.transferEnabled || store.supervisedTransfer != nil)
                    .help(p.transferEnabled ? L("Transfer this call to another number") : L("A transfer of this call is in progress"))
                    CallActionButton(symbol: "circle.grid.3x3.fill", title: L("Keypad"), active: showKeypad) { showKeypad.toggle() }
                        .disabled(!p.actions.contains(.keypad) || store.dtmfTarget != call.id)
                        .accessibilityValue(showKeypad ? L("shown") : L("hidden"))
                    CallActionButton(symbol: "phone.down.fill", title: L("Hang up"), destructive: true) {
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
        .sheet(item: $transferSheet) { m in TransferSheet(model: m) { transferSheet = nil } }
    }
}
