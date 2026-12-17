import DringgKit
import Foundation
import Observation

public enum HostedDeviceKind: String, Codable, Sendable { case desktop, mobile }
public enum HostedMasterPreference: String, Sendable { case thisDevice = "this_device", automatic }

public enum HostedMasterDestination: Sendable, Equatable {
    case unknown, unavailable, thisDevice(String), otherDevice(String, HostedDeviceKind)
}

/// A credential-free main-screen notice. Its destination comes only from a fresh server observation.
public struct HostedMasterNotice: Sendable, Equatable {
    public let destination: HostedMasterDestination
    public let pending: Bool
    public let canReceiveHere: Bool
    public let canUseAutomatic: Bool
    public let unavailableReason: String?
    public let failure: String?

    public init(destination: HostedMasterDestination, pending: Bool, canReceiveHere: Bool, canUseAutomatic: Bool,
                unavailableReason: String? = nil, failure: String? = nil) {
        self.destination = destination; self.pending = pending; self.canReceiveHere = canReceiveHere
        self.canUseAutomatic = canUseAutomatic; self.unavailableReason = unavailableReason; self.failure = failure
    }
    public var headline: String {
        switch destination {
        case .unknown: L("Current master: unknown (reconnecting)")
        case .unavailable: L("Current master: no available device")
        case .thisDevice: L("This device receives calls")
        case .otherDevice(let name, _): L("Calls ring on \(name)")
        }
    }
    public var deviceName: String? { if case .thisDevice(let name) = destination { name } else { nil } }
    public var isThisDevice: Bool { if case .thisDevice = destination { true } else { false } }
    public var symbol: String {
        switch destination {
        case .unknown: "wifi.slash"
        case .unavailable: "phone.down"
        case .thisDevice: "checkmark.circle.fill"
        case .otherDevice(_, .desktop): "desktopcomputer"
        case .otherDevice(_, .mobile): "iphone"
        }
    }
}

/// Credential-free server observations. A missing observation is unknown, never a cached routing decision.
public struct HostedMasterDevice: Codable, Sendable, Equatable {
    public let installationID: String
    public let name: String
    public let kind: HostedDeviceKind
    enum CodingKeys: String, CodingKey { case installationID = "installation_id", name, kind }
}

public enum HostedProviderStatus: String, Codable, Sendable, Equatable {
    case pending, registered, failed, disabled
}

public enum HostedProviderHealth: Sendable, Equatable {
    case notApplicable
    case registered
    case connecting
    case failed
    case disabled
    case stale

    public var presentation: StatePresentation? {
        switch self {
        case .notApplicable, .registered:
            return nil
        case .connecting:
            return StatePresentation(color: DGColor.stateWarn, icon: .spinner, text: L("Provider connecting…"), detail: nil)
        case .failed:
            return StatePresentation(color: DGColor.stateError, icon: .symbol("exclamationmark.circle.fill"), text: L("Provider unreachable"), detail: nil)
        case .stale:
            return StatePresentation(color: DGColor.stateWarn, icon: .symbol("exclamationmark.triangle.fill"), text: L("Provider unverified"), detail: nil)
        case .disabled:
            return StatePresentation(color: DGColor.stateEnded, icon: .symbol("pause.circle.fill"), text: L("Provider paused"), detail: nil)
        }
    }

    public var noticeText: String? {
        switch self {
        case .failed:
            return L("Provider registration failed — calls may not arrive until the provider reconnects.")
        case .stale:
            return L("Provider status could not be confirmed recently — incoming calls may be affected.")
        default:
            return nil
        }
    }
}

public struct HostedRealtimeAccount: Codable, Sendable, Equatable {
    public let accountID: String
    public let label: String
    public let master: HostedMasterDevice?
    public let directRegistrationEpoch: Int64?
    public let providerStatus: HostedProviderStatus?
    public let observedAt: Int64?
    enum CodingKeys: String, CodingKey {
        case accountID = "account_id", label, master
        case directRegistrationEpoch = "direct_registration_epoch"
        case providerStatus = "provider_status"
        case observedAt = "observed_at"
    }
    public init(accountID: String, label: String, master: HostedMasterDevice?,
                directRegistrationEpoch: Int64? = nil,
                providerStatus: HostedProviderStatus? = nil,
                observedAt: Int64? = nil) {
        self.accountID = accountID; self.label = label; self.master = master
        self.directRegistrationEpoch = directRegistrationEpoch
        self.providerStatus = providerStatus
        self.observedAt = observedAt
    }
}

public struct HostedRealtimeDevice: Codable, Sendable, Equatable {
    public let installationID: String
    public let name: String
    public let kind: HostedDeviceKind
    public let online: Bool
    enum CodingKeys: String, CodingKey { case installationID = "installation_id", name, kind, online }
}

public struct HostedRealtimeSnapshot: Codable, Sendable, Equatable {
    public let revision: Int
    public let leaseSeconds: Int
    public let accounts: [HostedRealtimeAccount]
    public let devices: [HostedRealtimeDevice]
    /// "Move to device": a per-installation value that changes only when this installation's /v1/handoff/list would
    /// change. Sent only by a gateway that supports handoff (and only on sync, asked for by `X-Dringg-Realtime-Handoff`).
    public let handoffRevision: Int?
    enum CodingKeys: String, CodingKey { case revision, leaseSeconds = "lease_seconds", accounts, devices, handoffRevision = "handoff_revision" }

    func validated() throws -> Self {
        guard revision >= 0, (handoffRevision ?? 0) >= 0, [3, 15].contains(leaseSeconds), accounts.count <= 8, devices.count <= 24,
              Set(accounts.map(\.accountID)).count == accounts.count,
              Set(devices.map(\.installationID)).count == devices.count,
              accounts.allSatisfy({
                  hostedID($0.accountID, prefix: "acc_") && $0.label.count <= 80 &&
                  ($0.directRegistrationEpoch ?? 0) >= 0 &&
                  ($0.observedAt.map { $0 >= 0 && $0 <= 4_102_444_800 } ?? true)
              }),
              devices.allSatisfy({ hostedID($0.installationID, prefix: "ins_") && validDeviceName($0.name) }),
              accounts.allSatisfy({ account in
                  guard let master = account.master else { return true }
                  return devices.contains { $0.installationID == master.installationID && $0.name == master.name && $0.kind == master.kind }
              }) else { throw HostedGatewayError.invalidResponse }
        return self
    }
}

public enum HostedGatewayError: Error, Sendable, Equatable {
    case invalidResponse, unauthorized, unavailable, rejected, storage, notHosted, hostedPaused, tlsUnavailable, masterNotReady
    case rateLimited(retryAfter: Int)
    var retryAfterSeconds: Int? {
        guard case .rateLimited(let seconds) = self else { return nil }
        return min(86_400, max(1, seconds))
    }
    public var message: String {
        switch self {
        case .invalidResponse: L("The hosted gateway returned an unsupported response.")
        case .unauthorized: L("This device is no longer authorized by the hosted gateway.")
        case .unavailable: L("The hosted gateway could not be reached. Current master is unknown.")
        case .rejected, .notHosted, .hostedPaused: L("The hosted gateway rejected the request. Check the account settings or try again later.")
        case .storage: L("Hosted credentials could not be read or saved in Keychain.")
        case .tlsUnavailable: L("Automatic hosted routing needs verified TLS certificate trust.")
        case .masterNotReady: L("This device is not ready to receive calls. Wait until the account is connected, then try again.")
        case .rateLimited: L("The hosted gateway has temporarily limited requests. This device will retry automatically.")
        }
    }
}

