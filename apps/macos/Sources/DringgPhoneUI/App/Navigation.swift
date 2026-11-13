import Observation

/// Sections of the main window. Accounts, audio and app preferences live in the Settings window.
public enum AppTab: String, CaseIterable, Sendable, Identifiable {
    case dial, calls
    public var id: String { rawValue }
    var title: String { switch self { case .dial: "Dial"; case .calls: "Calls" } }
    var symbol: String { switch self { case .dial: "circle.grid.3x3.fill"; case .calls: "phone.fill" } }
}

@MainActor
@Observable
public final class AppNavigation {
    public var tab: AppTab = .dial
    /// Incremented to ask the dial field to take focus (Cmd+L).
    public var dialFocusRequest = 0
    /// Opens the Settings window (on the given pane, or the last one). Wired by `AppServices`; injectable in tests.
    @ObservationIgnored public var settingsOpener: @MainActor (SettingsPane?) -> Void

    public init(settingsOpener: @escaping @MainActor (SettingsPane?) -> Void = { _ in }) { self.settingsOpener = settingsOpener }
    public func focusDialField() { tab = .dial; dialFocusRequest += 1 }
    public func showSettings(_ pane: SettingsPane? = nil) { settingsOpener(pane) }
    /// The "Add account…" intent: Settings on the Accounts pane.
    public func requestAddAccount() { settingsOpener(.accounts) }
}
