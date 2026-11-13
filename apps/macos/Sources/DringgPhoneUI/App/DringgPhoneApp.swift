import AppKit
import SwiftUI

public struct DringgPhoneApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var store: AppStore

    public init() {
        let store = AppStore(factory: EngineSetup.factory(EngineSetup.configuration()))
        _store = State(initialValue: store)
        AppDelegate.store = store
    }

    public var body: some Scene {
        Window("Dringg Phone", id: "main") {
            RootView(store: store)
                .frame(minWidth: DGSize.minWindow.width, minHeight: DGSize.minWindow.height)
        }
        .defaultSize(DGSize.defaultWindow)
        .windowResizability(.contentMinSize)
        #if DEBUG
        .commands { DebugCommands() }
        #endif
        #if DEBUG
        Window("Design Gallery", id: "gallery") { DesignGallery() }
        #endif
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