/// Injected transport keeps credentials out of views and makes protocol/lifecycle behavior testable.
public protocol HostedGatewayTransport: Sendable {
    func request(method: String, path: String, bearer: String?, body: Data?) async throws -> Data
    func request(method: String, path: String, bearer: String?, body: Data?, realtimeGatewayReady: [String]) async throws -> Data
    /// One `/v1/handoff/*` POST ("Move to device"): the HTTP status of ANY answer (the handoff rules tell 409, 400, 403 and
    /// 404 apart) and the body of a 2xx answer. Throws only on a transport failure.
    func handoff(path: String, bearer: String, body: Data) async throws -> (status: Int, body: Data)
    /// The same with the `Retry-After` seconds of a 429 (nil when absent).
    func handoffResponse(path: String, bearer: String, body: Data) async throws -> HandoffHTTPResponse
}

/// The answer of one `/v1/handoff/*` POST.
public struct HandoffHTTPResponse: Sendable {
    public var status: Int
    public var body: Data
    public var retryAfter: Int?
    public init(status: Int, body: Data, retryAfter: Int? = nil) { self.status = status; self.body = body; self.retryAfter = retryAfter }
}
extension HostedGatewayTransport {
    public func request(method: String, path: String, bearer: String?, body: Data?, realtimeGatewayReady: [String]) async throws -> Data {
        try await request(method: method, path: path, bearer: bearer, body: body)
    }
    /// Transports that only know `request` (test fixtures): a 2xx answer, anything else is a transport failure.
    public func handoff(path: String, bearer: String, body: Data) async throws -> (status: Int, body: Data) {
        (200, try await request(method: "POST", path: path, bearer: bearer, body: body))
    }
    public func handoffResponse(path: String, bearer: String, body: Data) async throws -> HandoffHTTPResponse {
        let r = try await handoff(path: path, bearer: bearer, body: body)
        return HandoffHTTPResponse(status: r.status, body: r.body)
    }
}

private final class HostedNoRedirect: NSObject, URLSessionTaskDelegate, Sendable {
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}

/// Fixed HTTPS origin, system certificate checks, no cookies/cache/redirects and bounded response bytes/time.
public struct HostedGatewayHTTP: HostedGatewayTransport {
    private static let sharedSession: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.httpCookieStorage = nil
        config.httpShouldSetCookies = false
        config.urlCache = nil
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        config.timeoutIntervalForRequest = 8
        config.timeoutIntervalForResource = 10
        return URLSession(configuration: config, delegate: HostedNoRedirect(), delegateQueue: nil)
    }()
    private let session: URLSession
    public init() {
        session = Self.sharedSession
    }
    init(session: URLSession) { self.session = session }

    /// The fixed gateway sends positive decimal seconds. Invalid or legacy headers receive a quiet fallback.
    static func retryAfter(_ value: String?) -> Int {
        guard let value, !value.isEmpty, value.utf8.count <= 10,
              value.utf8.allSatisfy({ $0 >= 48 && $0 <= 57 }), let seconds = Int(value), seconds > 0 else { return 60 }
        return min(seconds, 86_400)
    }

    public func request(method: String, path: String, bearer: String?, body: Data?) async throws -> Data {
        try await request(method: method, path: path, bearer: bearer, body: body, realtimeGatewayReady: [])
    }
    public func request(method: String, path: String, bearer: String?, body: Data?, realtimeGatewayReady: [String]) async throws -> Data {
        try Task.checkCancellation()
        guard path.hasPrefix("/v1/"), !path.contains("?"), !path.contains("#"), let url = URL(string: "https://phone.dringg.com" + path),
              body.map({ $0.count <= 16_384 }) ?? true else { throw HostedGatewayError.invalidResponse }
        var request = URLRequest(url: url)
        request.httpMethod = method
        if path == "/v1/realtime/sync" || path == "/v1/realtime/master" {
            request.setValue("3", forHTTPHeaderField: "X-Dringg-Realtime-Lease")
            request.setValue("1", forHTTPHeaderField: "X-Dringg-Realtime-Direct-Recovery")
            request.setValue("1", forHTTPHeaderField: "X-Dringg-Realtime-Provider-Status")
            request.timeoutInterval = 2.5
        }
        if path == "/v1/realtime/sync" {
            // Asks a supporting gateway for `handoff_revision` (an older one ignores the header).
            request.setValue("1", forHTTPHeaderField: "X-Dringg-Realtime-Handoff")
            guard realtimeGatewayReady.count <= 3, realtimeGatewayReady.allSatisfy({ hostedID($0, prefix: "acc_") })
            else { throw HostedGatewayError.invalidResponse }
            request.setValue(Set(realtimeGatewayReady).sorted().joined(separator: ","), forHTTPHeaderField: "X-Dringg-Realtime-Gateway-Ready")
        }
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if let bearer {
            guard isValidHostedBearer(bearer) else { throw HostedGatewayError.unauthorized }
            request.setValue("Bearer \(bearer)", forHTTPHeaderField: "Authorization")
        }
        request.httpBody = body
        if body != nil { request.setValue("application/json", forHTTPHeaderField: "Content-Type") }
        do {
            try Task.checkCancellation()
            let (bytes, response) = try await session.bytes(for: request)
            guard let response = response as? HTTPURLResponse else { throw HostedGatewayError.invalidResponse }
            guard (200..<300).contains(response.statusCode) else {
                bytes.task.cancel()
                if response.statusCode == 429 {
                    throw HostedGatewayError.rateLimited(retryAfter: Self.retryAfter(response.value(forHTTPHeaderField: "Retry-After")))
                }
                if response.statusCode == 401 || response.statusCode == 403 { throw HostedGatewayError.unauthorized }
                if path == "/v1/presence/route", response.statusCode == 404 { throw HostedGatewayError.notHosted }
                if path == "/v1/presence/route", response.statusCode == 409 { throw HostedGatewayError.hostedPaused }
                if path == "/v1/realtime/master", response.statusCode == 409 { throw HostedGatewayError.masterNotReady }
                if [400, 404, 409, 422].contains(response.statusCode) { throw HostedGatewayError.rejected }
                throw HostedGatewayError.unavailable
            }
            guard response.expectedContentLength <= 65_536 else { bytes.task.cancel(); throw HostedGatewayError.invalidResponse }
            var data = Data()
            for try await byte in bytes {
                try Task.checkCancellation()
                guard data.count < 65_536 else { bytes.task.cancel(); throw HostedGatewayError.invalidResponse }
                data.append(byte)
            }
            return data
        } catch let error as HostedGatewayError { throw error }
        catch is CancellationError { throw CancellationError() }
        catch { throw HostedGatewayError.unavailable }
    }

    public func handoff(path: String, bearer: String, body: Data) async throws -> (status: Int, body: Data) {
        let r = try await handoffResponse(path: path, bearer: bearer, body: body)
        return (r.status, r.body)
    }

    public func handoffResponse(path: String, bearer: String, body: Data) async throws -> HandoffHTTPResponse {
        try Task.checkCancellation()
        guard path.hasPrefix(HandoffWire.pathBase), !path.contains("?"), !path.contains("#"),
              let url = URL(string: "https://phone.dringg.com" + path), body.count <= 16_384,
              isValidHostedBearer(bearer) else { throw HostedGatewayError.invalidResponse }
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        request.timeoutInterval = 3
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue("Bearer \(bearer)", forHTTPHeaderField: "Authorization")
        request.httpBody = body
        do {
            let (bytes, response) = try await session.bytes(for: request)
            guard let response = response as? HTTPURLResponse else { throw HostedGatewayError.invalidResponse }
            guard (200..<300).contains(response.statusCode) else {
                bytes.task.cancel()
                let retry = response.statusCode == 429 ? Self.retryAfter(response.value(forHTTPHeaderField: "Retry-After")) : nil
                return HandoffHTTPResponse(status: response.statusCode, body: Data(), retryAfter: retry)
            }
            guard response.expectedContentLength <= 65_536 else { bytes.task.cancel(); throw HostedGatewayError.invalidResponse }
            var data = Data()
            for try await byte in bytes {
                try Task.checkCancellation()
                guard data.count < 65_536 else { bytes.task.cancel(); throw HostedGatewayError.invalidResponse }
                data.append(byte)
            }
            return HandoffHTTPResponse(status: response.statusCode, body: data)
        } catch let error as HostedGatewayError { throw error }
        catch is CancellationError { throw CancellationError() }
        catch { throw HostedGatewayError.unavailable }
    }
}

