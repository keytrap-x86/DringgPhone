import AppKit
import SwiftUI

public struct DringgPhoneApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var store: AppStore
    @State private var navigation: AppNavigation
    @State private var preferences: AppPreferences
    @State private var audio: AudioDeviceModel
    @State private var settings: SettingsModel

    public init() {
        let configuration = EngineSetup.configuration()
        let store = AppStore(factory: EngineSetup.factory(configuration),
                             secrets: KeychainSecretStore(),
                             repository: AccountRepository(directory: AccountRepository.defaultDirectory))
        let navigation = AppNavigation()
        let settings = SettingsModel()
        let preferences = AppPreferences()
        let audio = AudioDeviceModel(store: store)
        _store = State(initialValue: store)
        _navigation = State(initialValue: navigation)
        _preferences = State(initialValue: preferences)
        _audio = State(initialValue: audio)
        AppDelegate.store = store
        let services = AppServices(store: store, navigation: navigation, preferences: preferences, audio: audio, settings: settings)
        AppDelegate.services = services
        services.applyAppearance()
        _settings = State(initialValue: settings)
    }

    public var body: some Scene {
        Window(WindowPresenter.mainWindowTitle, id: "main") {
            RootView(store: store, navigation: navigation, audio: audio, windows: AppDelegate.services?.windows)
                .frame(minWidth: DGSize.minWindow.width, minHeight: DGSize.minWindow.height)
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

/// Menu items carry the spec's keyboard shortcuts (section 11); macOS lists shortcuts in menus.
struct PhoneCommands: Commands {
    let store: AppStore
    let navigation: AppNavigation

    var body: some Commands {
        let call = store.focusedCall
        let actions = call.map { CallCardPresentation.make($0, accountTitle: nil).actions } ?? []
        CommandMenu("Call") {
            Button("Focus Dial Field") { navigation.focusDialField() }.keyboardShortcut("l", modifiers: .command)
            Divider()
            Button("Answer") { if let c = call { Task { await store.answer(c.id) } } }
                .keyboardShortcut("a", modifiers: [.command, .shift]).disabled(!actions.contains(.answer))
            Button("Hang Up / Decline") { if let c = call { Task { await store.hangUp(c.id) } } }
                .keyboardShortcut("h", modifiers: [.command, .shift])
                .disabled(!actions.contains(.hangUp) && !actions.contains(.decline))
            Button("Mute / Unmute") { if let c = call { Task { await store.toggleMute(c.id) } } }
                .keyboardShortcut("m", modifiers: [.command, .shift]).disabled(!actions.contains(.mute))
            Button("Hold / Resume") { if let c = call { Task { await store.toggleHold(c.id) } } }
                .keyboardShortcut("p", modifiers: [.command, .shift]).disabled(!actions.contains(.hold))
            Button("Copy Remote URI") {
                if let c = call, !c.remoteURI.isEmpty {
                    NSPasteboard.general.clearContents(); NSPasteboard.general.setString(c.remoteURI, forType: .string)
                }
            }
            .keyboardShortcut("c", modifiers: [.command, .shift]).disabled((call?.remoteURI ?? "").isEmpty)
        }
        CommandMenu("Go") {
            Button("Dial") { navigation.tab = .dial }.keyboardShortcut("1", modifiers: .command)
            Button("Calls") { navigation.tab = .calls }.keyboardShortcut("2", modifiers: .command)
        }
        // "Settings…" (Cmd+,) is supplied by the Settings scene; this adds the direct route to the Accounts pane.
        CommandGroup(after: .appSettings) {
            Button("Accounts\u{2026}") { navigation.showSettings(.accounts) }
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
