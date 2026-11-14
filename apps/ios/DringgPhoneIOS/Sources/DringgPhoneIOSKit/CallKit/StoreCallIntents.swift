import DringgAppCore
import DringgKit
import Foundation

/// `CallIntentHandling` on the shared `AppStore`: every engine request of the CallKit coordinator goes through the store's
/// intents, so its state, its missed-call rules and its error banner stay the single truth.
///
/// The store's call intents report failures only through `lastError` (they return nothing). A request counts as failed when it
/// left a NEW `lastError` (each failure creates one with a fresh id). Interim: see README "Shared package changes needed".
@MainActor
public final class StoreCallIntents: CallIntentHandling {
    private let store: AppStore
    private let extras: EngineClientBox

    public init(store: AppStore, extras: EngineClientBox) { self.store = store; self.extras = extras }

    public var callState: AppState { store.state }

    public func placeCall(account: AccountID, to destination: String) async -> Result<CallID, PresentableError> {
        await store.placeCall(account: account, to: destination)
    }

    public func answer(_ id: CallID) async -> Bool {
        await store.answer(id)
        // The store marks the call handled only once the engine accepted the answer.
        return store.state.calls[id]?.userHandled == true
    }

    public func hangUp(_ id: CallID) async -> Bool { await succeeded { await store.hangUp(id) } }

    public func reject(_ id: CallID, sipStatus: Int32) async -> Bool {
        guard let client = extras.client else { return false }
        return await Task.detached { (try? client.reject(id, sipStatus: sipStatus)) != nil }.value
    }

    public func setHeld(_ id: CallID, _ onHold: Bool) async -> Bool {
        await succeeded { onHold ? await store.hold(id) : await store.switchTo(id) }
    }

    public func setMuted(_ id: CallID, _ muted: Bool) async -> Bool {
        guard let c = store.state.calls[id] else { return false }
        if c.muteRequested == muted { return true }
        return await succeeded { await store.toggleMute(id) }
    }

    public func sendDTMF(_ digits: String, to id: CallID) async -> Bool {
        await succeeded { await store.sendDTMF(digits, for: id) }
    }

    private func succeeded(_ work: () async -> Void) async -> Bool {
        let before = store.lastError?.id
        await work()
        guard let after = store.lastError else { return true }
        return after.id == before
    }
}
