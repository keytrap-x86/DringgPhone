import DringgKit
import Foundation

/// Aggregate state shown by the menu-bar icon. Priority, highest first: incoming, in call, some failed,
/// no accounts, connecting, all registered.
public enum MenuBarState: Sendable, Equatable, CaseIterable {
    case noAccounts, allRegistered, connecting, someFailed, inCall, incoming

    /// Health of one account as far as the menu bar cares.
    public enum AccountHealth: Sendable, Equatable { case registered, pending, failed }

    public static func compute(accounts: [AccountHealth], hasIncomingCall: Bool, hasLiveCall: Bool) -> MenuBarState {
        if hasIncomingCall { return .incoming }
        if hasLiveCall { return .inCall }
        if accounts.isEmpty { return .noAccounts }
        if accounts.contains(.failed) { return .someFailed }
        if accounts.contains(.pending) { return .connecting }
        return .allRegistered
    }

    /// From the app state. Disabled accounts are ignored (not registering is what the user asked for); an account
    /// that is saved but not known to the engine (password required, engine error) counts as failed.
    public static func compute(_ state: AppState) -> MenuBarState {
        var healths: [AccountHealth] = []
        if state.profiles.isEmpty {
            healths = state.accountList.map { health(of: $0.registration) }
        } else {
            for p in state.profiles where p.settings.enabled {
                if p.passwordRequired || p.engineError != nil { healths.append(.failed); continue }
                guard let id = p.engineID, let a = state.accounts[id] else { healths.append(.pending); continue }
                healths.append(Self.health(of: a.registration))
            }
        }
        let live = state.calls.values.filter { !$0.isEnded }
        return compute(accounts: healths, hasIncomingCall: live.contains { $0.state == .incoming }, hasLiveCall: !live.isEmpty)
    }

    private static func health(of r: RegistrationState) -> AccountHealth {
        switch r { case .registered: .registered; case .failed: .failed; default: .pending }
    }

    public var symbolName: String {
        switch self {
        case .noAccounts: "phone"
        case .allRegistered: "phone.fill"
        case .connecting: "phone.badge.waveform"
        case .someFailed: "exclamationmark.triangle.fill"
        case .inCall: "phone.connection.fill"
        case .incoming: "phone.arrow.down.left.fill"
        }
    }

    /// VoiceOver / tooltip text (the icon is never the only carrier of the state).
    public var accessibilityDescription: String {
        switch self {
        case .noAccounts: L("Dringg Phone: no accounts")
        case .allRegistered: L("Dringg Phone: registered")
        case .connecting: L("Dringg Phone: registering")
        case .someFailed: L("Dringg Phone: an account is not registered")
        case .inCall: L("Dringg Phone: in a call")
        case .incoming: L("Dringg Phone: incoming call")
        }
    }
}

/// Quit asks for confirmation while a call is live.
public enum QuitPolicy {
    public static func liveCallCount(_ state: AppState) -> Int { state.calls.values.filter { !$0.isEnded }.count }
    public static func needsConfirmation(_ state: AppState) -> Bool { liveCallCount(state) > 0 }
}
