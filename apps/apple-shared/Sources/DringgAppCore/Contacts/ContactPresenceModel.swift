import DringgKit
import Foundation
import Observation

/// AppStore runs each blocking native call away from the main actor. A failed subscription leaves Unknown.
@MainActor
public protocol ContactPresenceClient: AnyObject {
    func subscribePresence(account: AccountID, to destination: String) async -> PresenceID?
    func unsubscribePresence(_ id: PresenceID) async
}

/// Ephemeral remote availability for the first 64 filtered contacts while their screen is visible.
/// Registration selects an authenticated subscription account; it never supplies a contact's status.
@MainActor
@Observable
public final class ContactPresenceModel {
    public static let limit = Engine.maxPresenceSubscriptions
    public private(set) var states: [UUID: PresenceState] = [:]
    public private(set) var limitReached = false
    @ObservationIgnored private let client: any ContactPresenceClient
    @ObservationIgnored private var visibleContacts: [Contact] = []
    @ObservationIgnored private var context = AppState()
    @ObservationIgnored private var selectedProfile: UUID?
    @ObservationIgnored private var suspended = false
    @ObservationIgnored private var desired: [Target] = []
    @ObservationIgnored private var active: [Target: PresenceID] = [:]
    @ObservationIgnored private var activeByContact: [UUID: AccountID] = [:]
    @ObservationIgnored private var attempted: Set<Target> = []
    @ObservationIgnored private var removing: [PresenceID] = []
    @ObservationIgnored private var generation: UInt64 = 0
    @ObservationIgnored private var worker: Task<Void, Never>?
    @ObservationIgnored private var subscribingAccount: AccountID?
    @ObservationIgnored private var earlyUpdates: [PresenceID: PresenceUpdate] = [:]

    private struct Target: Hashable {
        let contact: UUID
        let account: AccountID
        let destination: String
    }

    public init(client: any ContactPresenceClient) { self.client = client }

    public func state(for contact: UUID) -> PresenceState { states[contact] ?? .unknown }

    /// The engine account whose presence subscription reports `contact` (the directed pickup leaves from it); nil when the
    /// contact is not subscribed.
    public func subscriptionAccount(for contact: UUID) -> AccountID? {
        _ = states[contact]   // observed with the state it belongs to
        return activeByContact[contact]
    }

    /// Empty when the contact screen is hidden. Keep its filtered order so subscriptions are deterministic.
    public func show(_ contacts: [Contact]) {
        visibleContacts = contacts
        reconcile()
    }

    public func updateContext(_ state: AppState, selectedProfile: UUID?) {
        context = state
        self.selectedProfile = selectedProfile
        reconcile()
    }

    /// Backgrounding or shutdown invalidates displayed status immediately, before unsubscribe can complete.
    public func setSuspended(_ suspended: Bool) {
        self.suspended = suspended
        reconcile()
    }

    public func receive(_ update: PresenceUpdate) {
        if let target = active.first(where: { $0.value == update.id })?.key,
           target.account == update.accountID, desired.contains(target) {
            states[target.contact] = normalized(update.state)
        } else if subscribingAccount == update.accountID, earlyUpdates.count < Self.limit {
            // Native callbacks can precede subscribe returning its ID. Buffer only during that one operation;
            // accept an update only if its exact ID is subsequently returned, never by URI guessing.
            earlyUpdates[update.id] = update
        }
    }

    private func normalized(_ state: PresenceState) -> PresenceState {
        if case .unrecognized = state { return .unknown }
        return state
    }

    private func reconcile() {
        let profiles = context.dialableProfiles
        let account = (profiles.first { $0.id == selectedProfile } ?? profiles.first)?.engineID
        let enabled = !suspended && context.engine == .running && context.network != .offline
        let next: [Target]
        if enabled, let account {
            next = visibleContacts.prefix(Self.limit).map { Target(contact: $0.id, account: account, destination: $0.address) }
        } else { next = [] }
        let capped = enabled && account != nil && visibleContacts.count > Self.limit
        if limitReached != capped { limitReached = capped }
        guard next != desired else { return }
        desired = next
        generation &+= 1
        let wanted = Set(next)
        attempted.formIntersection(wanted)
        // Detach obsolete IDs synchronously so a queued old NOTIFY cannot resurrect stale availability.
        for (target, id) in Array(active) where !wanted.contains(target) {
            active[target] = nil
            activeByContact[target.contact] = nil
            states[target.contact] = nil
            removing.append(id)
        }
        let retained = Set(active.keys.map(\.contact))
        states = states.filter { retained.contains($0.key) }
        if worker == nil { worker = Task { await drain() } }
    }

    private func drain() async {
        while true {
            if !removing.isEmpty {
                let id = removing.removeFirst()
                await client.unsubscribePresence(id)
                continue
            }
            guard let target = desired.first(where: { active[$0] == nil && !attempted.contains($0) }) else {
                worker = nil
                return
            }
            attempted.insert(target)
            let requestedGeneration = generation
            subscribingAccount = target.account
            earlyUpdates.removeAll()
            let id = await client.subscribePresence(account: target.account, to: target.destination)
            subscribingAccount = nil
            let early = id.flatMap { earlyUpdates[$0] }
            earlyUpdates.removeAll()
            guard requestedGeneration == generation, desired.contains(target) else {
                if let id { await client.unsubscribePresence(id) }
                // A newer request still wants this target: it needs a fresh subscription after invalidation.
                attempted.remove(target)
                continue
            }
            if let id {
                active[target] = id
                activeByContact[target.contact] = target.account
                states[target.contact] = early.map { normalized($0.state) } ?? .unknown
            }
            // Failure stays attempted until target/account/visibility changes; unrelated events never retry it.
        }
    }
}

public enum ContactPresencePresentation {
    public static func make(_ state: PresenceState) -> StatePresentation {
        switch state {
        case .available: .init(color: DGColor.stateOk, icon: .symbol("circle.fill"), text: L("Available"), detail: nil)
        case .busy: .init(color: DGColor.stateError, icon: .symbol("minus.circle.fill"), text: L("Busy"), detail: nil)
        case .ringing: .init(color: DGColor.stateError, icon: .symbol("bell.fill"), text: L("Ringing"), detail: nil)
        case .inCall: .init(color: DGColor.stateError, icon: .symbol("phone.fill"), text: L("On a call"), detail: nil)
        case .away: .init(color: DGColor.stateWarn, icon: .symbol("clock.fill"), text: L("Away"), detail: nil)
        case .offline: .init(color: DGColor.stateEnded, icon: .symbol("circle"), text: L("Offline"), detail: nil)
        case .unknown, .unrecognized: .init(color: DGColor.textSecondary, icon: .symbol("questionmark.circle"), text: L("Unknown"), detail: nil)
        }
    }
}
