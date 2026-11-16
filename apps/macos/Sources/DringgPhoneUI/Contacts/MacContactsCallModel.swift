import DringgAppCore
import Observation

/// Calls a saved contact through the selected account without changing the dial-pad draft or mode.
@MainActor
@Observable
final class MacContactsCallModel {
    private(set) var calling = false
    private(set) var error: PresentableError?

    init() {}

    func dismissError() { error = nil }

    func call(contact: Contact, store: AppStore, dial: DialPadModel, navigation: AppNavigation) async {
        guard !calling else { return }
        let account = dial.effectiveProfile?.engineID
        if let reason = DialInput.callDisabledReason(engine: store.engineStatus,
                                                    hasAccounts: !store.state.profiles.isEmpty,
                                                    hasRegistered: account != nil, text: contact.address,
                                                    placing: dial.placing, liveCalls: store.state.liveCalls.count) {
            error = PresentableError(title: L("Place call failed"), detail: reason)
            return
        }
        guard let account else { return }
        calling = true
        error = nil
        defer { calling = false }
        // Remote availability is advisory; even Offline or Unknown contacts can be called.
        switch await store.placeCall(account: account, to: DialInput.destination(from: contact.address)) {
        case .success: navigation.tab = .calls
        case .failure(let error): self.error = error
        }
    }
}
