import AppKit
import DringgKit
import os
import UserNotifications

/// Wires the store to the notification, menu-bar and dock behaviour. One instance per process, created by the app.
@MainActor
public final class AppServices {
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "app")
    let store: AppStore
    let navigation: AppNavigation
    let preferences: AppPreferences
    let audio: AudioDeviceModel
    let windows = WindowPresenter()
    let notifier: CallNotifier
    private(set) var menuBar: MenuBarController?
    private var notificationDelegate: NotificationDelegate?
    private var started = false

    init(store: AppStore, navigation: AppNavigation, preferences: AppPreferences, audio: AudioDeviceModel,
         center: any NotificationCenterProtocol = makeDefaultNotificationCenter()) {
        self.store = store; self.navigation = navigation; self.preferences = preferences; self.audio = audio
        var route: (@MainActor (NotificationAction) -> Void)?
        notifier = CallNotifier(center: center) { route?($0) }
        route = { [unowned self] in self.route($0) }
    }

    private func route(_ action: NotificationAction) {
        switch action {
        case .answer(let id): Task { await store.answer(id) }
        case .decline(let id): Task { await store.hangUp(id) }
        case .open:
            navigation.tab = .calls
            store.clearMissedCalls()
            windows.showMainWindow()
        }
    }

    /// Called once from `applicationDidFinishLaunching`.
    func start() {
        guard !started else { return }
        started = true
        if AppIdentity.isRunningAsBundledApp {
            let d = NotificationDelegate { [weak self] in self?.notifier }
            notificationDelegate = d
            UNUserNotificationCenter.current().delegate = d
        }
        let menuBar = MenuBarController(preferences: preferences, stateProvider: { [store] in store.state },
                                        hangUp: { [store] id in Task { await store.hangUp(id) } },
                                        showWindow: { [windows] in windows.showMainWindow() },
                                        quit: { NSApp.terminate(nil) })
        self.menuBar = menuBar
        menuBar.start()
        store.onStateChange = { [weak self] old, new in self?.stateDidChange(old, new) }
        store.onEngineStarted = { [audio] in audio.engineStarted() }
        store.onWillShutdown = { [audio] in audio.willShutdown() }
        if store.state.engine == .running { audio.engineStarted() }   // the engine won the race with this setup
        notifier.refreshAuthorization()
        applyDockBadge(store.state)
        NotificationCenter.default.addObserver(forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
            Task { @MainActor in self?.notifier.refreshAuthorization() }
        }
        Self.log.info("app services started")
    }

    private func stateDidChange(_ old: AppState, _ new: AppState) {
        notifier.stateDidChange(from: old, to: new) { [store] in store.accountTitle(for: $0) }
        menuBar?.update(for: new)
        audio.stateDidChange(old: old, new: new)
        if old.missedCalls.count != new.missedCalls.count { applyDockBadge(new) }
    }

    private func applyDockBadge(_ state: AppState) {
        NSApp.dockTile.badgeLabel = DockBadge.label(missedCount: state.missedCalls.count)
    }

    /// Asks before quitting while calls are live. Returns true to go ahead.
    func confirmQuit() -> Bool {
        let n = QuitPolicy.liveCallCount(store.state)
        guard n > 0 else { return true }
        let alert = NSAlert()
        alert.alertStyle = .warning
        alert.messageText = "Quit Dringg Phone?"
        alert.informativeText = n == 1 ? "A call is in progress. Quitting will end it." : "\(n) calls are in progress. Quitting will end them."
        alert.addButton(withTitle: "Quit and End Calls")
        alert.addButton(withTitle: "Cancel")
        return alert.runModal() == .alertFirstButtonReturn
    }
}