func isASCIIHex(_ bytes: Substring.UTF8View) -> Bool {
    bytes.allSatisfy { ($0 >= 48 && $0 <= 57) || ($0 >= 97 && $0 <= 102) }
}
func isASCIIBase64URL(_ bytes: Substring.UTF8View) -> Bool {
    bytes.allSatisfy {
        ($0 >= 65 && $0 <= 90) || ($0 >= 97 && $0 <= 122) || ($0 >= 48 && $0 <= 57) || $0 == 95 || $0 == 45
    }
}
func isValidHostedBearer(_ value: String) -> Bool {
    let utf8 = value.utf8
    guard utf8.count == 47, value.hasPrefix("dpi_") else { return false }
    return isASCIIBase64URL(value.dropFirst(4).utf8)
}
func isValidBase64URLToken(_ value: String, length: Int) -> Bool {
    value.utf8.count == length && isASCIIBase64URL(value[...].utf8)
}
func isValidBase64URLRange(_ value: String, min: Int, max: Int) -> Bool {
    let n = value.utf8.count
    return n >= min && n <= max && isASCIIBase64URL(value[...].utf8)
}
func isValidHex64(_ value: String) -> Bool {
    value.utf8.count == 64 && isASCIIHex(value[...].utf8)
}
func hostedID(_ value: String, prefix: String) -> Bool {
    let pLen = prefix.utf8.count
    guard value.utf8.count == pLen + 32, value.hasPrefix(prefix) else { return false }
    return isASCIIHex(value.dropFirst(prefix.count).utf8)
}
private func validDeviceName(_ value: String) -> Bool {
    !value.isEmpty && value.utf8.count <= 80 && !value.unicodeScalars.contains { $0.value < 32 || $0.value == 127 }
}

struct HostedSession: Codable, Sendable, CustomStringConvertible, CustomDebugStringConvertible {
    let installationID: String
    let tenantID: String
    let bearer: String
    enum CodingKeys: String, CodingKey { case installationID = "installation_id", tenantID = "tenant_id", bearer }
    var description: String { "HostedSession(<redacted>)" }
    var debugDescription: String { description }
    func validated() throws -> Self {
        guard hostedID(installationID, prefix: "ins_"), hostedID(tenantID, prefix: "ten_"),
              isValidHostedBearer(bearer) else { throw HostedGatewayError.invalidResponse }
        return self
    }
}

struct HostedRoute: Codable, Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    let accountID: String
    let profileID: UUID
    let username: String
    let password: String
    var description: String { "HostedRoute(<redacted>)" }
    var debugDescription: String { description }
}
struct HostedVault: Codable, Sendable, CustomStringConvertible, CustomDebugStringConvertible {
    var session: HostedSession
    var routes: [HostedRoute]
    var deviceName: String
    var presence: [HostedPresenceBinding]? = nil
    var description: String { "HostedVault(<redacted>)" }
    var debugDescription: String { description }
}

struct HostedPresenceBinding: Codable, Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    let accountID: String
    let profileID: UUID
    let proof: String?
    init(accountID: String, profileID: UUID, proof: String? = nil) {
        self.accountID = accountID; self.profileID = profileID; self.proof = proof
    }
    var description: String { "HostedPresenceBinding(<redacted>)" }
    var debugDescription: String { description }
}

/// One automatic presence connection for all saved accounts. Provider routing and credentials remain native.
@MainActor @Observable
public final class HostedGatewayModel {
    public private(set) var snapshot: HostedRealtimeSnapshot?
    public private(set) var problem: HostedGatewayError?
    public private(set) var busy = false
    public private(set) var connected = false
    private var preferencePending: Set<String> = []
    private var preferenceFailures: [String: HostedGatewayError] = [:]
    @ObservationIgnored private let secrets: any SecretStore
    @ObservationIgnored private let transport: any HostedGatewayTransport
    @ObservationIgnored private let cryptography: (any HostedInstallationCryptography)?
    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let markerKey: String
    @ObservationIgnored private let deviceName: String
    @ObservationIgnored private var vault: HostedVault?
    @ObservationIgnored private var identity: HostedInstallationIdentity?
    @ObservationIgnored private var hostedProfiles: Set<UUID>
    @ObservationIgnored private weak var store: AppStore?
    @ObservationIgnored private var task: Task<Void, Never>?
    @ObservationIgnored private let clock = ContinuousClock()
    @ObservationIgnored private var authorityDeadline: ContinuousClock.Instant?
    @ObservationIgnored private var authorityExpiry: Task<Void, Never>?
    @ObservationIgnored private var heartbeat: Task<Void, Never>?
    @ObservationIgnored private var heartbeatSleep: Task<Void, Never>?
    @ObservationIgnored private var latestRevision = -1
    @ObservationIgnored private var realtimeBusy = false
    @ObservationIgnored private var realtimeWaiters: [(UUID, CheckedContinuation<Void, any Error>)] = []
    @ObservationIgnored private var suspended = false
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var claimsGeneration = 0
    @ObservationIgnored private var claimedGeneration = -1
    @ObservationIgnored private var nextClaim = Date.distantPast
    @ObservationIgnored private var storageFailed = false
    @ObservationIgnored private var routeCheckAt = Date.distantPast
    @ObservationIgnored private var routePending: Set<UUID> = []
    @ObservationIgnored private var routingProblem: HostedGatewayError?
    @ObservationIgnored private var maintenanceProblem: HostedGatewayError?
    @ObservationIgnored private var maintenanceNotBefore: ContinuousClock.Instant?
    @ObservationIgnored private var realtimeNotBefore: ContinuousClock.Instant?
    @ObservationIgnored private var readinessGeneration = 0
    @ObservationIgnored private var retrySleep: Task<Void, Never>?
    @ObservationIgnored private var urgentRouteChecks: Set<String> = []
    @ObservationIgnored private var lastRouteChecks: [String: Date] = [:]
    @ObservationIgnored private var directEpochs: [String: Int64] = [:]
    // Dedicated items in the bundle-scoped Keychain; never written to defaults or the account database.
    nonisolated static let vaultKey = UUID(uuidString: "D62DF9A4-6821-4D7C-9E9A-BFD01BF318CC")!
    nonisolated static let identityKey = UUID(uuidString: "D62DF9A4-6821-4D7C-9E9A-BFD01BF318CE")!

