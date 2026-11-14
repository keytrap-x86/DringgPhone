import AppKit
import DringgAppCore
import os

/// Terminates only after the engine has stopped, without blocking the main thread:
/// `engine.shutdown()` takes about a second, so termination is deferred (`.terminateLater`).
@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    static var store: AppStore?
    static var services: AppServices?
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "app")

    func applicationDidFinishLaunching(_ notification: Notification) {
        Self.log.info("started (bundled: \(AppIdentity.isRunningAsBundledApp, privacy: .public))")
        Self.services?.start()
    }

    /// Closing the window keeps the app running (menu bar item, calls, registrations) unless the user turned that off.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        !(Self.services?.preferences.keepRunningInMenuBar ?? false)
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        if let services = Self.services, !services.confirmQuit() { return .terminateCancel }
        guard let store = Self.store else { return .terminateNow }
        Task { @MainActor in
            await store.shutdown()
            Self.log.info("engine stopped, terminating")
            NSApp.reply(toApplicationShouldTerminate: true)
        }
        return .terminateLater
    }
}
