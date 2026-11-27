import AppKit
import DringgAppCore
import DringgKit
import SwiftUI
import Testing
@testable import DringgPhoneUI

@Suite @MainActor
struct MasterDeviceNoticeTests {
    private var directory: URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("build/master-device-notice-tests", isDirectory: true)
    }
    private func write(_ image: NSImage, name: String) throws {
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let tiff = try #require(image.tiffRepresentation)
        let bitmap = try #require(NSBitmapImageRep(data: tiff))
        let png = try #require(bitmap.representation(using: .png, properties: [:]))
        try png.write(to: directory.appendingPathComponent(name + ".png"))
    }

    @Test func narrowFrenchNoticeRendersCurrentRemoteAndUnknownDestinations() throws {
        _ = NSApplication.shared
        try AppLanguage.with("fr") {
            let notices: [(String, HostedMasterNotice)] = [
                ("other", HostedMasterNotice(destination: .otherDevice("PC du bureau", .desktop), pending: false,
                                             canReceiveHere: true, canUseAutomatic: true)),
                ("long", HostedMasterNotice(destination: .otherDevice("Ordinateur du bureau – poste principal au nom extrêmement long", .desktop), pending: false,
                                            canReceiveHere: true, canUseAutomatic: true)),
                ("here", HostedMasterNotice(destination: .thisDevice("Mac de test"), pending: false,
                                            canReceiveHere: true, canUseAutomatic: true)),
                ("unknown", HostedMasterNotice(destination: .unknown, pending: false, canReceiveHere: false, canUseAutomatic: false,
                                               unavailableReason: "Reconnectez-vous pour choisir un appareil maître.")),
            ]
            for (theme, scheme) in [("light", ColorScheme.light), ("dark", .dark)] {
                for (name, notice) in notices {
                    let view = MasterDeviceNoticeView(accountTitle: nil, notice: notice, receiveHere: {}, useAutomatic: {})
                        .padding(.horizontal, DGSpace.s4).frame(width: 344)
                        .background(Color.dg.surface).environment(\.colorScheme, scheme)
                    let host = NSHostingView(rootView: view)
                    let height = host.fittingSize.height
                    #expect(height >= (name == "unknown" ? 36 : 44))
                    #expect(height <= (name == "unknown" ? 48 : 64), "device names must truncate without growing the header")
                    let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 344, height: height), styleMask: [.titled], backing: .buffered, defer: false)
                    window.isReleasedWhenClosed = false; window.contentView = host
                    window.appearance = NSAppearance(named: scheme == .dark ? .darkAqua : .aqua)
                    window.orderFront(nil); host.layoutSubtreeIfNeeded()
                    RunLoop.main.run(until: Date().addingTimeInterval(0.08))
                    let bitmap = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                    host.cacheDisplay(in: host.bounds, to: bitmap)
                    let png = try #require(bitmap.representation(using: .png, properties: [:]))
                    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
                    try png.write(to: directory.appendingPathComponent("macos-master-compact-\(theme)-\(name).png"))
                    window.orderOut(nil); window.close()
                }
            }
        }
    }

    @Test func compactHeaderLeavesTheRealContactsViewVisible() async throws {
        _ = NSApplication.shared
        let engine = ContactsTestEngine(), store = AppStore(factory: { engine })
        await store.start()
        let account = StoredAccount(username: "1003", domain: "pbx.example")
        #expect(await store.saveAccount(account, password: nil) == nil)
        engine.send(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        for _ in 0..<100 where store.state.dialableProfiles.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        let contacts = ContactsModel(repository: InMemoryContactsRepository(contacts: [Contact(name: "Alice Martin", address: "600"), Contact(name: "Bureau", address: "601")]))
        try await contacts.load()
        let navigation = AppNavigation(), dial = DialPadModel(store: store), presence = ContactPresenceModel(client: store)
        navigation.tab = .contacts
        let defaults = try #require(UserDefaults(suiteName: "CompactHeaderTests.\(UUID())"))
        let audio = AudioDeviceModel(store: store, defaults: defaults, monitor: HeaderTestAudioMonitor(), permission: NoMicrophonePrompt())
        let history = HistoryModel(store: store)
        try AppLanguage.with("fr") {
            for (theme, scheme) in [("light", ColorScheme.light), ("dark", .dark)] {
                let header = VStack(spacing: 0) {
                    AccountStatusArea(store: store, navigation: navigation)
                    MasterDeviceNoticeView(accountTitle: nil, notice: HostedMasterNotice(destination: .unknown, pending: false,
                                           canReceiveHere: false, canUseAutomatic: false), receiveHere: {}, useAutomatic: {})
                        .padding(.horizontal, DGSpace.s4)
                }.frame(width: 344).background(Color.dg.surface).environment(\.colorScheme, scheme)
                let headerImage = try #require(ImageRenderer(content: header).nsImage)
                #expect(headerImage.size.height <= 88, "account and receiving status must leave the main content visible")
                let content = RootView(store: store, navigation: navigation, audio: audio, history: history, dial: dial,
                                       contacts: contacts, contactPresence: presence, contactsURL: directory.appendingPathComponent("unused-contacts.json"), windows: nil)
                    .frame(width: 344, height: 560).environment(\.colorScheme, scheme)
                let host = NSHostingView(rootView: content)
                let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 344, height: 560), styleMask: [.titled], backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false; window.contentView = host
                window.appearance = NSAppearance(named: scheme == .dark ? .darkAqua : .aqua)
                window.orderFront(nil); host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.15))
                let bitmap = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                host.cacheDisplay(in: host.bounds, to: bitmap)
                let png = try #require(bitmap.representation(using: .png, properties: [:]))
                try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
                try png.write(to: directory.appendingPathComponent("macos-contacts-compact-\(theme).png"))
                window.orderOut(nil); window.close()
            }
        }
        await store.shutdown()
    }
}

private struct HeaderTestAudioMonitor: AudioHardwareMonitor {
    func start(_ onChange: @escaping @Sendable () -> Void) {}
    func stop() {}
}