    public init(secrets: any SecretStore, transport: any HostedGatewayTransport = HostedGatewayHTTP(),
                cryptography: (any HostedInstallationCryptography)? = nil, deviceName: String = "Apple device",
                defaults: UserDefaults = .standard, identity: AppIdentity = .current) {
        self.secrets = secrets; self.transport = transport; self.cryptography = cryptography; self.defaults = defaults
        var name = deviceName
        while name.utf8.count > 80 { name.removeLast() }
        self.deviceName = validDeviceName(name) ? name : "Apple device"
        markerKey = identity.defaultsKey("hostedGatewayProfiles")
        hostedProfiles = Set((defaults.stringArray(forKey: markerKey) ?? []).compactMap(UUID.init(uuidString:)))
        handoffClient = HandoffGatewayClient(
            transport: transport,
            session: { [weak self] in self?.vault.map { ($0.session.installationID, $0.session.bearer) } },
            onListing: { [weak self] o in self?.onHandoffListing?(o) },
            onPeers: { [weak self] in self?.handoffPeersRevision += 1 })
        // The handoff client never sends anything before a sync shows `handoff_revision`.
    }

    // MARK: "Move to device" (the /v1/handoff/* endpoints; not part of the realtime gate)

    /// The handoff client: requests, listings on revision changes, per-account peers.
    @ObservationIgnored private(set) var handoffClient: HandoffGatewayClient!
    /// Bumped when the per-account device lists change (views re-read the Move availability).
    public private(set) var handoffPeersRevision = 0
    /// Receives every handoff listing (the store's coordinator).
    @ObservationIgnored var onHandoffListing: (@MainActor (HandoffObservation) -> Void)?

    /// App shutdown: queued handoff requests are answered unreachable and nothing more is sent.
    func stopHandoff() { handoffClient.stop() }

    /// What the handoff decisions need from the realtime client now.
    public func handoffView() -> HandoffGatewayView {
        var links: [UUID: String] = [:]
        for b in bindings { links[b.profileID] = b.accountID }
        return handoffClient.view(enrolled: vault != nil, installationID: vault?.session.installationID ?? "", links: links)
    }

    public func isHosted(_ profile: UUID) -> Bool { hostedProfiles.contains(profile) }
    private var bindings: [HostedPresenceBinding] {
        vault?.presence ?? vault?.routes.map { HostedPresenceBinding(accountID: $0.accountID, profileID: $0.profileID) } ?? []
    }

    public static let providerStaleThreshold: TimeInterval = 60

    public func providerHealth(for profile: UUID, now: Date = Date()) -> HostedProviderHealth {
        guard isHosted(profile), let account = freshAccount(for: profile), let status = account.providerStatus else {
            return .notApplicable
        }
        switch status {
        case .failed: return .failed
        case .disabled: return .disabled
        case .pending: return .connecting
        case .registered:
            guard let observedAt = account.observedAt else { return .stale }
            return now.timeIntervalSince1970 - Double(observedAt) > Self.providerStaleThreshold ? .stale : .registered
        }
    }
    public func masterText(for profile: UUID) -> String? {
        guard cryptography != nil || isHosted(profile) || bindings.contains(where: { $0.profileID == profile }) else { return nil }
        guard let account = freshAccount(for: profile) else { return L("Current master: unknown (reconnecting)") }
        guard let master = account.master else { return L("Current master: no available device") }
        return master.installationID == vault?.session.installationID
            ? L("Current master: \(master.name) (this device)") : L("Current master: \(master.name)")
    }

    public func masterNotice(for profile: UUID) -> HostedMasterNotice {
        let binding = bindings.first { $0.profileID == profile }
        let account = freshAccount(for: profile)
        let pending = binding.map { preferencePending.contains($0.accountID) } ?? false
        let authorized = account != nil && binding != nil && vault != nil && !suspended && store?.state.network != .offline
        let ready = store?.state.profiles.first(where: { $0.id == profile }).map { local in
            local.settings.enabled && store?.state.registration(of: local)?.registration == .registered && !routePending.contains(profile)
        } ?? false
        let destination: HostedMasterDestination
        if let account {
            if let master = account.master {
                destination = master.installationID == vault?.session.installationID
                    ? .thisDevice(master.name) : .otherDevice(master.name, master.kind)
            } else { destination = .unavailable }
        } else { destination = .unknown }
        let failure = binding.flatMap { preferenceFailures[$0.accountID] }.map { error in
            error == .masterNotReady || error.retryAfterSeconds != nil ? error.message : L("Could not change the master device. Check your connection and try again.")
        }
        let unavailableReason: String?
        if pending || (authorized && ready) { unavailableReason = nil }
        else if routingProblem == .tlsUnavailable { unavailableReason = HostedGatewayError.tlsUnavailable.message }
        else if routePending.contains(profile), store?.state.liveCalls.isEmpty == false {
            unavailableReason = L("The current call must end before this device can receive new hosted calls.")
        } else { unavailableReason = authorized ? L("Connect this SIP account to receive calls here.") : L("Reconnect to choose a master device.") }
        return HostedMasterNotice(destination: destination, pending: pending,
                                  canReceiveHere: authorized && ready && !pending, canUseAutomatic: authorized && !pending,
                                  unavailableReason: unavailableReason,
                                  failure: failure)
    }

    /// Changes the account's preference for future incoming calls only. Existing native calls are untouched.
    public func setMasterPreference(_ preference: HostedMasterPreference, for profile: UUID) async {
        guard let binding = bindings.first(where: { $0.profileID == profile }), let vault,
              !preferencePending.contains(binding.accountID) else { return }
        let notice = masterNotice(for: profile)
        guard preference == .thisDevice ? notice.canReceiveHere : notice.canUseAutomatic else {
            preferenceFailures[binding.accountID] = .masterNotReady
            return
        }
        preferencePending.insert(binding.accountID); preferenceFailures[binding.accountID] = nil
        defer { preferencePending.remove(binding.accountID) }
        let generation = generation, claimsGeneration = claimsGeneration, readinessGeneration = readinessGeneration
        do { try await beginRealtimeRequest() } catch { return }
        defer { endRealtimeRequest() }
        do {
            try Task.checkCancellation()
            try checkRealtimeCooldown()
            guard generation == self.generation, claimsGeneration == self.claimsGeneration,
                  readinessGeneration == self.readinessGeneration, freshAccount(for: profile) != nil else { throw HostedGatewayError.unavailable }
            let body = try JSONSerialization.data(withJSONObject: ["account_id": binding.accountID, "mode": preference.rawValue])
            let started = clock.now
            let data = try await realtimeRequest(path: "/v1/realtime/master", bearer: vault.session.bearer, body: body)
            try Task.checkCancellation()
            let next = try JSONDecoder().decode(HostedRealtimeSnapshot.self, from: data).validated()
            guard clock.now < started.advanced(by: .seconds(3)), next.accounts.contains(where: { $0.accountID == binding.accountID })
            else { throw HostedGatewayError.invalidResponse }
            guard generation == self.generation, claimsGeneration == self.claimsGeneration,
                  readinessGeneration == self.readinessGeneration,
                  bindings.contains(where: { $0.profileID == profile && $0.accountID == binding.accountID }) else { return }
            // A concurrent stream response may already be newer. Never replace it with an older HTTP result.
            guard next.revision >= latestRevision else { return }
            publish(next, started: started)
        } catch is CancellationError { return }
        catch {
            guard generation == self.generation, claimsGeneration == self.claimsGeneration else { return }
            preferenceFailures[binding.accountID] = (error as? HostedGatewayError) ?? .invalidResponse
            if let seconds = (error as? HostedGatewayError)?.retryAfterSeconds {
                realtimeNotBefore = clock.now.advanced(by: .seconds(seconds))
            }
            if error as? HostedGatewayError == .masterNotReady { routeCheckAt = .distantPast }
        }
    }

