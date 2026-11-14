import AppKit
import Foundation
import Observation

/// The panes of the Settings window, in toolbar order. Adding a pane = one case here + one folder under Settings/.
public enum SettingsPane: String, CaseIterable, Sendable, Identifiable {
    case general, accounts, audio
    public var id: String { rawValue }
    var title: String { switch self { case .general: "General"; case .accounts: "Accounts"; case .audio: "Audio" } }
    var symbol: String { switch self { case .general: "gearshape"; case .accounts: "person.crop.circle"; case .audio: "speaker.wave.2" } }

    /// An unknown or missing stored value opens General.
    public init(stored: String?) { self = stored.flatMap(SettingsPane.init(rawValue:)) ?? .general }
}

/// Which pane is selected (persisted, so the window reopens where it was) and how the window is opened.
@MainActor
@Observable
public final class SettingsModel {
    static let paneKey = "settingsPane"

    public var selected: SettingsPane { didSet { defaults.set(selected.rawValue, forKey: identity.defaultsKey(Self.paneKey)) } }
    /// Set by `show(_:editing:)`; the Accounts pane opens the editor for this account and clears it.
    public var accountToEdit: UUID?
    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let identity: AppIdentity
    @ObservationIgnored private let opener: @MainActor () -> Void

    public init(defaults: UserDefaults = .standard, identity: AppIdentity = .current,
                opener: @escaping @MainActor () -> Void = SettingsModel.openSystemWindow) {
        self.defaults = defaults; self.identity = identity; self.opener = opener
        selected = SettingsPane(stored: defaults.string(forKey: identity.defaultsKey(Self.paneKey)))
    }

    /// Opens the Settings window, on `pane` when given, otherwise on the last selected pane.
    public func show(_ pane: SettingsPane? = nil) {
        if let pane { selected = pane }
        opener()
    }

    /// Opens Settings > Accounts with the editor of the saved account `profileID`.
    public func show(editing profileID: UUID) {
        selected = .accounts
        accountToEdit = profileID
        opener()
    }

    /// Opens the SwiftUI `Settings` scene's window from anywhere (menus, status item, notifications).
    public static let openSystemWindow: @MainActor () -> Void = {
        NSApp.activate(ignoringOtherApps: true)
        if let open = registeredOpenAction {
            open()   // the supported route: SwiftUI's `openSettings` action, captured by the main window
        } else {
            // Fallback before any SwiftUI view has registered the action. This selector is private
            // AppKit API and is not guaranteed to work on current macOS versions.
            NSApp.sendAction(Selector(("showSettingsWindow:")), to: nil, from: nil)
        }
    }

    /// SwiftUI's `openSettings` environment action, registered by the first view that appears.
    /// Needed because menus, the status item and notifications open Settings from outside any view.
    @MainActor public static var registeredOpenAction: (@MainActor () -> Void)?
}
