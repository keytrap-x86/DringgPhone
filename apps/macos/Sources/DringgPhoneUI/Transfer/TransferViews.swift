import DringgAppCore
import DringgKit
import SwiftUI

struct TransferSheet: View {
    @Bindable var model: TransferSheetModel
    let close: () -> Void
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: DGSpace.s3) {
            Text(L("Transfer call")).dgText(.heading)
            Picker(L("Transfer type"), selection: $model.mode) {
                Text(L("Blind transfer")).tag(TransferMode.blind)
                Text(L("Supervised transfer")).tag(TransferMode.supervised)
            }
            .pickerStyle(.segmented)
            .disabled(model.submitting)
            Text(model.mode == .supervised ? L("Speak privately before connecting your caller.") : L("Send your caller directly to the destination."))
                .dgText(.body).foregroundStyle(Color.dg.textSecondary)
            if model.hasContacts {
                TextField(L("Search contacts"), text: $model.contactQuery).textFieldStyle(.roundedBorder)
                    .accessibilityLabel(L("Search contacts"))
                Picker(L("Contact"), selection: Binding(get: { model.selectedContact?.id }, set: { model.selectContact($0) })) {
                    Text(L("Type a number")).tag(Optional<UUID>.none)
                    ForEach(model.contactChoices) { person in
                        Text(person.needsNumberChoice ? L("\(person.name) · \(person.numbers.count) numbers")
                                                      : "\(person.name) · \(TransferContact.numberLabel(person.numbers[0]))")
                            .tag(Optional(person.id))
                    }
                }
                .disabled(model.submitting)
                if let person = model.selectedContact, person.needsNumberChoice {
                    Picker(L("Number"), selection: Binding(get: { model.selectedNumberID }, set: { model.selectNumber($0) })) {
                        if model.selectedNumberID == nil { Text(L("Choose a number")).tag(Optional<UUID>.none) }
                        ForEach(person.numbers) { entry in
                            Text(TransferContact.numberLabel(entry)).tag(Optional(entry.id))
                        }
                    }
                    .disabled(model.submitting)
                }
                if model.contactChoicesTruncated {
                    Text(L("Showing the first 64 contacts. Refine your search.")).dgText(.caption).foregroundStyle(Color.dg.textSecondary)
                }
            }
            if let e = model.contactsError {
                Text(e.detail).dgText(.caption).foregroundStyle(Color.dg.textSecondary).fixedSize(horizontal: false, vertical: true)
            }
            TextField(L("Number or SIP address"), text: $model.destination)
                .textFieldStyle(.roundedBorder)
                .focused($focused)
                .disableAutocorrection(true)
                .disabled(model.submitting)
                .onSubmit { submit() }
                .onChange(of: model.destination) { old, new in model.destinationChanged(old: old, new: new) }
                .accessibilityLabel(L("Transfer destination"))
            if let e = model.error {
                HStack(alignment: .top, spacing: DGSpace.s2) {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Color.dg.stateError)
                    Text(e.detail).dgText(.body).foregroundStyle(Color.dg.stateError)
                    Spacer(minLength: 0)
                }
                .accessibilityElement(children: .combine)
            }
            HStack {
                if let reason = model.disabledReason, !model.destination.isEmpty || model.submitting || model.selectedContact != nil {
                    Text(reason).dgText(.caption).foregroundStyle(Color.dg.textSecondary).lineLimit(2)
                }
                Spacer(minLength: DGSpace.s2)
                Button(L("Cancel"), action: close).buttonStyle(.dg(.secondary)).keyboardShortcut(.cancelAction).disabled(model.submitting)
                Button(model.submitting ? L("Transferring\u{2026}") : (model.mode == .supervised ? L("Call to consult") : L("Transfer"))) { submit() }
                    .buttonStyle(.dg(.primary)).keyboardShortcut(.defaultAction)
                    .disabled(model.disabledReason != nil)
            }
        }
        .padding(DGSpace.s4)
        .frame(minWidth: 280, idealWidth: 340, maxWidth: 420)
        .background(Color.dg.bg)
        .foregroundStyle(Color.dg.text)
        .onAppear { focused = true }
        .task { await model.loadContactsIfNeeded() }
        .interactiveDismissDisabled(model.submitting)
    }

    private func submit() {
        Task { if await model.submit() { close() } }
    }
}

struct SupervisedTransferPanel: View {
    let store: AppStore
    let session: SupervisedTransfer
    @State private var error: PresentableError?
    @State private var submitting = false

    var body: some View {
        VStack(alignment: .leading, spacing: DGSpace.s2) {
            Label(L("Supervised transfer"), systemImage: "person.2.fill").dgText(.label)
            Text(NotificationText.sanitize(session.destination)).dgText(.caption).foregroundStyle(Color.dg.textSecondary)
            Text(status).dgText(.body)
            if let error { Text(error.detail).dgText(.caption).foregroundStyle(Color.dg.stateError) }
            ViewThatFits(in: .horizontal) {
                HStack { complete; cancel }
                VStack(alignment: .leading) { complete; cancel }
            }
        }
        .padding(DGSpace.s3)
        .background(RoundedRectangle(cornerRadius: DGRadius.md).fill(Color.dg.accentSubtle))
    }

    private var status: String {
        switch session.phase {
        case .dialing: L("Calling your contact. Your caller is on hold.")
        case .ready: L("Speak privately, then complete the transfer.")
        case .transferring: L("Completing transfer\u{2026}")
        case .failed: L("Transfer could not be completed. Return to your caller.")
        }
    }
    private var complete: some View {
        Button(L("Complete transfer")) { perform { await store.completeSupervisedTransfer(session.sourceID) } }
            .buttonStyle(.dg(.primary)).disabled(session.phase != .ready || session.isBusy || submitting)
    }
    private var cancel: some View {
        Button(L("Return to caller")) { perform { await store.cancelSupervisedTransfer(session.sourceID) } }
            .buttonStyle(.dg(.secondary)).disabled(session.phase == .transferring || session.isBusy || submitting)
    }
    private func perform(_ action: @escaping @MainActor () async -> Result<Void, PresentableError>) {
        guard !submitting else { return }
        submitting = true; error = nil
        Task {
            if case .failure(let failure) = await action() { error = failure }
            submitting = false
        }
    }
}

/// One line under a call's header: transfer progress, or the dismissible "Transfer failed (...)" message.
struct TransferStatusLine: View {
    let transfer: TransferPresentation
    let dismiss: () -> Void

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: DGSpace.s2) {
            switch transfer.kind {
            case .inProgress: ProgressView().controlSize(.small).accessibilityHidden(true)
            case .succeeded: Image(systemName: "phone.arrow.right").foregroundStyle(Color.dg.stateOk).accessibilityHidden(true)
            case .failed: Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Color.dg.stateError).accessibilityHidden(true)
            case .outcomeUnknown: Image(systemName: "questionmark.circle").foregroundStyle(Color.dg.textSecondary).accessibilityHidden(true)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(transfer.text).dgText(.caption)
                    .foregroundStyle(transfer.kind == .failed ? Color.dg.stateError : Color.dg.textSecondary)
                    .lineLimit(2)
                if let d = transfer.detail {
                    Text(d).dgText(.caption).foregroundStyle(Color.dg.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
            }
            Spacer(minLength: 0)
            if transfer.isDismissible {
                Button(L("Dismiss"), action: dismiss).buttonStyle(.dg(.tertiary)).accessibilityLabel(L("Dismiss transfer message"))
            }
        }
        .accessibilityElement(children: .combine)
    }
}
