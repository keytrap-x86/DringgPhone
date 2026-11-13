import Observation

/// Sections that exist today. Calls shows the call cards; Accounts is the spec's U-07 (a settings section
/// there, a tab here because no other settings screen exists yet).
public enum AppTab: String, CaseIterable, Sendable, Identifiable {
    case dial, calls, accounts
    public var id: String { rawValue }
    var title: String { switch self { case .dial: "Dial"; case .calls: "Calls"; case .accounts: "Accounts" } }
    var symbol: String { switch self { case .dial: "circle.grid.3x3.fill"; case .calls: "phone.fill"; case .accounts: "person.crop.circle" } }
}

@MainActor
@Observable
public final class AppNavigation {
    public var tab: AppTab = .dial
    /// Incremented to ask the dial field to take focus (Cmd+L).
    public var dialFocusRequest = 0
    public init() {}
    public func focusDialField() { tab = .dial; dialFocusRequest += 1 }
}
