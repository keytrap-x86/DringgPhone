import AppKit
import DringgAppCore

extension SettingsModel {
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
