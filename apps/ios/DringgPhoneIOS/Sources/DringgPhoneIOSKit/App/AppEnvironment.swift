import DringgAppCore
import DringgAppleServices
import DringgKit
import Foundation
import Observation
import os
import UIKit

/// Tabs of the main navigation (mobile: settings are a screen of the main navigation, spec amendment 2026-11-14).
public enum AppTab: Int, CaseIterable, Sendable { case keypad, recents, contacts, settings }

/// Cross-screen navigation requests. Screens observe it; nothing here decides behaviour.
@MainActor
@Observable
public final class AppNavigation {
    public var tab: AppTab = .keypad
    /// The in-call screen was put away with "Add call" (or swiped down): the return bar shows instead.
    public var callScreenMinimized = false
    /// Open Settings > account editor for this saved account (from a registration notice's Edit).
    public var accountToEdit: UUID?
    /// Open the empty account form (the Keypad's "Add account").
    public var addAccountRequested = false
    public init() {}
}

/// Microphone permission as last read (re-read when the app becomes active and after the prompt).
@MainActor
@Observable
public final class MicrophoneStatus {
    public private(set) var access: MicrophoneAccess
    @ObservationIgnored private let permission: any MicrophonePermissionChecking
    public init(permission: any MicrophonePermissionChecking) { self.permission = permission; access = permission.current() }
    public func refresh() { access = permission.current() }
    /// The shared headline, and the iOS place to change it.
    public var notice: (text: String, detail: String)? {
        guard access.isBlocked else { return nil }
        let detail = access == .restricted ? L("Access is restricted on this iPhone (for example by Screen Time or a profile).")
                                           : L("Allow microphone access for Dringg Phone in Settings.")
        return (access.headline, detail)
    }
}

