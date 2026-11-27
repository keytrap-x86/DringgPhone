import DringgAppCore
import Foundation
import Observation

/// Sections of the main window. Accounts, audio and app preferences live in the Settings window.
public enum AppTab: String, CaseIterable, Sendable, Identifiable {
    case dial, calls, history, contacts
    public var id: String { rawValue }
    var title: String { switch self { case .dial: L("Dial"); case .calls: L("Calls"); case .history: L("History"); case .contacts: L("Contacts") } }
    /// The Go-menu shortcut: Cmd+1 Dial, Cmd+2 Calls, Cmd+3 History, Cmd+4 Contacts.
    var shortcut: Character { switch self { case .dial: "1"; case .calls: "2"; case .history: "3"; case .contacts: "4" } }
    var symbol: String {
        switch self { case .dial: "circle.grid.3x3.fill"; case .calls: "phone.fill"; case .history: "clock.arrow.circlepath"; case .contacts: "person.crop.circle.fill" }
    }
}

@MainActor
@Observable
public final class AppNavigation {
    public var tab: AppTab = .dial
    /// Incremented to ask the dial field to take focus (Cmd+L).
    public var dialFocusRequest = 0
    /// Opens the Settings window (on the given pane, or the last one). Wired by `AppServices`; injectable in tests.
    @ObservationIgnored public var settingsOpener: @MainActor (SettingsPane?) -> Void

    /// Opens Settings > Accounts with the editor for this saved account (profile id) showing. Wired by `AppServices`.
    @ObservationIgnored public var accountEditor: @MainActor (UUID) -> Void = { _ in }
    @ObservationIgnored public var callsOpener: @MainActor () -> Void = {}

    public init(settingsOpener: @escaping @MainActor (SettingsPane?) -> Void = { _ in }) { self.settingsOpener = settingsOpener }
    public func focusDialField() { tab = .dial; dialFocusRequest += 1 }
    public func showSettings(_ pane: SettingsPane? = nil) { settingsOpener(pane) }
    /// The "Add account…" intent: Settings on the Accounts pane.
    public func editAccount(_ profileID: UUID) { accountEditor(profileID) }
    public func requestAddAccount() { settingsOpener(.accounts) }
    public func showCalls() { tab = .calls; callsOpener() }
}
