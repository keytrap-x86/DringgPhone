import DringgKit
import Foundation
import Observation

/// State of the blind-transfer sheet. The destination follows the dial field's input rules (`DialInput`); the core
/// validates it and its error is shown inline in the sheet.
@MainActor
@Observable
public final class TransferSheetModel: Identifiable {
    public let callID: CallID
    public let remoteName: String
    public var destination = ""
    public private(set) var error: PresentableError?
    public private(set) var submitting = false

    @ObservationIgnored private let store: AppStore

    public init(store: AppStore, callID: CallID, remoteName: String) {
        self.store = store; self.callID = callID; self.remoteName = NotificationText.sanitize(remoteName)
    }

    /// Why Transfer is disabled, nil when it can be submitted.
    public var disabledReason: String? {
        guard let call = store.state.calls[callID], call.state == .active else { return L("The call is no longer active.") }
        if !TransferPresentation.canStart(call.transfer) { return L("A transfer of this call is already in progress.") }
        if DialInput.destination(from: destination).isEmpty { return L("Enter a number or address.") }
        if submitting { return L("Transferring\u{2026}") }
        return nil
    }

    public func destinationChanged(old: String, new: String) {
        let s = DialInput.sanitiseChange(old: old, new: new)
        if s != new { destination = s }
        error = nil
    }

    /// Asks the core to transfer. True when it accepted the request (the sheet closes; progress shows on the call).
    /// The core's error (bad destination, wrong state) stays in `error`.
    public func submit() async -> Bool {
        guard disabledReason == nil else { return false }
        submitting = true; error = nil
        defer { submitting = false }
        switch await store.transfer(callID, to: DialInput.destination(from: destination)) {
        case .success: return true
        case .failure(let e): error = e; return false
        }
    }
}
