import Foundation
import Observation

/// The two window/menu-bar preferences, stored in UserDefaults under bundle-derived keys.
@MainActor
@Observable
public final class AppPreferences {
    public enum Key: String, CaseIterable {
        case showMenuBarItem, keepRunningInMenuBar
    }

    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let identity: AppIdentity

    /// Show the menu-bar item. Default on.
    public var showMenuBarItem: Bool { didSet { defaults.set(showMenuBarItem, forKey: identity.defaultsKey(Key.showMenuBarItem.rawValue)) } }
    /// Closing the window keeps the app (and its calls and registrations) running. Default on; Quit still quits.
    public var keepRunningInMenuBar: Bool { didSet { defaults.set(keepRunningInMenuBar, forKey: identity.defaultsKey(Key.keepRunningInMenuBar.rawValue)) } }

    public init(defaults: UserDefaults = .standard, identity: AppIdentity = .current) {
        self.defaults = defaults
        self.identity = identity
        func read(_ k: Key) -> Bool {
            let key = identity.defaultsKey(k.rawValue)
            return defaults.object(forKey: key) == nil ? true : defaults.bool(forKey: key)
        }
        showMenuBarItem = read(.showMenuBarItem)
        keepRunningInMenuBar = read(.keepRunningInMenuBar)
    }
}
