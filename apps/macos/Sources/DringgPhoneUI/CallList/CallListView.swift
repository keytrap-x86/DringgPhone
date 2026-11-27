import DringgAppCore
import DringgKit
import SwiftUI

/// One row of the Calls tab: name, state badge, duration and the per-row actions (MAC-007).
struct CallRowView: View {
    let call: CallInfo
    let row: CallRowPresentation
    let accountTitle: String?
    let store: AppStore
    var contacts: ContactsModel? = nil
    @State private var transferSheet: TransferSheetModel?

    var body: some View {
        VStack(alignment: .leading, spacing: DGSpace.s2) {
            HStack(spacing: DGSpace.s2) {
                VStack(alignment: .leading, spacing: 0) {
                    Text(row.remoteName).dgText(.body).lineLimit(1).truncationMode(.middle)
                    if let a = accountTitle { Text(L("to \(a)")).dgText(.caption).foregroundStyle(Color.dg.textSecondary).lineLimit(1) }
                }
                CallStateBadge(presentation: row.state)
                Spacer(minLength: DGSpace.s2)
                if row.showsDuration { CallDuration(call: call).foregroundStyle(Color.dg.textSecondary) }
            }
            if let t = row.transfer {
                TransferStatusLine(transfer: t) { store.dismissTransferFailure(call.id) }
            }
            if let session = store.supervisedTransfer, session.sourceID == call.id {
                SupervisedTransferPanel(store: store, session: session)
            }
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 112), spacing: DGSpace.s2)], spacing: DGSpace.s2) {
                ForEach(row.actions, id: \.self) { a in button(a) }
            }
        }
        .padding(DGSpace.s3)
        .dgElevation(.e1)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(L("Call with \(row.remoteName), \(row.state.text)"))
        .autoDismiss(call, CallCardPresentation.make(call, accountTitle: nil), store: store)
        .sheet(item: $transferSheet) { m in TransferSheet(model: m) { transferSheet = nil } }
    }

    @ViewBuilder private func button(_ a: CallRowAction) -> some View {
        let name = row.remoteName
        switch a {
        case .answer:
            Button { Task { await store.answer(call.id) } } label: { Label(L("Answer"), systemImage: "phone.fill") }
                .buttonStyle(FilledButtonStyle(fill: DGColor.stateOk, foreground: DGColor.onAccent))
                .accessibilityLabel(L("Answer call from \(name)"))
        case .decline:
            Button { Task { await store.hangUp(call.id) } } label: { Label(L("Decline"), systemImage: "phone.down.fill") }
                .buttonStyle(FilledButtonStyle(fill: DGColor.destructive, foreground: DGColor.onDestructive))
                .accessibilityLabel(L("Decline call from \(name)"))
        case .switchTo:
            Button { Task { await store.switchTo(call.id) } } label: { Label(L("Switch to this call"), systemImage: "arrow.left.arrow.right") }
                .buttonStyle(.dg(row.prominent == .switchTo ? .primary : .secondary))
                .disabled(store.supervisedTransfer?.sourceID == call.id)
                .accessibilityLabel(L("Switch to call with \(name)"))
                .help(L("Moves your speaker and microphone to this call. The call that is on the speaker is put on hold."))
        case .hold:
            Button(L("Hold")) { Task { await store.hold(call.id) } }
                .buttonStyle(.dg(.secondary)).disabled(store.supervisedTransfer?.sourceID == call.id)
                .accessibilityLabel(L("Hold call with \(name)"))
        case .transfer:
            Button(L("Transfer\u{2026}")) {
                transferSheet = TransferSheetModel(store: store, callID: call.id, remoteName: name, contacts: contacts)
            }
            .buttonStyle(.dg(.secondary)).disabled(!row.transferEnabled || store.supervisedTransfer != nil)
            .accessibilityLabel(L("Transfer call with \(name)"))
            .help(row.transferEnabled ? L("Transfer this call to another number") : L("A transfer of this call is in progress"))
        case .hangUp:
            Button(L("Hang up")) { Task { await store.hangUp(call.id) } }
                .buttonStyle(.dg(.destructive)).accessibilityLabel(L("Hang up call with \(name)"))
        case .dismiss:
            Button(L("Dismiss")) { store.dismissCall(call.id) }.buttonStyle(.dg(.secondary)).accessibilityLabel(L("Dismiss"))
        }
    }
}

/// Calls screen (U-02, MAC-007): every call (the core allows 4) as a row; the call on the speaker is expanded as the card.
/// The core holds other calls itself when one is answered or resumed and never resumes one by itself, so after the
/// focused call ends the held calls stay held and "Switch to this call" is the way back.
struct CallsView: View {
    let store: AppStore
    let audio: AudioDeviceModel
    var contacts: ContactsModel? = nil

    var body: some View {
        let s = store.state
        let rows = CallListPresentation.rows(s)
        let expanded = CallListPresentation.expandedCallID(s)
        if rows.isEmpty {
            VStack(spacing: DGSpace.s2) {
                Image(systemName: "phone").symbolRenderingMode(.hierarchical).font(.system(size: 28))
                    .foregroundStyle(Color.dg.textSecondary).accessibilityHidden(true)
                Text(L("No calls")).dgText(.title)
                Text(L("Calls appear here.")).dgText(.body).foregroundStyle(Color.dg.textSecondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ScrollView {
                VStack(spacing: DGSpace.s2) {
                    if !s.liveCalls.isEmpty { MicrophoneAccessNotice(model: audio) }
                    if !s.liveCalls.isEmpty { CallAudioControls(audio: audio) }
                    if let notice = AudioNotice.make(s) {
                        // "Connecting audio..." / "Audio could not be started: ..." while a call is live (the call goes on).
                        VStack(alignment: .leading, spacing: 2) {
                            Text(notice.text).dgText(.caption)
                            if let d = notice.detail { Text(d).dgText(.caption).foregroundStyle(Color.dg.textSecondary) }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityElement(children: .combine)
                    }
                    if let hint = CallListPresentation.nothingOnSpeakerHint(s) {
                        Label(hint, systemImage: "speaker.slash").dgText(.caption).foregroundStyle(Color.dg.textSecondary)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    ForEach(rows) { row in
                        if let c = s.calls[row.id] {
                            if row.id == expanded {
                                CallCardView(call: c, accountTitle: store.accountTitle(for: c), store: store, contacts: contacts)
                            } else {
                                CallRowView(call: c, row: row, accountTitle: store.accountTitle(for: c), store: store, contacts: contacts)
                            }
                        }
                    }
                    if s.liveCalls.count >= Engine.maxCalls {
                        Text(L("Maximum of \(Engine.maxCalls) calls. End one to place or answer another."))
                            .dgText(.caption).foregroundStyle(Color.dg.textSecondary).frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .padding(DGSpace.s4)
            }
        }
    }
}