    /// Called only for a new incoming call. A stale or absent observation keeps normal provider fallback behavior.
    func shouldSuppressIncoming(for profile: UUID) -> Bool {
        guard let master = freshAccount(for: profile)?.master, let installation = vault?.session.installationID else { return false }
        return master.installationID != installation
    }

    private func freshAccount(for profile: UUID) -> HostedRealtimeAccount? {
        // An initially unknown view must observe the first accepted response even while claims are pending.
        // These private lifecycle guards can return early; they must not hide the observable dependency.
        let observation = snapshot
        guard store?.state.network != .offline, (cryptography == nil || claimedGeneration == claimsGeneration),
              let observation, let authorityDeadline, clock.now < authorityDeadline,
              let binding = bindings.first(where: { $0.profileID == profile }) else { return nil }
        return observation.accounts.first { $0.accountID == binding.accountID }
    }

    private func clearAuthority() {
        authorityExpiry?.cancel(); authorityExpiry = nil; authorityDeadline = nil; snapshot = nil
    }

    /// The server renews when the request arrives, not when a held response finally reaches this device.
    /// Legacy peers still report 15 in the body; every accepted response has the same three-second ceiling.
    private func publish(_ next: HostedRealtimeSnapshot, started: ContinuousClock.Instant) {
        let deadline = started.advanced(by: .seconds(3))
        guard clock.now < deadline else { return }
        authorityExpiry?.cancel(); authorityDeadline = deadline
        latestRevision = max(latestRevision, next.revision)
        snapshot = next; problem = routingProblem ?? maintenanceProblem
        authorityExpiry = Task { @MainActor [weak self] in
            do { try await ContinuousClock().sleep(until: deadline) } catch { return }
            guard let self, self.authorityDeadline == deadline else { return }
            self.clearAuthority()
            if let until = self.realtimeNotBefore, self.clock.now < until {
                let remaining = self.clock.now.duration(to: until).components.seconds
                self.problem = .rateLimited(retryAfter: max(1, Int(remaining) + 1))
            } else { self.problem = self.maintenanceProblem ?? .unavailable }
        }
    }