/// The composition root: creates the engine, the shared store and models, CallKit and the audio session, and wires the store's
/// state changes to them. One instance per process (`AppEnvironment.shared`), created by the app delegate.
@MainActor
public final class AppEnvironment {
    public private(set) static var shared: AppEnvironment?
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "app")

    public let config: LaunchConfiguration
    public let store: AppStore
    public let engineBox = EngineClientBox()
    public let callKit: CallKitCoordinator
    public let audio: AudioSessionCoordinator
    public let history: HistoryModel
    public let contacts: ContactsModel
    public let contactPresence: ContactPresenceModel
    public let dial: DialPadModel
    public let preferences: AppPreferences
    public let navigation = AppNavigation()
    public let microphone: MicrophoneStatus
    public let network: NetworkMonitor
    /// The last ~1000 engine log lines (Settings > Diagnostics); memory only.
    public let engineLog = LogRingBuffer(capacity: 1000)
    /// The engine log level of this launch.
    public let launchLogLevel: DiagnosticsLogLevel
    /// PUSH-002: Background calls through the push gateway (settings, PushKit token, push parameters).
    public let backgroundCalls: BackgroundCallsController
    private let pushSource = VoIPPushSource()
    private let systemAudio: SystemAudioSession?
    private let provider: SystemCallProvider?
    private var started = false
    private var inBackground = false
    /// Held while a "Move to device" source handoff is live (the call is parked at the provider, nothing else keeps the
    /// app running): the fallback retrieve must still happen if the user leaves the app.
    private var handoffBackgroundTask: UIBackgroundTaskIdentifier = .invalid
    /// Extra listeners of store state changes (the autopilot).
    public var stateListeners: [@MainActor (AppState, AppState) -> Void] = []

    public static func makeShared(config: LaunchConfiguration = .current) -> AppEnvironment {
        if let shared { return shared }
        let env = AppEnvironment(config: config)
        shared = env
        return env
    }

    init(config: LaunchConfiguration, engineFactory: EngineFactory? = nil, secrets: (any SecretStore)? = nil,
         audioSession: (any AudioSessionControlling)? = nil) {
        self.config = config
        let permission: any MicrophonePermissionChecking = config.nullAudio ? NoMicrophonePrompt() : AudioApplicationMicrophonePermission()
        microphone = MicrophoneStatus(permission: permission)
        let dbPath = IOSEngineSetup.prepareDatabaseDirectory()
        contacts = ContactsModel(repository: FileContactsRepository(url: URL(fileURLWithPath: dbPath).deletingLastPathComponent().appendingPathComponent("contacts.csv")))
        let level = DiagnosticsLogLevel.levelForLaunch(.standard)   // a Trace choice is consumed here (one launch only)
        launchLogLevel = level
        // TLS verifies against the iOS system trust store (DG_TLS_TRUST_SYSTEM); if the push gateway's CA certificate is
        // installed, it is passed as an additional trust anchor when the engine is created.
        let caFile = GatewayCAFile.standard()
        let caActive = caFile.exists
        let engineConfig = IOSEngineSetup.configuration(nullAudio: config.nullAudio, databasePath: dbPath, logLevel: level.engineLevel,
                                                        trustFile: caActive ? caFile.path : nil)
        let secretStore: any SecretStore = secrets ?? KeychainSecretStore()
        let factory = engineFactory ?? IOSEngineSetup.factory(engineConfig, box: engineBox, logBuffer: engineLog)
        store = AppStore(factory: factory,
                         secrets: secretStore, legacy: nil, microphone: permission,
                         hostedCryptography: HostedInstallationCrypto(), hostedDeviceName: UIDevice.current.name)
        backgroundCalls = BackgroundCallsController(store: store, settingsStore: UserDefaultsGatewaySettingsStore(), secrets: secretStore,
                                                    caFile: caFile, caActiveThisLaunch: caActive,
                                                    teamID: BackgroundCallsController.teamIDFromBundle(),
                                                    bundleID: Bundle.main.bundleIdentifier)
        preferences = AppPreferences()
        history = HistoryModel(store: store)
        dial = DialPadModel(store: store)
        contactPresence = ContactPresenceModel(client: store)
        dial.padMode = .dial   // the Keypad tab always dials; tones go through the call screen's keypad (CallKit DTMF)
        network = NetworkMonitor(store: store, paths: SystemPathSource(), wake: ForegroundWakeSource())

        let store = self.store
        systemAudio = (audioSession == nil && !config.nullAudio) ? SystemAudioSession() : nil
        audio = AudioSessionCoordinator(session: audioSession ?? systemAudio, engine: EngineAudioSessionSwitch(box: engineBox),
                                        hasLiveCalls: { !store.state.liveCalls.isEmpty })
        let intents = StoreCallIntents(store: store, extras: engineBox)
        #if targetEnvironment(simulator)
        if config.loopbackCallKit {
            let loop = LoopbackCallKit()
            provider = nil
            callKit = CallKitCoordinator(provider: loop, controller: loop, intents: intents, audio: audio)
            loop.coordinator = callKit
            systemAudio?.observe(audio)
            connectPush()
            return
        }
        #endif
        let system = SystemCallProvider()
        provider = system
        callKit = CallKitCoordinator(provider: system, controller: SystemCallController(), intents: intents, audio: audio)
        system.connect(callKit)
        systemAudio?.observe(audio)
        connectPush()
    }

    /// The state as every screen shows it: retrieve, takeover and pickup calls with their real party (never the dialled
    /// park slot or pickup code), the call being parked without its transfer progress. Engine and CallKit decisions keep
    /// reading `store.state`.
    public var displayState: AppState { store.handoff.display(store.state) }

    private func connectPush() {
        connectHandoff()
        backgroundCalls.connect(callKit)
        callKit.onPushNeedsEngine = { [weak bc = backgroundCalls] in bc?.wakeForPush() }
        pushSource.handler = backgroundCalls
    }

    /// Starts the engine and the platform sources. Idempotent.
    public func start() {
        guard !started else { return }
        started = true
        Self.log.info("starting (nullAudio=\(self.config.nullAudio, privacy: .public))")
        store.onStateChange = { [weak self] old, new in self?.stateDidChange(old, new) }
        store.onMicrophonePrompted = { [weak self] in self?.microphone.refresh() }
        store.onEngineStarted = { [weak self] in self?.audio.resyncEngine() }
        store.onPresence = { [weak self] update in self?.contactPresence.receive(update) }
        store.onWillShutdown = { [weak self] in self?.contactPresence.setSuspended(true) }
        // PushKit: at every launch, before didFinishLaunching returns (a push that launched the app is delivered then).
        pushSource.start()
        Task { await backgroundCalls.applyPushParameters() }   // before the saved accounts are handed to the engine
        network.start()
        Task { await store.start() }
        let nc = NotificationCenter.default
        nc.addObserver(forName: UIApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.inBackground = false
                self?.microphone.refresh()
                self?.contactPresence.setSuspended(false)
                self?.store.hostedGateway.setSuspended(false)
            }
        }
        nc.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.didEnterBackground() }
        }
    }

    private func stateDidChange(_ old: AppState, _ new: AppState) {
        contactPresence.updateContext(new, selectedProfile: dial.selectedProfile)
        callKit.stateDidChange(new)
        history.stateDidChange(old: old, new: new)
        for l in stateListeners { l(old, new) }
    }

    /// Without push (ADR 0007) nothing keeps the app running in the background unless a call is active (CallKit + the `audio`
    /// background mode). The registration is left as it is: when iOS suspends the app it simply lapses at the server; calls
    /// arriving meanwhile are not received. Returning to the foreground re-registers (`ForegroundWakeSource`). With Background
    /// calls (PUSH-002) the gateway keeps the device token and wakes the app with a VoIP push for each call.
    private func didEnterBackground() {
        inBackground = true
        handoffKeeper?.appDidEnterBackground()
        contactPresence.setSuspended(true)
        // A live "Move to device" handoff keeps the realtime sync (its listings decide whether to retrieve) until it ends.
        if store.handoff.liveSourceProfile == nil { store.hostedGateway.setSuspended(true) }
        let live = store.state.liveCalls.count
        Self.log.info("entered background with \(live, privacy: .public) live call(s); registration lapses once iOS suspends the app")
    }

    // MARK: "Move to device" and the call pickup

    /// Retrieve, takeover and pickup calls go through CallKit like every other call (the system call UI, the audio session
    /// CallKit activates, the system Recents), shown as their real party.
    private func connectHandoff() {
        let handoff = store.handoff
        handoff.placeCall = { [weak self] account, dial, party in
            guard let self else { return .failure(PresentableError(title: L("Place call failed"), detail: L("The account is not known to the phone engine."))) }
            let r = await self.callKit.startCall(account: account, to: dial, party: party)
            if case .success = r { self.navigation.callScreenMinimized = false }
            return r
        }
        handoff.hangUpCall = { [weak self] id in _ = await self?.callKit.end(id) }
        callKit.partyOverride = { [weak handoff] id in handoff?.partyOf(id) }
        handoff.onSourceLiveChanged = { [weak self] live in self?.handoffSourceLiveChanged(live) }
    }

    /// iOS keeps running an app with a call (CallKit + the `audio` mode). Once the call is parked there is none, so the
    /// source holds a background task assertion for the life of the live handoff (about 25 s until the fallback retrieve,
    /// whose own CallKit call then keeps the app running). iOS decides how long the assertion lasts: the shared keeper
    /// withdraws the offer when the remaining time drops to a few seconds, ends the assertion once the cancel is answered
    /// (bounded), and the expiration handler is only a last resort. The outcome then says the app was stopped.
    private func handoffSourceLiveChanged(_ live: Bool) {
        if handoffKeeper == nil { handoffKeeper = makeHandoffKeeper() }
        handoffKeeper?.sourceLiveChanged(live)
        if !live, inBackground { store.hostedGateway.setSuspended(true) }
    }

    private var handoffKeeper: HandoffBackgroundKeeper?

    private func makeHandoffKeeper() -> HandoffBackgroundKeeper {
        let handoff = store.handoff
        let keeper = HandoffBackgroundKeeper(platform: .init(
            begin: { [weak self] expired in
                guard let self else { return false }
                self.handoffBackgroundTask = UIApplication.shared.beginBackgroundTask(withName: "Move to device") {
                    MainActor.assumeIsolated { expired() }
                }
                return self.handoffBackgroundTask != .invalid
            },
            end: { [weak self] in
                guard let self, self.handoffBackgroundTask != .invalid else { return }
                UIApplication.shared.endBackgroundTask(self.handoffBackgroundTask)
                self.handoffBackgroundTask = .invalid
            },
            remaining: { UIApplication.shared.backgroundTimeRemaining },
            schedule: { delay, work in
                let t = Task { @MainActor in
                    try? await Task.sleep(for: .seconds(delay))
                    if !Task.isCancelled { work() }
                }
                return { t.cancel() }
            }),
            withdraw: { [weak handoff] in await handoff?.withdrawForBackground() })
        keeper.onLog = { Self.log.info("\($0, privacy: .public)") }
        return keeper
    }

    /// Ends the engine within the time iOS gives a terminating app (calls are hung up by the core).
    public func shutdownForTermination() {
        let store = self.store
        var done = false
        Task { await store.shutdown(); done = true }
        let deadline = Date().addingTimeInterval(2.5)
        while !done && Date() < deadline { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
    }

    // MARK: intents shared by several screens

    /// Pre-fills the keypad (links, system Recents) and shows it. Never dials.
    public func prefill(_ destination: String) {
        dial.text = destination
        navigation.tab = .keypad
        navigation.callScreenMinimized = !store.state.calls.isEmpty
    }

    /// Calls a saved contact using the keypad's selected registered account, without changing the keypad text.
    func callContact(_ contact: Contact) async -> PresentableError? {
        await ContactsCallIntent.call(contact, state: store.state, profile: dial.effectiveProfile) { profile, destination in
            await self.placeCall(profile: profile, to: destination)
        }
    }

    /// Places a call from a screen (keypad, recents, contacts) through CallKit.
    public func placeCall(profile: AccountProfile, to destination: String) async -> PresentableError? {
        guard let account = profile.engineID else {
            return PresentableError(title: L("Place call failed"), detail: L("The account is not known to the phone engine."))
        }
        switch await callKit.startCall(account: account, to: destination) {
        case .success:
            navigation.callScreenMinimized = false
            return nil
        case .failure(let e):
            return e
        }
    }
}
