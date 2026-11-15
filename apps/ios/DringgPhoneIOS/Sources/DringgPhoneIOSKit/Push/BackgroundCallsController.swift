import DringgAppCore
import DringgKit
import Foundation
import Observation
import os
import PushKit

// PUSH-002 (ADR 0014, phase 1): background incoming calls through the self-hosted push gateway.
//
// - `VoIPPushSource` wraps `PKPushRegistry` (.voIP). The token becomes the RFC 8599 push parameters of the gateway account
//   (pn-provider apns, pn-param <TeamID>.<bundle id>.voip, pn-prid <hex token>); a new token re-registers the account, an
//   invalidated token clears them. Every push is handed to the CallKit coordinator synchronously.
// - `BackgroundCallsController` owns the "Background calls" settings: gateway address/port/username (UserDefaults), the
//   password (Keychain, under the gateway account's id, like every account password) and the gateway's CA certificate
//   (a PEM file in the app container that the engine trusts with DG_TLS_TRUST_FILE_ONLY from the next launch).
//   The gateway account is an ordinary saved account (TLS, SRTP mandatory) that carries the push parameters; enabling it
//   does not change any other account.

/// Where PushKit's events go (the controller); the protocol lets tests drive it without PushKit.
@MainActor
public protocol VoIPPushHandling: AnyObject {
    func pushTokenChanged(_ token: Data?)
    /// Must report a CallKit call before returning; `completion` is PushKit's.
    func pushReceived(_ payload: [AnyHashable: Any], completion: @escaping @MainActor () -> Void)
}

/// `PKPushRegistry` for `.voIP` on the main queue.
@MainActor
public final class VoIPPushSource: NSObject, PKPushRegistryDelegate {
    private var registry: PKPushRegistry?
    public weak var handler: VoIPPushHandling?
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "push")

    public override init() { super.init() }

    /// Starts receiving the token and pushes. Must run at every launch, before the end of didFinishLaunching (a push that
    /// launched the app is delivered only once the registry exists).
    public func start() {
        guard registry == nil else { return }
        let r = PKPushRegistry(queue: .main)
        r.delegate = self
        r.desiredPushTypes = [.voIP]
        registry = r
        if let token = r.pushToken(for: .voIP) { handler?.pushTokenChanged(token) }
    }

    nonisolated public func pushRegistry(_ registry: PKPushRegistry, didUpdate pushCredentials: PKPushCredentials, for type: PKPushType) {
        guard type == .voIP else { return }
        let token = pushCredentials.token
        MainActor.assumeIsolated {
            Self.log.info("VoIP push token updated")
            handler?.pushTokenChanged(token)
        }
    }

    nonisolated public func pushRegistry(_ registry: PKPushRegistry, didInvalidatePushTokenFor type: PKPushType) {
        guard type == .voIP else { return }
        MainActor.assumeIsolated {
            Self.log.info("VoIP push token invalidated")
            handler?.pushTokenChanged(nil)
        }
    }

    nonisolated public func pushRegistry(_ registry: PKPushRegistry, didReceiveIncomingPushWith payload: PKPushPayload,
                                         for type: PKPushType, completion: @escaping () -> Void) {
        let box = MainQueueBox(value: (payload.dictionaryPayload, completion))
        MainActor.assumeIsolated {
            guard type == .voIP, let handler else {
                // Never happens with only .voIP registered; still report nothing silently: complete.
                box.value.1()
                return
            }
            // Synchronous: the CallKit report is handed over before this returns (Apple's rule for every VoIP push).
            handler.pushReceived(box.value.0) { box.value.1() }
        }
    }
}

/// The CA certificate file of the gateway in the app container (Application Support, file protection until first unlock).
public struct GatewayCAFile: Sendable {
    public let path: String
    public init(path: String) { self.path = path }

    public static func standard(identity: AppIdentity = .current) -> GatewayCAFile {
        GatewayCAFile(path: identity.applicationSupportDirectory().appendingPathComponent("gateway-ca.pem").path)
    }

    public var exists: Bool { FileManager.default.fileExists(atPath: path) }

    /// Validates (`GatewayCertificate`) and stores the certificate(s); only certificate blocks are written.
    public func install(_ data: Data) throws {
        let pem = try GatewayCertificate.normalizedPEM(data).get()
        let url = URL(fileURLWithPath: path)
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        try Data(pem.utf8).write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path)
    }

    public func remove() { try? FileManager.default.removeItem(atPath: path) }
}

/// The Background calls feature: settings, PushKit token, push parameters of the gateway account, status.
@MainActor
@Observable
public final class BackgroundCallsController: VoIPPushHandling {
    public private(set) var settings: GatewaySettings
    public private(set) var token: Data?
    /// The CA file existed when this launch created the engine (TLS is only possible with it, FILE_ONLY trust).
    public let caActiveThisLaunch: Bool
    public private(set) var caInstalled: Bool
    public let teamID: String?
    public let bundleID: String?

