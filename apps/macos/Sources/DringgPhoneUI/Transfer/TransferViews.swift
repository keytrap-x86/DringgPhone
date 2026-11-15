import DringgAppCore
import DringgKit
import SwiftUI

/// Compact blind-transfer sheet (spec: transfer sheet, blind mode only): destination field, Transfer, Cancel.
/// The core validates the destination; its error is shown inline.
struct TransferSheet: View {
    @Bindable var model: TransferSheetModel
    let close: () -> Void
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: DGSpace.s3) {
            Text(L("Transfer call")).dgText(.heading)
            Text(L("Transfer \(model.remoteName) to another number or SIP address. You are disconnected once it goes through."))
                .dgText(.body).foregroundStyle(Color.dg.textSecondary)
            TextField(L("Number or SIP address"), text: $model.destination)
                .textFieldStyle(.roundedBorder)
                .focused($focused)
                .disableAutocorrection(true)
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
                if let reason = model.disabledReason, !model.destination.isEmpty || model.submitting {
                    Text(reason).dgText(.caption).foregroundStyle(Color.dg.textSecondary).lineLimit(2)
                }
                Spacer(minLength: DGSpace.s2)
                Button(L("Cancel"), action: close).buttonStyle(.dg(.secondary)).keyboardShortcut(.cancelAction)
                Button(model.submitting ? L("Transferring\u{2026}") : L("Transfer")) { submit() }
                    .buttonStyle(.dg(.primary)).keyboardShortcut(.defaultAction)
                    .disabled(model.disabledReason != nil)
            }
        }
        .padding(DGSpace.s4)
        .frame(width: 360)
        .background(Color.dg.bg)
        .foregroundStyle(Color.dg.text)
        .onAppear { focused = true }
    }

    private func submit() {
        Task { if await model.submit() { close() } }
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
