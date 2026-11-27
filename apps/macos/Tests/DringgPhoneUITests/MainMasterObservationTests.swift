import AppKit
import CryptoKit
import DringgAppCore
import DringgKit
import SwiftUI
import Testing
import Vision
@testable import DringgPhoneUI

/// A mounted native RootView must react to authority itself, without navigation or another SIP event.
@Suite(.serialized) @MainActor
struct MainMasterObservationTests {
    private func wait(_ condition: @MainActor () async -> Bool) async throws {
        for _ in 0..<300 {
            if await condition() { return }
            try await Task.sleep(for: .milliseconds(10))
        }
        Issue.record("Main-window authority fixture did not reach the expected state")
    }

    private func capture<V: View>(_ host: NSHostingView<V>, name: String) throws -> String {
        let bitmap = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        let png = try #require(bitmap.representation(using: .png, properties: [:]))
        let directory = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("build/master-observation-tests", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        try png.write(to: directory.appendingPathComponent(name + ".png"))
        let request = VNRecognizeTextRequest()
        request.recognitionLevel = .accurate
        request.recognitionLanguages = ["en-US", "fr-FR"]
        try VNImageRequestHandler(cgImage: #require(bitmap.cgImage)).perform([request])
        return (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: " ")
            .folding(options: [.caseInsensitive, .diacriticInsensitive], locale: Locale(identifier: "en_US_POSIX"))
    }

    @Test func mountedMainViewUpdatesWithoutSettingsOrAnotherNativeEventAndExpiresHonestly() async throws {
        _ = NSApplication.shared
        let engine = ContactsTestEngine(), api = MainAuthorityTransport(), secrets = InMemorySecretStore()
        let defaults = try #require(UserDefaults(suiteName: "MainAuthorityTests.\(UUID())"))
        let store = AppStore(factory: { engine }, secrets: secrets, hostedTransport: api,
            hostedDefaults: defaults, hostedCryptography: MainAuthorityCrypto(), hostedDeviceName: "Fixture Mac")
        await store.start()
        let account = StoredAccount(username: "fixture-observer", domain: "pbx.example", hasPassword: true)
        #expect(await store.saveAccount(account, password: "fixture-provider-secret") == nil)
        try await wait { await api.claimIsHeld() }
        engine.send(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait { store.state.dialableProfiles.count == 1 }
        let contacts = ContactsModel(repository: InMemoryContactsRepository())
        try await contacts.load()
        let navigation = AppNavigation(), dial = DialPadModel(store: store), presence = ContactPresenceModel(client: store)
        navigation.tab = .contacts
        let audio = AudioDeviceModel(store: store, defaults: defaults, monitor: MainAuthorityAudioMonitor(), permission: NoMicrophonePrompt())
        let content = RootView(store: store, navigation: navigation, audio: audio, history: HistoryModel(store: store), dial: dial,
            contacts: contacts, contactPresence: presence, contactsURL: URL(fileURLWithPath: "/unused-fixture-contacts.json"), windows: nil)
            .frame(width: 344, height: 560)
        let host = NSHostingView(rootView: content)
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 344, height: 560), styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.contentView = host
        window.orderFront(nil); host.layoutSubtreeIfNeeded()
        defer { window.orderOut(nil); window.close() }
        try await Task.sleep(for: .milliseconds(150))
        let before = try capture(host, name: "main-before-authority")
        #expect(before.contains("reconnect") || before.contains("reconnexion"))

        // The final SIP/native event has already happened. Only gateway responses change from here onward.
        await api.releaseClaim()
        try await wait { store.hostedGateway.masterNotice(for: account.id).isThisDevice }
        try await Task.sleep(for: .milliseconds(150))
        let here = try capture(host, name: "main-after-authority")
        #expect(here.contains("calls on this mac") || here.contains("appels sur ce mac"), "the same mounted RootView must render the first accepted master without visiting Settings")

        await api.chooseRemote()
        try await wait {
            if case .otherDevice = store.hostedGateway.masterNotice(for: account.id).destination { return true }
            return false
        }
        try await Task.sleep(for: .milliseconds(150))
        #expect(try capture(host, name: "main-other-master").contains("fixture desktop"))

        await api.setUnavailable(true)
        try await wait { store.hostedGateway.masterNotice(for: account.id).destination == .unknown }
        try await Task.sleep(for: .milliseconds(150))
        let expired = try capture(host, name: "main-expired-authority")
        #expect(expired.contains("reconnect") || expired.contains("reconnexion"))

        await api.setUnavailable(false)
        try await wait { store.hostedGateway.masterNotice(for: account.id).destination != .unknown }
        try await Task.sleep(for: .milliseconds(150))
        #expect(try capture(host, name: "main-recovered-authority").contains("fixture desktop"))
        #expect(navigation.tab == .contacts && store.state.profiles.count == 1)
        #expect(engine.calls.isEmpty, "authority repaint does not control native calls")
        await store.shutdown()
    }
}

private actor MainAuthorityTransport: HostedGatewayTransport {
    private let installation = "ins_" + String(repeating: "1", count: 32)
    private let account = "acc_" + String(repeating: "2", count: 32)
    private var continuation: CheckedContinuation<Void, Never>?
    private var holding = true, claimed = false, remote = false, unavailable = false
    private var revision = 1
    func claimIsHeld() -> Bool { continuation != nil }
    func releaseClaim() { holding = false; continuation?.resume(); continuation = nil }
    func chooseRemote() { remote = true; revision += 1 }
    func setUnavailable(_ value: Bool) { unavailable = value }
    func request(method: String, path: String, bearer: String?, body: Data?) async throws -> Data {
        switch path {
        case "/v1/enrollment/begin":
            return try JSONSerialization.data(withJSONObject: ["challenge_id": "dge_" + String(repeating: "a", count: 32),
                "nonce": String(repeating: "A", count: 43), "expires_at": Date().addingTimeInterval(120).timeIntervalSince1970])
        case "/v1/enrollment/complete":
            return try JSONSerialization.data(withJSONObject: ["installation_id": installation, "tenant_id": "ten_" + String(repeating: "3", count: 32)])
        case "/v1/presence/accounts":
            let request = try JSONSerialization.jsonObject(with: #require(body)) as? [String: [[String: String]]]
            let accounts = request?["accounts"] ?? []
            if holding && !accounts.isEmpty { await withCheckedContinuation { continuation = $0 } }
            claimed = !accounts.isEmpty
            return try JSONSerialization.data(withJSONObject: ["accounts": accounts.map { ["id": account,
                "client_account_id": $0["client_account_id"]!, "label": $0["label"]!, "mode": "direct"] }])
        case "/v1/presence/route": throw HostedGatewayError.notHosted
        case "/v1/realtime/sync":
            try await Task.sleep(for: .milliseconds(100))
            if unavailable { throw HostedGatewayError.unavailable }
            let id = remote ? "ins_" + String(repeating: "4", count: 32) : installation
            let name = remote ? "Fixture Desktop" : "Fixture Mac"
            let accounts: [[String: Any]] = claimed ? [["account_id": account, "label": "Fixture", "master": ["installation_id": id, "name": name, "kind": "desktop"]]] : []
            return try JSONSerialization.data(withJSONObject: ["revision": revision, "lease_seconds": 3, "accounts": accounts,
                "devices": [["installation_id": id, "name": name, "kind": "desktop", "online": true]]])
        default: throw HostedGatewayError.invalidResponse
        }
    }
}

private struct MainAuthorityCrypto: HostedInstallationCryptography {
    func makePrivateKey() throws -> Data { P256.Signing.PrivateKey().rawRepresentation }
    func publicKey(for privateKey: Data) throws -> Data { try P256.Signing.PrivateKey(rawRepresentation: privateKey).publicKey.derRepresentation }
    func sign(_ payload: Data, privateKey: Data) throws -> Data { try P256.Signing.PrivateKey(rawRepresentation: privateKey).signature(for: payload).derRepresentation }
    func sha256(_ data: Data) -> String { SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined() }
}
private struct MainAuthorityAudioMonitor: AudioHardwareMonitor {
    func start(_ onChange: @escaping @Sendable () -> Void) {}
    func stop() {}
}
