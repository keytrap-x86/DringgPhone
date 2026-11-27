import AppKit
import DringgAppCore
import DringgKit
import SwiftUI
import Testing
@testable import DringgPhoneUI

@MainActor
@Suite(.serialized)
struct CallWindowTests {
    private func state(_ calls: [(Int32, CallState, CallDirection)]) -> AppState {
        calls.reduce(AppState()) { state, call in
            reduce(state, .callState(callID: CallID(rawValue: call.0), accountID: AccountID(rawValue: 1),
                                    state: call.1, direction: call.2, remoteURI: "sip:fixture@example.invalid",
                                    sipStatus: 0, reason: ""), now: Date())
        }
    }

    @Test(arguments: [CallDirection.incoming, .outgoing])
    func newCallPopsOnceAndRoutineUpdatesPreserveFocus(_ direction: CallDirection) {
        let before = AppState()
        let phase: CallState = direction == .incoming ? .incoming : .dialing
        let started = state([(1, phase, direction)])
        #expect(CallWindowPolicy.shouldPresent(previous: before, current: started))
        #expect(!CallWindowPolicy.shouldPresent(previous: started, current: started))
        let answered = state([(1, .active, direction)])
        #expect(!CallWindowPolicy.shouldPresent(previous: started, current: answered))
        let second = state([(1, .active, direction), (2, .incoming, .incoming)])
        #expect(CallWindowPolicy.shouldPresent(previous: answered, current: second))
        let ended = state([(1, .ended, direction), (2, .ended, .incoming)])
        #expect(!CallWindowPolicy.shouldPresent(previous: second, current: ended))
    }

    @Test func callsNavigationReopensWindowWithoutChangingDialDraft() {
        let navigation = AppNavigation()
        navigation.tab = .contacts
        var opens = 0
        navigation.callsOpener = { opens += 1 }
        navigation.showCalls()
        navigation.showCalls()
        #expect(navigation.tab == .calls)
        #expect(opens == 2)
        #expect(navigation.dialFocusRequest == 0)
    }

    @Test func keyboardShortcutsCannotLeakTonesButShiftPermitsStarAndHash() {
        #expect(CallToneKeyInput.permitsTones([]))
        #expect(CallToneKeyInput.permitsTones(.shift))
        let shortcuts: [EventModifiers] = [.command, .control, .option, [.command, .shift], [.control, .shift], [.option, .shift]]
        for modifiers in shortcuts {
            #expect(!CallToneKeyInput.permitsTones(modifiers))
        }
    }

    @Test func realAppKitWindowIsSingletonAndClosingPreservesLiveCall() async throws {
        _ = NSApplication.shared
        let suite = "org.dringg.phone.tests.callwindow.\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let engine = ContactsTestEngine()
        let store = AppStore(factory: { engine }, hostedDefaults: defaults)
        await store.start()
        engine.send(.callState(callID: CallID(rawValue: 42), accountID: AccountID(rawValue: 1),
                               state: .incoming, direction: .incoming, remoteURI: "sip:fixture@example.invalid",
                               sipStatus: 0, reason: ""))
        let deadline = Date().addingTimeInterval(3)
        while store.state.liveCalls.isEmpty && Date() < deadline { try await Task.sleep(for: .milliseconds(10)) }
        #expect(store.state.liveCalls.count == 1)
        let audio = AudioDeviceModel(store: store, defaults: defaults, identity: AppIdentity(bundleIdentifier: suite),
                                     monitor: WindowTestAudioMonitor(), permission: NoMicrophonePrompt())
        let contacts = ContactsModel(repository: InMemoryContactsRepository())
        let windows = WindowPresenter()
        windows.configureCalls(store: store, audio: audio, contacts: contacts, navigation: AppNavigation())
        windows.showCallWindow()
        let window = try #require(windows.callWindow)
        #expect(window.identifier?.rawValue == "dringg-call-window")
        #expect(window.isVisible)
        #expect(window.minSize == NSSize(width: 320, height: 480))
        try await snapshot(window, name: "incoming")
        engine.send(.callState(callID: CallID(rawValue: 42), accountID: AccountID(rawValue: 1),
                               state: .active, direction: .incoming, remoteURI: "sip:fixture@example.invalid",
                               sipStatus: 200, reason: "OK"))
        engine.send(.callMedia(callID: CallID(rawValue: 42), state: .active, srtpActive: true, codec: "opus"))
        while store.dtmfTarget == nil && Date() < deadline { try await Task.sleep(for: .milliseconds(10)) }
        #expect(store.dtmfTarget == CallID(rawValue: 42))
        try await snapshot(window, name: "active")
        windows.showCallWindow()
        #expect(windows.callWindow === window)
        window.performClose(nil)
        #expect(!window.isVisible)
        #expect(store.state.liveCalls.count == 1)
        #expect(engine.calls.isEmpty)
        windows.showCallWindow()
        #expect(windows.callWindow === window)
        #expect(window.isVisible)
        windows.hideCallWindow()
        #expect(!window.isVisible)
        await store.shutdown()
    }

    private func snapshot(_ window: NSWindow, name: String) async throws {
        try await Task.sleep(for: .milliseconds(100))
        let view = try #require(window.contentView)
        view.layoutSubtreeIfNeeded()
        let bitmap = try #require(view.bitmapImageRepForCachingDisplay(in: view.bounds))
        view.cacheDisplay(in: view.bounds, to: bitmap)
        let png = try #require(bitmap.representation(using: .png, properties: [:]))
        let directory = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("build/macos-call-window-tests", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        try png.write(to: directory.appendingPathComponent("\(name).png"))
    }
}

private struct WindowTestAudioMonitor: AudioHardwareMonitor {
    func start(_ onChange: @escaping @Sendable () -> Void) {}
    func stop() {}
}
