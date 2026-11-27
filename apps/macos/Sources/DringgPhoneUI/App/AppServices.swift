import AppKit
import DringgAppCore
import DringgAppleServices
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
    let history: HistoryModel
    let dial: DialPadModel
    let contacts: ContactsModel
    let contactPresence: ContactPresenceModel
    let contactsURL: URL
    let settings: SettingsModel
    let windows = WindowPresenter()
    private(set) var appearance: AppearanceApplier?
    let notifier: CallNotifier
    private(set) var menuBar: MenuBarController?
    private var notificationDelegate: NotificationDelegate?
    private var started = false
    private let ringtone = RingtoneController()
    private(set) var networkMonitor: NetworkMonitor?

    init(store: AppStore, navigation: AppNavigation, preferences: AppPreferences, audio: AudioDeviceModel,
         history: HistoryModel? = nil, settings: SettingsModel = SettingsModel(opener: SettingsModel.openSystemWindow),
         center: any NotificationCenterProtocol = makeDefaultNotificationCenter()) {
        self.store = store; self.navigation = navigation; self.preferences = preferences; self.audio = audio; self.settings = settings
        self.history = history ?? HistoryModel(store: store)
        dial = DialPadModel(store: store)
        let contactsURL = AppIdentity.current.applicationSupportDirectory().appendingPathComponent("contacts.csv")
        self.contactsURL = contactsURL
        contacts = ContactsModel(repository: FileContactsRepository(url: contactsURL))
        contactPresence = ContactPresenceModel(client: store)
        navigation.settingsOpener = { [settings] in settings.show($0) }
        navigation.accountEditor = { [settings] in settings.show(editing: $0) }
        var route: (@MainActor (NotificationAction) -> Void)?
        notifier = CallNotifier(center: center, incomingSound: false) { route?($0) }
        route = { [unowned self] in self.route($0) }
        windows.configureCalls(store: store, audio: audio, contacts: contacts, navigation: navigation)
        navigation.callsOpener = { [windows] in windows.showCallWindow() }
    }

    private func route(_ action: NotificationAction) {
        switch action {
        case .answer(let id):
            windows.showCallWindow()
            Task { await store.answer(id) }
        case .decline(let id): Task { await store.hangUp(id) }
        case .open:
            windows.showCallWindow()
        }
    }

    /// Applies the stored theme to the whole app and keeps following the preference. Called from the app's `init`,
    /// before any window exists, so the first window is drawn in the right theme.
    func applyAppearance(to target: any AppearanceTarget = NSApplication.shared) {
        guard appearance == nil else { return }
        let applier = AppearanceApplier(target: target, preferences: preferences)
        appearance = applier
        applier.start()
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
                                        showSettings: { [settings] in settings.show() },
                                        quit: { NSApp.terminate(nil) })
        self.menuBar = menuBar
        menuBar.start()
        store.onStateChange = { [weak self] old, new in self?.stateDidChange(old, new) }
        store.onPresence = { [contactPresence] in contactPresence.receive($0) }
        store.onEngineStarted = { [audio] in audio.engineStarted() }
        store.onWillShutdown = { [audio, ringtone, contactPresence] in
            contactPresence.setSuspended(true)
            ringtone.shutdown()
            audio.willShutdown()
        }
        store.onMicrophonePrompted = { [audio] in audio.refreshMicrophone() }
        if store.state.engine == .running { audio.engineStarted() }   // the engine won the race with this setup
        ringtone.update(store.state)
        if !store.state.liveCalls.isEmpty { windows.showCallWindow() }
        contactPresence.updateContext(store.state, selectedProfile: dial.selectedProfile)
        notifier.refreshAuthorization()
        applyDockBadge(store.state)
        NotificationCenter.default.addObserver(forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
            Task { @MainActor in self?.notifier.refreshAuthorization() }
        }
        let monitor = NetworkMonitor(store: store, paths: SystemPathSource(), wake: SystemWakeSource())
        networkMonitor = monitor
        monitor.start()
        Self.log.info("app services started")
    }

    private func stateDidChange(_ old: AppState, _ new: AppState) {
        if CallWindowPolicy.shouldPresent(previous: old, current: new) { windows.showCallWindow() }
        if new.calls.isEmpty { windows.hideCallWindow() }
        // Observe every event, including registration loss followed immediately by recovery.
        contactPresence.updateContext(new, selectedProfile: dial.selectedProfile)
        ringtone.update(new)
        notifier.stateDidChange(from: old, to: new) { [store] in store.accountTitle(for: $0) }
        menuBar?.update(for: new)
        audio.stateDidChange(old: old, new: new)
        history.stateDidChange(old: old, new: new)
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
        alert.messageText = L("Quit Dringg Phone?")
        alert.informativeText = L("\(n) calls are in progress. Quitting will end them.")
        alert.addButton(withTitle: L("Quit and End Calls"))
        alert.addButton(withTitle: L("Cancel"))
        return alert.runModal() == .alertFirstButtonReturn
    }
}