    private let store: AppStore
    private let settingsStore: any GatewaySettingsStoring
    private let secrets: any SecretStore
    public let caFile: GatewayCAFile
    @ObservationIgnored private weak var callKit: CallKitCoordinator?
    @ObservationIgnored private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "push")

    public init(store: AppStore, settingsStore: any GatewaySettingsStoring, secrets: any SecretStore, caFile: GatewayCAFile,
                caActiveThisLaunch: Bool, teamID: String?, bundleID: String?) {
        self.store = store; self.settingsStore = settingsStore; self.secrets = secrets; self.caFile = caFile
        self.caActiveThisLaunch = caActiveThisLaunch; self.teamID = teamID; self.bundleID = bundleID
        settings = settingsStore.load() ?? GatewaySettings()
        caInstalled = caFile.exists
    }

    /// The Team ID of this build, from the `AppIdentifierPrefix` Info.plist value (build-setting substitution).
    public static func teamIDFromBundle(_ bundle: Bundle = .main) -> String? {
        VoIPPushIdentity.teamID(appIdentifierPrefix: bundle.object(forInfoDictionaryKey: "AppIdentifierPrefix") as? String)
    }

    public func connect(_ coordinator: CallKitCoordinator) { callKit = coordinator }

    /// Push parameters for the gateway account now (nil: no token, no Team ID, or the feature is off).
    public var pushParameters: PushParameters? {
        guard settings.enabled else { return nil }
        return VoIPPushIdentity.parameters(token: token, teamID: teamID, bundleID: bundleID)
    }

    public var gatewayProfile: AccountProfile? { store.state.profiles.first { $0.id == settings.accountID } }

    public var status: BackgroundCallsStatus {
        let reg = gatewayProfile.flatMap { store.state.registration(of: $0) }
        return BackgroundCallsStatus(pushTokenPresent: token != nil, teamIDAvailable: teamID != nil,
                                     registration: gatewayProfile == nil ? nil : (reg?.registration ?? RegistrationState.none),
                                     registrationReason: reg?.lastReason ?? "", engineTLSAvailable: store.tlsStatus.isAvailable,
                                     caInstalled: caInstalled, diagnostics: callKit?.push.diagnostics ?? PushDiagnostics())
    }

    // MARK: VoIPPushHandling

    public func pushTokenChanged(_ token: Data?) {
        guard token != self.token else { return }
        self.token = token
        Task { await applyPushParameters() }
    }

    public func pushReceived(_ payload: [AnyHashable: Any], completion: @escaping @MainActor () -> Void) {
        let parsed = PushPayload.parse(payload)
        guard let callKit else {
            Self.log.error("push received before CallKit was ready")
            completion()
            return
        }
        callKit.handlePush(parsed, completion: completion)
    }

    /// Hands the current push parameters to the store (it re-adds the live gateway account when they changed).
    public func applyPushParameters() async {
        if let e = await store.setPushParameters(pushParameters, for: settings.accountID) {
            Self.log.error("updating the push parameters failed: \(e.detail, privacy: .public)")
        }
    }

    /// A push announced a call: the engine must run and the gateway account must register now (a registration the core still
    /// believes alive may have lapsed while iOS suspended the app, so a re-registration is forced).
    public func wakeForPush() {
        Task {
            if case .running = store.state.engine {
                await store.handleNetworkChange()
            } else {
                await store.start()
            }
        }
    }

    // MARK: settings

    /// Saves the settings and the gateway account. `password` nil/empty keeps the saved one. Returns the error to show.
    public func save(_ new: GatewaySettings, password: String?) async -> PresentableError? {
        if new.enabled, let p = new.problem { return PresentableError(title: L("Background calls"), detail: p) }
        var s = new
        s.accountID = settings.accountID
        let hadAccount = gatewayProfile != nil
        if !s.enabled && !hadAccount {
            settings = s
            settingsStore.save(s)
            return nil
        }
        if s.enabled, !hadAccount, (password ?? "").isEmpty {
            return PresentableError(title: L("Background calls"), detail: L("Enter the gateway password."))
        }
        await store.setPushParameters(s.enabled ? VoIPPushIdentity.parameters(token: token, teamID: teamID, bundleID: bundleID) : nil,
                                      for: s.accountID)
        var account = s.account()
        account.hasPassword = hadAccount ? (gatewayProfile?.settings.hasPassword ?? true) : true
        if let e = await store.saveAccount(account, password: password) { return e }
        settings = s
        settingsStore.save(s)
        return nil
    }

    /// Removes the gateway account (and its Keychain password); the settings stay, turned off.
    public func removeGatewayAccount() async -> PresentableError? {
        if gatewayProfile != nil, let e = await store.deleteAccount(settings.accountID) { return e }
        await store.setPushParameters(nil, for: settings.accountID)
        settings.enabled = false
        settingsStore.save(settings)
        return nil
    }

    public func installCertificate(_ data: Data) -> PresentableError? {
        do {
            try caFile.install(data)
            caInstalled = true
            return nil
        } catch let e as GatewayCertificate.ImportError {
            return PresentableError(title: L("Certificate not installed"), detail: e.description)
        } catch {
            return PresentableError(title: L("Certificate not installed"), detail: error.localizedDescription)
        }
    }

    public func removeCertificate() {
        caFile.remove()
        caInstalled = false
    }
}