    private func beginRealtimeRequest() async throws {
        try Task.checkCancellation()
        guard realtimeBusy else { realtimeBusy = true; return }
        let id = UUID()
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, any Error>) in
                if Task.isCancelled { continuation.resume(throwing: CancellationError()) }
                else { realtimeWaiters.append((id, continuation)) }
            }
        } onCancel: {
            Task { @MainActor [weak self] in
                guard let self, let index = self.realtimeWaiters.firstIndex(where: { $0.0 == id }) else { return }
                self.realtimeWaiters.remove(at: index).1.resume(throwing: CancellationError())
            }
        }
    }
    private func endRealtimeRequest() {
        if realtimeWaiters.isEmpty { realtimeBusy = false }
        else { realtimeWaiters.removeFirst().1.resume() }
    }

    /// Sync, master changes and shutdown withdrawal share one gate. Maintenance uses separate endpoints,
    /// so an eight-second route acknowledgement or a Keychain prompt cannot block unchanged heartbeats.
    private func realtimeRequest(path: String, bearer: String, body: Data, gatewayReady: [String] = []) async throws -> Data {
        try Task.checkCancellation()
        let transport = transport
        return try await withThrowingTaskGroup(of: Data.self) { group in
            group.addTask { try await transport.request(method: "POST", path: path, bearer: bearer, body: body, realtimeGatewayReady: gatewayReady) }
            group.addTask {
                try await Task.sleep(for: .milliseconds(2_500))
                throw HostedGatewayError.unavailable
            }
            defer { group.cancelAll() }
            guard let response = try await group.next() else { throw HostedGatewayError.unavailable }
            return response
        }
    }

    private func startHeartbeat(generation currentGeneration: Int) {
        heartbeat = Task { @MainActor [weak self] in
            while !Task.isCancelled {
                guard let self, self.generation == currentGeneration else { return }
                if let deadline = self.realtimeNotBefore, self.clock.now < deadline {
                    let sleep = Task<Void, Never> { _ = try? await ContinuousClock().sleep(until: deadline) }
                    self.heartbeatSleep = sleep; await sleep.value; self.heartbeatSleep = nil
                    continue
                }
                let started = self.clock.now
                let inputReadiness = self.readinessGeneration, inputClaims = self.claimsGeneration
                if self.vault != nil && (self.cryptography == nil || self.claimedGeneration >= 0) {
                    do { try await self.sync() }
                    catch is CancellationError { return }
                    catch {
                        guard self.generation == currentGeneration else { return }
                        let failure = (error as? HostedGatewayError) ?? .invalidResponse
                        self.problem = failure
                        if let seconds = failure.retryAfterSeconds {
                            self.realtimeNotBefore = self.clock.now.advanced(by: .seconds(seconds))
                        }
                        // Brief transport jitter retains already proven authority only until its original deadline.
                        if failure == .unauthorized || failure == .invalidResponse { self.clearAuthority() }
                        if failure == .unauthorized { return }
                    }
                }
                guard !Task.isCancelled, self.generation == currentGeneration else { return }
                if inputReadiness != self.readinessGeneration || inputClaims != self.claimsGeneration { continue }
                let deadline = started.advanced(by: self.vault == nil ? .milliseconds(100) : .seconds(1))
                let sleep = Task<Void, Never> { _ = try? await ContinuousClock().sleep(until: deadline) }
                self.heartbeatSleep = sleep; await sleep.value; self.heartbeatSleep = nil
            }
        }
    }

    func restore() async {
        let secrets = secrets
        do {
            let (text, identityText) = try await Task.detached {
                (try secrets.password(for: Self.vaultKey), try secrets.password(for: Self.identityKey))
            }.value
            if let identityText, let cryptography {
                let restored = try JSONDecoder().decode(HostedInstallationIdentity.self, from: Data(identityText.utf8))
                _ = try restored.validated(cryptography: cryptography); identity = restored
                if let retryAt = restored.retryNotBefore {
                    let seconds = min(86_400, max(0, retryAt - Date().timeIntervalSince1970))
                    if seconds > 0 {
                        maintenanceNotBefore = clock.now.advanced(by: .seconds(seconds))
                        maintenanceProblem = .rateLimited(retryAfter: Int(ceil(seconds))); problem = maintenanceProblem
                    }
                }
            }
            guard let text else { return }
            let restored = try JSONDecoder().decode(HostedVault.self, from: Data(text.utf8))
            _ = try restored.session.validated()
            guard validDeviceName(restored.deviceName), restored.routes.count <= 8,
                  restored.routes.allSatisfy({ hostedID($0.accountID, prefix: "acc_") && hostedID($0.username, prefix: "dgp_") && isValidBase64URLToken($0.password, length: 43) }),
                  restored.presence.map({ $0.count <= 3 && Set($0.map(\.profileID)).count == $0.count && $0.allSatisfy { hostedID($0.accountID, prefix: "acc_") && ($0.proof.map { isValidHex64($0) } ?? true) } }) ?? true
            else { throw HostedGatewayError.storage }
            vault = restored; connected = true
            hostedProfiles.formUnion(restored.routes.map(\.profileID)); saveMarkers()
        } catch { storageFailed = true; problem = .storage }
    }

    func configuration(_ settings: StoredAccount, password: String?) -> AccountConfiguration {
        guard isHosted(settings.id) else { return settings.configuration(password: password) }
        let route = vault?.routes.first { $0.profileID == settings.id }
        if let binding = bindings.first(where: { $0.profileID == settings.id }), let proof = binding.proof,
           let password, let cryptography,
           (binding.accountID != route?.accountID || (try? HostedAccountIdentity.proof(settings: settings, password: password, cryptography: cryptography)) != proof) {
            // An explicit edit of provider identity or password takes effect immediately; it must never call through
            // an older account's generated route while automatic matching is still in flight.
            return settings.configuration(password: password)
        }
        var c = settings.configuration(password: route?.password)
        c.username = route?.username ?? "unavailable"
        c.domain = "phone.dringg.com:5061"
        c.authUsername = route?.username
        c.outboundProxy = "phone.dringg.com:5061"
        c.transport = .tls; c.srtp = .mandatory; c.srtpAllowInsecureSignaling = false
        c.registerOnAdd = settings.enabled && route != nil
        return c
    }

    func start(store: AppStore) { self.store = store; restart() }
    func accountsChanged() { claimsGeneration += 1; directEpochs = [:]; clearAuthority(); preferenceFailures = [:]; retrySleep?.cancel(); heartbeatSleep?.cancel() }
    func availabilityChanged() {
        readinessGeneration += 1; clearAuthority(); retrySleep?.cancel(); heartbeatSleep?.cancel()
        urgentRouteChecks.formUnion(bindings.filter { binding in
            vault?.routes.contains(where: { $0.profileID == binding.profileID && $0.accountID == binding.accountID }) != true
        }.map(\.accountID))
    }
    func stop() {
        generation += 1; task?.cancel(); task = nil; heartbeat?.cancel(); heartbeat = nil
        retrySleep?.cancel(); retrySleep = nil; heartbeatSleep?.cancel(); heartbeatSleep = nil; clearAuthority()
    }
    /// Actual app shutdown only. Background suspension retains mobile push eligibility and never invokes this.
    /// The session is already in memory; termination does not wait on Keychain or an unbounded request.
    func withdrawForShutdown() async {
        guard let vault else { return }
        #if os(iOS)
        let kind = "mobile"
        #else
        let kind = "desktop"
        #endif
        guard let body = try? JSONSerialization.data(withJSONObject: ["kind": kind, "name": vault.deviceName,
            "ready_accounts": [String](), "enabled_accounts": [String](), "wait_seconds": 0]) else { return }
        let bearer = vault.session.bearer
        let withdrawal = Task { @MainActor in await performWithdrawal(bearer: bearer, body: body) }
        let deadline = Task { _ = try? await Task.sleep(for: .seconds(2)); withdrawal.cancel() }
        await withdrawal.value; deadline.cancel()
    }
    private func performWithdrawal(bearer: String, body: Data) async {
        do { try await beginRealtimeRequest() } catch { return }
        defer { endRealtimeRequest() }
        for _ in 0..<20 {
            guard !Task.isCancelled else { return }
            do {
                _ = try await realtimeRequest(path: "/v1/realtime/sync", bearer: bearer, body: body)
                return
            } catch is CancellationError { return }
            catch HostedGatewayError.unauthorized { return }
            catch let error as HostedGatewayError where error.retryAfterSeconds != nil { return }
            catch { _ = try? await Task.sleep(for: .milliseconds(100)) }
        }
    }
    public func setSuspended(_ value: Bool) {
        guard suspended != value else { return }
        suspended = value
        if value { stop() } else { restart() }
    }

    private func ensureSession() async throws {
        let currentGeneration = generation
        try checkEnrollmentGeneration(currentGeneration)
        guard vault == nil else { return }
        guard !busy else { throw HostedGatewayError.unavailable }
        guard let cryptography else { throw HostedGatewayError.unavailable }
        busy = true; defer { busy = false }
        if identity == nil { try await persistIdentity(HostedInstallationIdentity.make(cryptography: cryptography)) }
        try checkEnrollmentGeneration(currentGeneration)
        guard var nextIdentity = identity else { throw HostedGatewayError.storage }
        if nextIdentity.clientNonce == nil {
            nextIdentity.prepareClientNonce(); try await persistIdentity(nextIdentity)
            try checkEnrollmentGeneration(currentGeneration)
        }
        // Leave enough life for the bounded completion request. Keychain may have shown a long-running prompt.
        while nextIdentity.pending.map({ $0.expiresAt <= Date().addingTimeInterval(10).timeIntervalSince1970 }) ?? true {
            if let pending = nextIdentity.pending, pending.expiresAt > Date().timeIntervalSince1970 {
                // Begin is idempotent for this nonce until expiry. Repeating it now would only consume its quota.
                let remaining = pending.expiresAt + 1 - Date().timeIntervalSince1970
                try await Task.sleep(for: .seconds(max(0, remaining)))
                try checkEnrollmentGeneration(currentGeneration)
            }
            if nextIdentity.pending != nil {
                // A new challenge attempt gets a new nonce; the private key and bearer remain the installation identity.
                nextIdentity.abandonExpiredProof()
                try await persistIdentity(nextIdentity)
                try checkEnrollmentGeneration(currentGeneration)
            }
            nextIdentity.pending = try await nextIdentity.prepareProof(transport: transport, cryptography: cryptography, deviceName: deviceName)
            try checkEnrollmentGeneration(currentGeneration)
            nextIdentity.retryNotBefore = nil
            try await persistIdentity(nextIdentity)
            try checkEnrollmentGeneration(currentGeneration)
        }
        let session = try await nextIdentity.complete(transport: transport)
        try checkEnrollmentGeneration(currentGeneration)
        let next = HostedVault(session: session, routes: [], deviceName: deviceName)
        try await persist(next)
        try checkEnrollmentGeneration(currentGeneration)
        vault = next; connected = true
    }

    private func checkEnrollmentGeneration(_ expected: Int) throws {
        try Task.checkCancellation()
        guard generation == expected, !suspended else { throw CancellationError() }
    }

    private func persistIdentity(_ next: HostedInstallationIdentity) async throws {
        let text = String(decoding: try JSONEncoder().encode(next), as: UTF8.self), secrets = secrets
        do { try await Task.detached { try secrets.setPassword(text, for: Self.identityKey) }.value }
        catch { throw HostedGatewayError.storage }
        // Keep private in-memory identity aligned with the completed durable write even after cancellation;
        // `busy` prevents another enrollment from replacing it. Canceled work may not start its next RPC.
        identity = next
        try Task.checkCancellation()
    }

    private func checkRealtimeCooldown() throws {
        if let deadline = realtimeNotBefore, clock.now < deadline {
            let remaining = clock.now.duration(to: deadline).components
            throw HostedGatewayError.rateLimited(retryAfter: max(1, Int(remaining.seconds) + 1))
        }
    }

    private func claimAccounts() async throws {
        guard var vault, let store, let cryptography else { return }
        let thisClaim = claimsGeneration
        let settings = Array(store.state.profiles.map(\.settings).prefix(3))
        let routedProfiles = Set(vault.routes.map(\.profileID))
        let secrets = secrets
        let proofs: [(UUID, String, String)]
        do {
            proofs = try await Task.detached {
                try settings.compactMap { settings in
                    guard let password = try secrets.password(for: settings.id), !password.isEmpty else {
                        // A legacy imported route has no original provider secret. Do not silently revoke it while
                        // replacing the installation's account claims; leave the protected route fail closed.
                        if routedProfiles.contains(settings.id) { throw HostedGatewayError.storage }
                        return nil
                    }
                    let proof = try HostedAccountIdentity.proof(settings: settings, password: password, cryptography: cryptography)
                    var label = settings.title
                    while label.utf8.count > 80 { label.removeLast() }
                    return (settings.id, label, proof)
                }
            }.value
        } catch { throw (error as? HostedGatewayError) ?? .storage }
        try Task.checkCancellation()
        let body = try JSONSerialization.data(withJSONObject: ["accounts": proofs.map { ["client_account_id": $0.0.uuidString.lowercased(), "label": $0.1, "proof": $0.2] }])
        struct Claimed: Decodable {
            let id: String; let client_account_id: UUID; let label: String; let mode: String
        }
        struct Response: Decodable { let accounts: [Claimed] }
        let response = try await transport.request(method: "POST", path: "/v1/presence/accounts", bearer: vault.session.bearer, body: body)
        try Task.checkCancellation()
        let claims = try JSONDecoder().decode(Response.self, from: response).accounts
        let claimedIDs = Set(claims.map(\.client_account_id))
        guard claims.count == proofs.count, claimedIDs == Set(proofs.map { $0.0 }),
              claims.allSatisfy({ hostedID($0.id, prefix: "acc_") && ["direct", "gateway"].contains($0.mode) && $0.label.utf8.count <= 80 })
        else { throw HostedGatewayError.invalidResponse }
        guard thisClaim == claimsGeneration else { return }
        vault.presence = claims.map { claim in
            HostedPresenceBinding(accountID: claim.id, profileID: claim.client_account_id,
                                  proof: proofs.first(where: { $0.0 == claim.client_account_id })?.2)
        }
        try await persist(vault)
        try Task.checkCancellation()
        guard thisClaim == claimsGeneration else { return }
        self.vault = vault; claimedGeneration = thisClaim; nextClaim = Date().addingTimeInterval(30)
        routeCheckAt = .distantPast
    }

    /// A matching account already enabled for hosted calling supplies only this installation's generated route.
    /// Presence-only accounts keep their native provider route. No upstream credential is uploaded here.
    private func discoverRoutes(only requestedAccounts: Set<String>? = nil) async throws {
        guard var nextVault = vault, let store, cryptography != nil else { return }
        let currentClaim = claimsGeneration
        let localBindings = bindings
        let savedProfiles = Set(store.state.profiles.map(\.id))
        var changedProfiles = Set(nextVault.routes.filter { !savedProfiles.contains($0.profileID) }.map(\.profileID))
        nextVault.routes.removeAll { !savedProfiles.contains($0.profileID) }
        struct RouteResponse: Decodable {
            let id: String
            let gateway: Gateway
            struct Gateway: Decodable {
                let host: String; let port: Int; let transport: String; let srtp: String
                let username: String; let password: String
            }
        }
        let requested = Set(localBindings.map(\.accountID)).filter { requestedAccounts?.contains($0) ?? true }
        var checkedAccounts: [String] = []
        for accountID in requested.sorted() {
            lastRouteChecks[accountID] = Date()
            let aliases = localBindings.filter { $0.accountID == accountID }
            do {
                let body = try JSONSerialization.data(withJSONObject: ["account_id": accountID])
                let data = try await transport.request(method: "POST", path: "/v1/presence/route", bearer: nextVault.session.bearer, body: body)
                try Task.checkCancellation()
                let response = try JSONDecoder().decode(RouteResponse.self, from: data)
                let gateway = response.gateway
                guard response.id == accountID, gateway.host.lowercased() == "phone.dringg.com", gateway.port == 5061,
                      gateway.transport == "tls", gateway.srtp == "mandatory", hostedID(gateway.username, prefix: "dgp_"),
                      isValidBase64URLToken(gateway.password, length: 43)
                else { throw HostedGatewayError.invalidResponse }
                for binding in aliases {
                    let route = HostedRoute(accountID: accountID, profileID: binding.profileID, username: gateway.username, password: gateway.password)
                    if nextVault.routes.first(where: { $0.profileID == binding.profileID }) != route {
                        nextVault.routes.removeAll { $0.profileID == binding.profileID }; nextVault.routes.append(route)
                        changedProfiles.insert(binding.profileID)
                    }
                }
            } catch HostedGatewayError.notHosted {
                // Removing hosted calling restores the original native provider route automatically.
                for binding in aliases where nextVault.routes.contains(where: { $0.profileID == binding.profileID }) {
                    nextVault.routes.removeAll { $0.profileID == binding.profileID }; changedProfiles.insert(binding.profileID)
                }
            } catch HostedGatewayError.hostedPaused {
                // A paused hosted provider retains its protected route, ready for the owner's later resume.
            }
            checkedAccounts.append(accountID)
        }
        guard currentClaim == claimsGeneration else { return }
        // An edited SIP identity must never retain a route for its old account group.
        for binding in localBindings where nextVault.routes.contains(where: { $0.profileID == binding.profileID && $0.accountID != binding.accountID }) {
            nextVault.routes.removeAll { $0.profileID == binding.profileID }; changedProfiles.insert(binding.profileID)
        }
        guard !changedProfiles.isEmpty else {
            for accountID in checkedAccounts { urgentRouteChecks.remove(accountID) }
            if requestedAccounts == nil { routeCheckAt = Date().addingTimeInterval(30) }
            return
        }
        let addedPending = changedProfiles.intersection(savedProfiles).subtracting(routePending)
        routePending.formUnion(addedPending)
        clearAuthority()
        // The server also atomically withdraws direct readiness when allocating a gateway route. Publish the local
        // handoff explicitly before replacing SIP registration, including a previously generated route retry.
        do {
            try await sync(immediate: true)
            guard currentClaim == claimsGeneration else {
                routePending.subtract(addedPending)
                return
            }
            try await persist(nextVault)
            try Task.checkCancellation()
            guard currentClaim == claimsGeneration else {
                routePending.subtract(addedPending)
                return
            }
        } catch {
            routePending.subtract(addedPending)
            throw error
        }
        vault = nextVault
        for accountID in checkedAccounts { urgentRouteChecks.remove(accountID) }
        for profile in changedProfiles {
            if nextVault.routes.contains(where: { $0.profileID == profile }) { hostedProfiles.insert(profile) }
            else { hostedProfiles.remove(profile) }
        }
        saveMarkers()
        if requestedAccounts == nil { routeCheckAt = Date().addingTimeInterval(30) }
    }

    private func applyPendingRoutes() async {
        // A call parked by "Move to device" (or being retrieved or taken over) is a call too, though not a live core call.
        guard let store, !routePending.isEmpty, store.state.liveCalls.isEmpty, !store.handoff.snapshot.holdsCall else { return }
        routingProblem = nil
        for profile in routePending.sorted(by: { $0.uuidString < $1.uuidString }) {
            guard store.state.liveCalls.isEmpty, !store.handoff.snapshot.holdsCall else { return }
            guard store.state.profiles.contains(where: { $0.id == profile }) else { routePending.remove(profile); continue }
            if isHosted(profile), !store.tlsAvailable { routingProblem = .tlsUnavailable; continue }
            if await store.refreshHostedConfiguration(profile) { routePending.remove(profile) }
            else { routingProblem = .unavailable }
        }
    }

    private func persist(_ vault: HostedVault) async throws {
        let text = String(decoding: try JSONEncoder().encode(vault), as: UTF8.self)
        let secrets = secrets
        do { try await Task.detached { try secrets.setPassword(text, for: Self.vaultKey) }.value }
        catch { throw HostedGatewayError.storage }
    }
    private func saveMarkers() { defaults.set(hostedProfiles.map(\.uuidString).sorted(), forKey: markerKey) }

    private func restart() {
        stop()
        guard !suspended, !storageFailed, (cryptography != nil || vault != nil), store != nil else { return }
        let currentGeneration = generation
        startHeartbeat(generation: currentGeneration)
        task = Task { @MainActor [weak self] in
            while !Task.isCancelled {
                guard let self, self.generation == currentGeneration, self.store != nil else { return }
                if let deadline = self.maintenanceNotBefore, self.clock.now < deadline {
                    let sleep = Task<Void, Never> { _ = try? await ContinuousClock().sleep(until: deadline) }
                    self.retrySleep = sleep; await sleep.value; self.retrySleep = nil
                    continue
                }
                let inputReadiness = self.readinessGeneration, inputClaims = self.claimsGeneration
                do {
                    try await self.ensureSession()
                    if self.claimedGeneration != self.claimsGeneration || Date() >= self.nextClaim { try await self.claimAccounts() }
                    if self.cryptography != nil && self.claimedGeneration != self.claimsGeneration { continue }
                    if Date() >= self.routeCheckAt { try await self.discoverRoutes() }
                    else {
                        let due = self.urgentRouteChecks.filter { Date().timeIntervalSince(self.lastRouteChecks[$0] ?? .distantPast) >= 2 }
                        if !due.isEmpty { try await self.discoverRoutes(only: due) }
                    }
                    if self.cryptography != nil && self.claimedGeneration != self.claimsGeneration { continue }
                    await self.applyPendingRoutes()
                    self.maintenanceProblem = nil; self.maintenanceNotBefore = nil
                    let sleep = Task<Void, Never> { _ = try? await Task.sleep(for: .milliseconds(200)) }
                    self.retrySleep = sleep; await sleep.value; self.retrySleep = nil
                } catch {
                    guard !Task.isCancelled, self.generation == currentGeneration else { return }
                    self.problem = (error as? HostedGatewayError) ?? .invalidResponse
                    if let seconds = self.problem?.retryAfterSeconds {
                        self.maintenanceNotBefore = self.clock.now.advanced(by: .seconds(seconds))
                        self.maintenanceProblem = self.problem
                        if self.vault == nil, var identity = self.identity {
                            identity.retryNotBefore = Date().addingTimeInterval(TimeInterval(seconds)).timeIntervalSince1970
                            self.busy = true
                            defer { self.busy = false }
                            do { try await self.persistIdentity(identity) }
                            catch is CancellationError { return }
                            catch { self.problem = .storage; return }
                        }
                        continue
                    }
                    if self.problem == .unauthorized || self.problem == .storage { self.clearAuthority(); return }
                    if inputReadiness != self.readinessGeneration || inputClaims != self.claimsGeneration { continue }
                    let sleep = Task<Void, Never> { _ = try? await Task.sleep(for: .seconds(3)) }
                    self.retrySleep = sleep
                    await sleep.value
                    guard self.generation == currentGeneration else { return }
                    self.retrySleep = nil
                }
            }
        }
    }

    private func sync(immediate: Bool = false) async throws {
        try await beginRealtimeRequest()
        defer { endRealtimeRequest() }
        try Task.checkCancellation()
        try checkRealtimeCooldown()
        guard let vault, let store else { return }
        let canAdvertise = (cryptography == nil || claimedGeneration == claimsGeneration) && store.state.network != .offline
        let enabled = Set(bindings.filter { route in
            canAdvertise && store.state.profiles.contains { $0.id == route.profileID && $0.settings.enabled }
        }.map(\.accountID)).sorted()
        let ready = Set(bindings.filter { route in
            guard canAdvertise, let profile = store.state.profiles.first(where: { $0.id == route.profileID }) else { return false }
            guard !routePending.contains(profile.id) else { return false }
            if isHosted(profile.id), vault.routes.first(where: { $0.profileID == profile.id })?.accountID != route.accountID { return false }
            return profile.settings.enabled && store.state.registration(of: profile)?.registration == .registered && store.state.network != .offline
        }.map(\.accountID)).sorted()
        // A newly allocated route is not a registered native route. The server uses this independent proof
        // of current routing mode to reject an older direct heartbeat while its route response is delayed.
        let gatewayReady = Set(bindings.filter { binding in
            ready.contains(binding.accountID) && !routePending.contains(binding.profileID) && isHosted(binding.profileID)
                && vault.routes.contains { $0.profileID == binding.profileID && $0.accountID == binding.accountID }
                && store.state.profiles.contains { profile in
                    profile.id == binding.profileID && profile.settings.enabled
                        && store.state.registration(of: profile)?.registration == .registered
                }
        }.map(\.accountID)).sorted()
        #if os(iOS)
        let kind = "mobile"
        #else
        let kind = "desktop"
        #endif
        var body: [String: Any] = ["kind": kind, "name": vault.deviceName, "enabled_accounts": enabled,
                                   "ready_accounts": ready, "wait_seconds": immediate || snapshot == nil ? 0 : 1]
        if let snapshot { body["after_revision"] = snapshot.revision }
        let generation = generation
        let claimsGeneration = claimsGeneration
        let readinessGeneration = readinessGeneration
        let started = clock.now
        let response = try await realtimeRequest(path: "/v1/realtime/sync", bearer: vault.session.bearer,
                                                 body: JSONSerialization.data(withJSONObject: body), gatewayReady: gatewayReady)
        try Task.checkCancellation()
        let next = try JSONDecoder().decode(HostedRealtimeSnapshot.self, from: response).validated()
        guard clock.now < started.advanced(by: .seconds(3)) else { throw HostedGatewayError.unavailable }
        guard generation == self.generation, claimsGeneration == self.claimsGeneration,
              readinessGeneration == self.readinessGeneration else { return }
        guard next.revision >= latestRevision else { return }
        for account in next.accounts {
            let previous = snapshot?.accounts.first { $0.accountID == account.accountID }
            if previous?.master?.installationID != account.master?.installationID,
               bindings.contains(where: { binding in
                   binding.accountID == account.accountID && !vault.routes.contains(where: { route in
                       route.profileID == binding.profileID && route.accountID == account.accountID
                   })
               }) {
                urgentRouteChecks.insert(account.accountID)
            }
        }
        publish(next, started: started)
        observeDirectRegistrationEpochs(next, vault: vault, store: store)
        // "Move to device" follows its own per-installation revision, only when the gateway sends one (zero extra requests
        // otherwise, and never on the global revision).
        handoffClient.observe(handoffRevision: next.handoffRevision, hostedAccounts: Array(Set(bindings.map(\.accountID))).sorted())
    }

    /// First observed epoch establishes a baseline; only a subsequent increase while this device is the direct master
    /// triggers a fresh REGISTER so single-contact PBXs restore this device's binding after a peer withdraws.
    private func observeDirectRegistrationEpochs(_ observation: HostedRealtimeSnapshot, vault: HostedVault, store: AppStore) {
        var nextEpochs: [String: Int64] = [:]
        var toRecover: [AccountID] = []
        let own = vault.session.installationID
        for account in observation.accounts {
            guard let epoch = account.directRegistrationEpoch else { continue }
            guard let binding = bindings.first(where: { $0.accountID == account.accountID }),
                  !isHosted(binding.profileID), !routePending.contains(binding.profileID) else { continue }
            nextEpochs[account.accountID] = epoch
            guard let previous = directEpochs[account.accountID], epoch > previous else { continue }
            guard account.master?.installationID == own else { continue }
            guard case .running = store.state.engine, store.state.network == .online,
                  store.state.liveCalls.isEmpty,
                  let profile = store.state.profiles.first(where: { $0.id == binding.profileID }),
                  profile.settings.enabled,
                  let engineID = profile.engineID,
                  store.state.registration(of: profile)?.registration != .inProgress else { continue }
            toRecover.append(engineID)
        }
        directEpochs = nextEpochs
        for engineID in toRecover {
            Task { @MainActor [weak store] in
                await store?.setRegistered(true, for: engineID)
            }
        }
    }
}
