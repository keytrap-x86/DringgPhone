import DringgKit
import Foundation
import Observation

/// State and actions of the Dial screen. All rules are in `DialInput`; this wires them to the store.
@MainActor
@Observable
public final class DialPadModel {
    public var text = ""
    /// Chosen account (profile id); falls back to the first registered one.
    public var selectedProfile: UUID?
    public private(set) var error: PresentableError?
    public private(set) var placing = false
    /// DTMF digits sent during the current call (display only).
    public private(set) var sentTones = ""
    @ObservationIgnored private var suppressNextZero = false
    @ObservationIgnored public var onCallPlaced: (@MainActor () -> Void)?

    private let store: AppStore
    public init(store: AppStore) { self.store = store }

    public var dialable: [AccountProfile] { store.state.dialableProfiles }
    /// The account a call would use now.
    public var effectiveProfile: AccountProfile? {
        dialable.first { $0.id == selectedProfile } ?? dialable.first
    }
    public var showsAccountSelector: Bool { dialable.count > 1 }
    /// What the pad keys do while a call is on the speaker: send tones to it, or build the number of a second call.
    public enum PadMode: Sendable, Hashable { case tones, dial }
    public var padMode: PadMode = .tones
    /// The call the pad would send tones to (the audio-focus call only).
    public var dtmfTarget: CallID? { store.dtmfTarget }
    /// Pad keys send tones now (a call is on the speaker and the user did not choose to dial a new number).
    public var padSendsTones: Bool { dtmfTarget != nil && padMode == .tones }
    public var disabledReason: String? {
        DialInput.callDisabledReason(engine: store.engineStatus, hasAccounts: !store.state.profiles.isEmpty,
                                     hasRegistered: !dialable.isEmpty, text: text, placing: placing,
                                     liveCalls: store.state.liveCalls.count)
    }

    public func textChanged(old: String, new: String) {
        let s = DialInput.sanitiseChange(old: old, new: new)
        if s != new { text = s }
        error = nil
    }

    /// A pad key press: DTMF to the focused call while one is connected, otherwise appended to the field.
    public func press(_ key: Character) async {
        if key == "0", suppressNextZero { suppressNextZero = false; return }
        if padSendsTones, let call = dtmfTarget {
            guard DialInput.dtmfCharacters.contains(key) else { return }
            sentTones.append(key)
            await store.sendDTMF(String(key), for: call)
            return
        }
        sentTones = ""
        text.append(key)
        error = nil
    }

    /// Long-press on 0 yields "+" (field only; not a DTMF character).
    public func longPressZero() {
        suppressNextZero = true
        Task { try? await Task.sleep(for: .seconds(1)); suppressNextZero = false }   // the release did not arrive
        guard !padSendsTones else { return }
        text.append("+")
    }

    public func backspace() { if !text.isEmpty { text.removeLast() } }
    public func clear() { text = ""; error = nil }

    /// Places the call. The core validates the destination; its error is shown inline.
    public func call() async {
        guard disabledReason == nil, let account = effectiveProfile?.engineID else { return }
        let dest = DialInput.destination(from: text)
        placing = true; error = nil
        defer { placing = false }
        switch await store.placeCall(account: account, to: dest) {
        case .success:
            text = ""; sentTones = ""
            onCallPlaced?()
        case .failure(let e):
            error = e
        }
    }
}
