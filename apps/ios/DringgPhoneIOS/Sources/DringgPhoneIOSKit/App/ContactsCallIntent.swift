import DringgAppCore

/// Reuses the keypad's eligibility rules and effective account, then enters the platform call path directly.
/// The callback is AppEnvironment.placeCall (CallKit -> store -> microphone permission), never a keypad prefill.
@MainActor
enum ContactsCallIntent {
    static func call(
        _ contact: Contact,
        state: AppState,
        profile: AccountProfile?,
        place: @MainActor (AccountProfile, String) async -> PresentableError?
    ) async -> PresentableError? {
        let available = profile.map { selected in state.dialableProfiles.contains { $0.id == selected.id } } ?? false
        if let reason = DialInput.callDisabledReason(engine: state.engine, hasAccounts: !state.profiles.isEmpty,
                                                     hasRegistered: available, text: contact.address, placing: false,
                                                     liveCalls: state.liveCalls.count) {
            return PresentableError(title: L("Place call failed"), detail: reason)
        }
        guard let profile else {
            return PresentableError(title: L("Place call failed"), detail: L("The account is not known to the phone engine."))
        }
        return await place(profile, DialInput.destination(from: contact.address))
    }
}
