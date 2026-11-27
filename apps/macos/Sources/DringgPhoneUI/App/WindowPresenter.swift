import AppKit
import DringgAppCore
import SwiftUI

/// Brings the main window forward, reopening it if it was closed.
@MainActor
public final class WindowPresenter: NSObject, NSWindowDelegate {
    public static let mainWindowTitle = "Dringg Phone"
    /// Set by the root view from SwiftUI's `openWindow`; used only when the window no longer exists.
    var openMainWindow: (@MainActor () -> Void)?
    private(set) var callWindow: NSWindow?
    private var callContent: (() -> AnyView)?

    public override init() { super.init() }

    func configureCalls(store: AppStore, audio: AudioDeviceModel, contacts: ContactsModel, navigation: AppNavigation) {
        callContent = { [weak self] in
            AnyView(CallWindowContent(store: store, audio: audio, contacts: contacts,
                                     newCall: { [weak self] in
                                         navigation.focusDialField()
                                         self?.showMainWindow()
                                     }, hideWhenEmpty: { [weak self] in self?.hideCallWindow() }))
        }
    }

    public func showCallWindow() {
        guard let callContent else { return }
        if callWindow == nil {
            let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 380, height: 660),
                                  styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
            window.title = L("Calls")
            window.identifier = NSUserInterfaceItemIdentifier("dringg-call-window")
            window.minSize = NSSize(width: 320, height: 480)
            window.isReleasedWhenClosed = false
            window.delegate = self
            window.contentView = NSHostingView(rootView: callContent())
            window.center()
            callWindow = window
        }
        NSApp.activate(ignoringOtherApps: true)
        callWindow?.deminiaturize(nil)
        callWindow?.makeKeyAndOrderFront(nil)
    }

    func hideCallWindow() { callWindow?.orderOut(nil) }

    public func windowShouldClose(_ sender: NSWindow) -> Bool {
        guard sender === callWindow else { return true }
        sender.orderOut(nil)
        return false
    }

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

enum CallWindowPolicy {
    static func shouldPresent(previous: AppState, current: AppState) -> Bool {
        current.liveCalls.contains { call in previous.calls[call.id].map(\.isEnded) ?? true }
    }
}
