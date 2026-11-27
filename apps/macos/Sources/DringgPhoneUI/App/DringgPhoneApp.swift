import AppKit
import DringgAppCore
import DringgAppleServices
import SwiftUI

public struct DringgPhoneApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var store: AppStore
    @State private var navigation: AppNavigation
    @State private var preferences: AppPreferences
    @State private var audio: AudioDeviceModel
    @State private var settings: SettingsModel
    @State private var history: HistoryModel
    @State private var dial: DialPadModel
    @State private var contacts: ContactsModel
    @State private var contactPresence: ContactPresenceModel
    private let contactsURL: URL

    public init() {
        // Saved accounts and call history live in the core database next to the bundle-derived data folder
        // (ADR 0004); the old accounts.json is migrated once (see AccountStorageLoader).
        let identity = AppIdentity.current
        let configuration = EngineSetup.configuration(databasePath: EngineSetup.databasePath(identity: identity))
        let legacy = LegacyMigration(file: LegacyAccountsFile(directory: identity.applicationSupportDirectory()), identity: identity)
        let store = AppStore(factory: EngineSetup.factory(configuration),
                             secrets: KeychainSecretStore(),
                             legacy: legacy,
                             microphone: SystemMicrophonePermission(),
                             hostedCryptography: HostedInstallationCrypto(), hostedDeviceName: ProcessInfo.processInfo.hostName)
        let navigation = AppNavigation()
        let settings = SettingsModel(opener: SettingsModel.openSystemWindow)
        let preferences = AppPreferences()
        let audio = AudioDeviceModel(store: store, monitor: CoreAudioHardwareMonitor(), permission: SystemMicrophonePermission())
        let history = HistoryModel(store: store)
        _history = State(initialValue: history)
        _store = State(initialValue: store)
        _navigation = State(initialValue: navigation)
        _preferences = State(initialValue: preferences)
        _audio = State(initialValue: audio)
        AppDelegate.store = store
        let services = AppServices(store: store, navigation: navigation, preferences: preferences, audio: audio, history: history,
                                   settings: settings)
        AppDelegate.services = services
        _dial = State(initialValue: services.dial)
        _contacts = State(initialValue: services.contacts)
        _contactPresence = State(initialValue: services.contactPresence)
        contactsURL = services.contactsURL
        services.applyAppearance()
        _settings = State(initialValue: settings)
    }

    public var body: some Scene {
        Window(WindowPresenter.mainWindowTitle, id: "main") {
            MainWindowContent(store: store, navigation: navigation, audio: audio, history: history,
                              dial: dial, contacts: contacts, contactPresence: contactPresence, contactsURL: contactsURL,
                              windows: AppDelegate.services?.windows)
        }
        .defaultSize(DGSize.defaultWindow)
        .windowResizability(.contentMinSize)
        .commands { PhoneCommands(store: store, navigation: navigation) }
        #if DEBUG
        .commands { DebugCommands() }
        #endif
        Settings {
            SettingsView(model: settings, store: store, preferences: preferences, audio: audio,
                         notifier: AppDelegate.services?.notifier)
        }
        #if DEBUG
        Window("Design Gallery", id: "gallery") { DesignGallery() }
        #endif
    }
}

/// Main window content. Extracted and `@_optimize(none)` on `content()` only to work around a SILCombine/CSE crash
/// (Operand.swift:83) in Swift 6.4.2 on `.frame(minWidth:...minHeight:)`; remove once the toolchain is fixed.
struct MainWindowContent: View {
    let store: AppStore
    let navigation: AppNavigation
    let audio: AudioDeviceModel
    let history: HistoryModel
    let dial: DialPadModel
    let contacts: ContactsModel
    let contactPresence: ContactPresenceModel
    let contactsURL: URL
    let windows: WindowPresenter?

    var body: some View { content() }

    @_optimize(none)
    private func content() -> some View {
        RootView(store: store, navigation: navigation, audio: audio, history: history, dial: dial,
                 contacts: contacts, contactPresence: contactPresence, contactsURL: contactsURL, windows: windows)
            .frame(minWidth: DGSize.minWindow.width, minHeight: DGSize.minWindow.height)
    }
}

/// Menu items carry the spec's keyboard shortcuts (section 11); macOS lists shortcuts in menus.
struct PhoneCommands: Commands {
    let store: AppStore
    let navigation: AppNavigation

    var body: some Commands {
        let call = store.focusedCall
        let actions = call.map { CallCardPresentation.make($0, accountTitle: nil).actions } ?? []
        CommandMenu(L("Call")) {
            Button(L("Focus Dial Field")) { navigation.focusDialField() }.keyboardShortcut("l", modifiers: .command)
            Divider()
            Button(L("Answer")) { if let c = call { Task { await store.answer(c.id) } } }
                .keyboardShortcut("a", modifiers: [.command, .shift]).disabled(!actions.contains(.answer))
            Button(L("Hang Up / Decline")) { if let c = call { Task { await store.hangUp(c.id) } } }
                .keyboardShortcut("h", modifiers: [.command, .shift])
                .disabled(!actions.contains(.hangUp) && !actions.contains(.decline))
            Button(L("Mute / Unmute")) { if let c = call { Task { await store.toggleMute(c.id) } } }
                .keyboardShortcut("m", modifiers: [.command, .shift]).disabled(!actions.contains(.mute))
            Button(L("Hold / Resume")) { if let c = call { Task { await store.toggleHold(c.id) } } }
                .keyboardShortcut("p", modifiers: [.command, .shift]).disabled(!actions.contains(.hold))
            Button(L("Copy Remote URI")) {
                if let c = call, !c.remoteURI.isEmpty {
                    NSPasteboard.general.clearContents(); NSPasteboard.general.setString(c.remoteURI, forType: .string)
                }
            }
            .keyboardShortcut("c", modifiers: [.command, .shift]).disabled((call?.remoteURI ?? "").isEmpty)
        }
        CommandMenu(L("Go")) {
            ForEach(AppTab.allCases) { tab in
                Button(tab.title) { if tab == .calls { navigation.showCalls() } else { navigation.tab = tab } }
                    .keyboardShortcut(KeyEquivalent(tab.shortcut), modifiers: .command)
            }
        }
        // "Settings…" (Cmd+,) is supplied by the Settings scene; this adds the direct route to the Accounts pane.
        CommandGroup(after: .appSettings) {
            Button(L("Accounts\u{2026}")) { navigation.showSettings(.accounts) }
        }
    }
}

#if DEBUG
private struct DebugCommands: Commands {
    @Environment(\.openWindow) private var openWindow
    var body: some Commands {
        CommandMenu("Debug") {
            Button("Design Gallery") { openWindow(id: "gallery") }
        }
    }
}
#endif
