import AppKit
import os

/// Terminates only after the engine has stopped, without blocking the main thread:
/// `engine.shutdown()` takes about a second, so termination is deferred (`.terminateLater`).
@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    static var store: AppStore?
    private static let log = Logger(subsystem: "org.dringg.phone", category: "app")

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        guard let store = Self.store else { return .terminateNow }
        Task { @MainActor in
            await store.shutdown()
            Self.log.info("engine stopped, terminating")
            NSApp.reply(toApplicationShouldTerminate: true)
        }
        return .terminateLater
    }
}
