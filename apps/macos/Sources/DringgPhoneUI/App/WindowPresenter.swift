import AppKit

/// Brings the main window forward, reopening it if it was closed.
@MainActor
public final class WindowPresenter {
    public static let mainWindowTitle = "Dringg Phone"
    /// Set by the root view from SwiftUI's `openWindow`; used only when the window no longer exists.
    var openMainWindow: (@MainActor () -> Void)?

    public init() {}

    var mainWindow: NSWindow? { NSApp.windows.first { $0.title == Self.mainWindowTitle } }

    public func showMainWindow() {
        NSApp.activate(ignoringOtherApps: true)
        if let w = mainWindow {
            if w.isMiniaturized { w.deminiaturize(nil) }
            w.makeKeyAndOrderFront(nil)
        } else {
            openMainWindow?()
        }
    }
}
