@testable import DringgAppCore
import CryptoKit
import DringgKit
import Foundation
import Observation
import os
import Testing

private func require<T>(_ value: T?) throws -> T {
    guard let value else { throw HostedGatewayError.invalidResponse }; return value
}

private struct HostedFixtureCrypto: HostedInstallationCryptography {
    func makePrivateKey() throws -> Data { P256.Signing.PrivateKey().rawRepresentation }
    func publicKey(for privateKey: Data) throws -> Data { try P256.Signing.PrivateKey(rawRepresentation: privateKey).publicKey.derRepresentation }
    func sign(_ payload: Data, privateKey: Data) throws -> Data { try P256.Signing.PrivateKey(rawRepresentation: privateKey).signature(for: payload).derRepresentation }
    func sha256(_ data: Data) -> String { SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined() }
}

private final class BlockedProfileSecretStore: SecretStore, @unchecked Sendable {
    let backing = InMemorySecretStore()
    private let lock = NSLock()
    private let releaseGate = DispatchSemaphore(value: 0)
    private var armed: UUID?
    private var blocked = false
    func blockNextRead(_ id: UUID) { lock.lock(); armed = id; blocked = false; lock.unlock() }
    var isBlocked: Bool { lock.lock(); defer { lock.unlock() }; return blocked }
    func release() { releaseGate.signal() }
    func password(for id: UUID) throws -> String? {
        lock.lock()
        let shouldBlock = armed == id
        if shouldBlock { armed = nil; blocked = true }
        lock.unlock()
        if shouldBlock { releaseGate.wait() }
        return try backing.password(for: id)
    }
    func setPassword(_ value: String, for id: UUID) throws { try backing.setPassword(value, for: id) }
    func deletePassword(for id: UUID) throws { try backing.deletePassword(for: id) }
}

private final class BlockedEnrollmentSecretStore: SecretStore, @unchecked Sendable {
    let backing = InMemorySecretStore()
    private let lock = NSLock(), gate = DispatchSemaphore(value: 0)
    private let target: UUID
    private let proofOnly: Bool
    private var armed = true, blocked = false
    init(target: UUID, proofOnly: Bool = false) { self.target = target; self.proofOnly = proofOnly }
    var isBlocked: Bool { lock.lock(); defer { lock.unlock() }; return blocked }
    func release() { gate.signal() }
    func password(for id: UUID) throws -> String? { try backing.password(for: id) }
    func setPassword(_ value: String, for id: UUID) throws {
        let hasProof = !proofOnly || ((try? JSONSerialization.jsonObject(with: Data(value.utf8))) as? [String: Any])?["pending"] != nil
        lock.lock()
        let shouldBlock = armed && id == target && hasProof
        if shouldBlock { armed = false; blocked = true }
        lock.unlock()
        if shouldBlock { gate.wait() }
        try backing.setPassword(value, for: id)
    }
    func deletePassword(for id: UUID) throws { try backing.deletePassword(for: id) }
}

private actor HostedFixtureTransport: HostedGatewayTransport {
    let installation = "ins_" + String(repeating: "1", count: 32)
    let account = "acc_" + String(repeating: "2", count: 32)
    private var requests: [(String, Data?)] = []
    private var syncTimes: [Date] = []
    private var gatewayReadiness: [[String]] = []
    private var activeRealtime = 0
    private var maximumRealtime = 0
    private var leaseSeconds = 3
    private var syncDelayMilliseconds = 100
    private var syncJitter: [Int] = []
    private var routeDelayMilliseconds = 0
    private var failAfterNextSync = false
    private var syncCount = 0
    private var loseEnrollmentResponse: Bool
    private var claim: [String: String]?
    private let remoteMaster: Bool
    private var failSync: Bool
    private var hasHostedRoute: Bool
    private var challenge: [String: String] = [:]
    private var publicKey: P256.Signing.PublicKey?
    private var masterHere: Bool?
    private var revision = 9
    private var holdMasterRequest = false
    private var masterContinuation: CheckedContinuation<Void, Never>?
    private var masterFailure: HostedGatewayError?
    private var limits: [String: (Int, Int)] = [:]
    private var challengeLifetimes: [TimeInterval] = []
    private var beginCount = 0
    private var beginTimes: [Date] = []
    private var activeChallenge: (String, TimeInterval)?
    private var activeChallengeNonce: String?
    private var completedChallengeRetainedUntil: TimeInterval = 0
    private var holdClaims = false
    private var claimsContinuation: CheckedContinuation<Void, Never>?
    private var directEpoch: Int64? = nil
    private var providerStatusValue: String? = nil
    private var providerObservedAtValue: Int64? = nil
    init(failSync: Bool = false, loseEnrollmentResponse: Bool = false, remoteMaster: Bool = false, hasHostedRoute: Bool = false) {
        self.failSync = failSync; self.loseEnrollmentResponse = loseEnrollmentResponse; self.remoteMaster = remoteMaster
        self.hasHostedRoute = hasHostedRoute
    }
    func bodies(for path: String) -> [Data] { requests.filter { $0.0 == path }.compactMap(\.1) }
    func holdAccountClaims() { holdClaims = true }
    func accountClaimIsHeld() -> Bool { claimsContinuation != nil }
    func releaseAccountClaims() { holdClaims = false; claimsContinuation?.resume(); claimsContinuation = nil }
    func limitNext(_ path: String, seconds: Int, times: Int = 1) { limits[path] = (seconds, times) }
    func configureChallengeLifetimes(_ lifetimes: [TimeInterval]) { challengeLifetimes = lifetimes }
    func enrollmentBeginTimes() -> [Date] { beginTimes }
    func expireCompletedChallenge() {
        if let (id, _) = activeChallenge { activeChallenge = (id, Date().addingTimeInterval(-1).timeIntervalSince1970) }
    }
    func configureMasterRequest(hold: Bool = false, failure: HostedGatewayError? = nil) {
        holdMasterRequest = hold; masterFailure = failure
    }
    func releaseMasterRequest() { holdMasterRequest = false; masterContinuation?.resume(); masterContinuation = nil }
    func setSyncFailure(_ value: Bool) { failSync = value }
    func configureLease(_ seconds: Int, syncDelay: Int = 100, failAfterNext: Bool = false) {
        leaseSeconds = seconds; syncDelayMilliseconds = syncDelay; failAfterNextSync = failAfterNext
        revision += 1
    }
    func configureJitter(_ delays: [Int]) { syncJitter = delays }
    func delayRoute(_ milliseconds: Int) { routeDelayMilliseconds = milliseconds }
    func heartbeatTimes() -> [Date] { syncTimes }
    func realtimeConcurrency() -> Int { maximumRealtime }
    func gatewayReadinessHeaders() -> [[String]] { gatewayReadiness }
    func enableHostedRouteAndChooseAnotherMaster() { hasHostedRoute = true; masterHere = false; revision += 1 }
    func setDirectEpoch(_ value: Int64?) { directEpoch = value; revision += 1 }
    func setProviderStatus(_ status: String?, observedAt: Int64?) {
        providerStatusValue = status; providerObservedAtValue = observedAt; revision += 1
    }
    private func observation() throws -> Data {
        let local = masterHere ?? !remoteMaster
        let masterID = local ? installation : "ins_" + String(repeating: "9", count: 32)
        var accountDict: [String: Any] = ["account_id": account, "label": "Office", "master": ["installation_id": masterID, "name": "Desk", "kind": "desktop"]]
        if let directEpoch { accountDict["direct_registration_epoch"] = directEpoch }
        if let providerStatusValue {
            accountDict["provider_status"] = providerStatusValue
            accountDict["observed_at"] = providerObservedAtValue ?? NSNull()
        }
        let accounts: [[String: Any]] = claim == nil ? [] : [accountDict]
        return try JSONSerialization.data(withJSONObject: ["revision": revision, "lease_seconds": leaseSeconds, "accounts": accounts,
            "devices": [["installation_id": masterID, "name": "Desk", "kind": "desktop", "online": true]]])
    }
    func request(method: String, path: String, bearer: String?, body: Data?, realtimeGatewayReady: [String]) async throws -> Data {
        if path == "/v1/realtime/sync" { gatewayReadiness.append(realtimeGatewayReady) }
        return try await request(method: method, path: path, bearer: bearer, body: body)
    }
    func request(method: String, path: String, bearer: String?, body: Data?) async throws -> Data {
        requests.append((path, body))
        if let (seconds, remaining) = limits[path], remaining > 0 {
            limits[path] = (seconds, remaining - 1)
            throw HostedGatewayError.rateLimited(retryAfter: seconds)
        }
        let realtime = path == "/v1/realtime/sync" || path == "/v1/realtime/master"
        if realtime { activeRealtime += 1; maximumRealtime = max(maximumRealtime, activeRealtime) }
        defer { if realtime { activeRealtime -= 1 } }
        switch path {
        case "/v1/enrollment/begin":
            beginTimes.append(Date())
            if requests.filter({ $0.0 == path }).count > 5 { throw HostedGatewayError.rateLimited(retryAfter: 600) }
            let request = try require(try JSONSerialization.jsonObject(with: require(body)) as? [String: String])
            let der = try require(Self.decode(request["public_key"]))
            publicKey = try P256.Signing.PublicKey(derRepresentation: der)
            challenge = request
            // Also tolerates a server retaining completed retries beyond the original challenge TTL.
            if let (id, expires) = activeChallenge, activeChallengeNonce == request["client_nonce"],
               max(expires, completedChallengeRetainedUntil) > Date().timeIntervalSince1970 {
                return try JSONSerialization.data(withJSONObject: ["challenge_id": id,
                    "nonce": (String(repeating: "b", count: 42) + "A"), "expires_at": expires])
            }
            beginCount += 1
            let lifetime = challengeLifetimes.isEmpty ? 120 : challengeLifetimes.removeFirst()
            let id = "dge_" + String(repeating: beginCount == 1 ? "a" : "e", count: 32)
            let expires = Date().addingTimeInterval(lifetime).timeIntervalSince1970
            activeChallenge = (id, expires)
            activeChallengeNonce = request["client_nonce"]; completedChallengeRetainedUntil = 0
            return try JSONSerialization.data(withJSONObject: ["challenge_id": id,
                "nonce": (String(repeating: "b", count: 42) + "A"), "expires_at": expires])
        case "/v1/enrollment/complete":
            let request = try require(try JSONSerialization.jsonObject(with: require(body)) as? [String: String])
            let signature = try P256.Signing.ECDSASignature(derRepresentation: require(Self.decode(request["signature"])))
            let key = try require(publicKey)
            let fingerprint = HostedFixtureCrypto().sha256(key.derRepresentation)
            let payload = "DRINGGPHONE-DEVICE-ENROLLMENT-V1\nhttps://phone.dringg.com\n\(try require(request["challenge_id"]))\n\((String(repeating: "b", count: 42) + "A"))\n\(fingerprint)\n\(try require(challenge["client_nonce"]))\n\(try require(challenge["bearer_hash"]))\n"
            #expect(key.isValidSignature(signature, for: Data(payload.utf8)))
            completedChallengeRetainedUntil = Date().addingTimeInterval(300).timeIntervalSince1970
            if loseEnrollmentResponse { loseEnrollmentResponse = false; throw HostedGatewayError.unavailable }
            return try JSONSerialization.data(withJSONObject: ["installation_id": installation, "tenant_id": "ten_" + String(repeating: "3", count: 32)])
        case "/v1/presence/accounts":
            if holdClaims { await withCheckedContinuation { claimsContinuation = $0 } }
            #expect(bearer?.hasPrefix("dpi_") == true)
            let request = try require(try JSONSerialization.jsonObject(with: require(body)) as? [String: [[String: String]]])
            let claims = try require(request["accounts"])
            claim = claims.first
            return try JSONSerialization.data(withJSONObject: ["accounts": claims.map { ["id": account,
                "client_account_id": $0["client_account_id"]!, "label": $0["label"]!, "mode": "direct"] }])
        case "/v1/realtime/sync":
            syncCount += 1; syncTimes.append(Date())
            let shouldFail = failSync && syncCount > 1
            let result = try observation()
            if failAfterNextSync { failSync = true; failAfterNextSync = false }
            let sync = try require(try JSONSerialization.jsonObject(with: require(body)) as? [String: Any])
            if syncCount > 1 && (sync["wait_seconds"] as? Int ?? 0) > 0 {
                let delay = syncJitter.isEmpty ? syncDelayMilliseconds : syncJitter.removeFirst()
                try await Task.sleep(for: .milliseconds(delay))
            }
            if shouldFail { throw HostedGatewayError.unavailable }
            return result
        case "/v1/realtime/master":
            let request = try require(try JSONSerialization.jsonObject(with: require(body)) as? [String: String])
            #expect(request["account_id"] == account)
            if holdMasterRequest { await withCheckedContinuation { masterContinuation = $0 } }
            if let masterFailure { throw masterFailure }
            masterHere = request["mode"] == "this_device" ? true : nil
            revision += 1
            return try observation()
        case "/v1/presence/route":
            if routeDelayMilliseconds > 0 { try await Task.sleep(for: .milliseconds(routeDelayMilliseconds)) }
            guard hasHostedRoute else { throw HostedGatewayError.notHosted }
            return try JSONSerialization.data(withJSONObject: ["id": account, "revision": 1, "status": "registered",
                "gateway": ["host": "phone.dringg.com", "port": 5061, "transport": "tls", "srtp": "mandatory",
                            "username": "dgp_" + String(repeating: "4", count: 32), "password": String(repeating: "g", count: 43)]])
        default: throw HostedGatewayError.invalidResponse
        }
    }
    private static func decode(_ value: String?) -> Data? {
        guard var value else { return nil }
        value = value.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        value += String(repeating: "=", count: (4 - value.count % 4) % 4)
        return Data(base64Encoded: value)
    }
}

@Suite @MainActor
struct HostedGatewayTests {
    private func defaults() -> UserDefaults { UserDefaults(suiteName: "HostedGatewayTests.\(UUID())")! }
    private func wait(seconds: Double = 3, _ condition: @MainActor () async -> Bool) async throws {
        for _ in 0..<Int(seconds * 500) {
            if await condition() { return }
            try await Task.sleep(for: .milliseconds(2))
        }
        Issue.record("Hosted fixture did not reach expected state")
    }
    private func makeStore(api: HostedFixtureTransport, secrets: InMemorySecretStore, fake: FakeEngine, prefs: UserDefaults? = nil) -> AppStore {
        AppStore(factory: { fake }, secrets: secrets, hostedTransport: api, hostedDefaults: prefs ?? defaults(),
                 hostedCryptography: HostedFixtureCrypto(), hostedDeviceName: "Desk")
    }

    @Test func initialMasterNoticeObservesAuthorityAfterClaimsWithoutAnotherNativeEvent() async throws {
        let api = HostedFixtureTransport(), secrets = InMemorySecretStore(), fake = FakeEngine()
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        await api.holdAccountClaims()
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { await api.accountClaimIsHeld() }
        store.apply(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        let changed = OSAllocatedUnfairLock(initialState: false)
        let initial = withObservationTracking {
            store.hostedGateway.masterNotice(for: settings.id)
        } onChange: { changed.withLock { $0 = true } }
        #expect(initial.destination == .unknown)
        await api.releaseAccountClaims()
        try await wait { store.hostedGateway.snapshot != nil }
        #expect(store.hostedGateway.masterNotice(for: settings.id).isThisDevice)
        #expect(changed.withLock { $0 }, "the first authority publication must invalidate the initially unknown main-view subscriber")
        await store.shutdown()
    }

    private func preferenceRig(api: HostedFixtureTransport = HostedFixtureTransport(remoteMaster: true)) async throws -> (AppStore, FakeEngine, StoredAccount) {
        let secrets = InMemorySecretStore(), fake = FakeEngine()
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { store.hostedGateway.snapshot != nil }
        store.apply(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait { store.hostedGateway.masterNotice(for: settings.id).canReceiveHere }
        return (store, fake, settings)
    }

    @Test func mainNoticeChangesOnlyAfterMasterAuthorityAndSupportsAutomaticReset() async throws {
        let api = HostedFixtureTransport(remoteMaster: true)
        let (store, fake, settings) = try await preferenceRig(api: api)
        await api.configureMasterRequest(hold: true)
        let before = fake.calls
        store.apply(.callState(callID: CallID(rawValue: 60), accountID: AccountID(rawValue: 1), state: .active,
                               direction: .outgoing, remoteURI: "sip:fixture@example.invalid", sipStatus: 200, reason: "OK"))
        let request = Task { await store.hostedGateway.setMasterPreference(.thisDevice, for: settings.id) }
        try await wait { store.hostedGateway.masterNotice(for: settings.id).pending }
        let pending = store.hostedGateway.masterNotice(for: settings.id)
        #expect(!pending.isThisDevice)
        #expect(!pending.canReceiveHere && !pending.canUseAutomatic)
        await api.releaseMasterRequest(); await request.value
        #expect(store.hostedGateway.masterNotice(for: settings.id).isThisDevice)
        #expect(!store.hostedGateway.masterNotice(for: settings.id).pending)
        #expect(store.state.calls[CallID(rawValue: 60)]?.state == .active)
        #expect(fake.calls == before, "changing the master never invokes native call/account control")
        await store.hostedGateway.setMasterPreference(.automatic, for: settings.id)
        #expect(!store.hostedGateway.masterNotice(for: settings.id).isThisDevice)
        let bodies = await api.bodies(for: "/v1/realtime/master")
        #expect(bodies.count == 2)
        #expect(String(decoding: bodies[0], as: UTF8.self).contains("this_device"))
        #expect(String(decoding: bodies[1], as: UTF8.self).contains("automatic"))
        #expect(!String(decoding: bodies[0], as: UTF8.self).contains("provider-secret"))
        await store.shutdown()
    }

    @Test func masterFailureLeavesKnownDestinationAndDisconnectedDeviceCannotTakeOver() async throws {
        let api = HostedFixtureTransport(remoteMaster: true)
        let (store, _, settings) = try await preferenceRig(api: api)
        await api.configureMasterRequest(failure: .unavailable)
        await store.hostedGateway.setMasterPreference(.thisDevice, for: settings.id)
        let failed = store.hostedGateway.masterNotice(for: settings.id)
        #expect(!failed.isThisDevice && failed.failure != nil && !failed.pending)
        let count = await api.bodies(for: "/v1/realtime/master").count
        store.setNetwork(.offline)
        #expect(store.hostedGateway.masterNotice(for: settings.id).destination == .unknown)
        #expect(!store.hostedGateway.masterNotice(for: settings.id).canReceiveHere)
        await store.hostedGateway.setMasterPreference(.thisDevice, for: settings.id)
        #expect(await api.bodies(for: "/v1/realtime/master").count == count)
        await store.shutdown()
    }

    @Test func olderHeldObservationCannotUndoAConfirmedMasterChange() async throws {
        let api = HostedFixtureTransport(remoteMaster: true)
        let (store, _, settings) = try await preferenceRig(api: api)
        try await wait { await api.bodies(for: "/v1/realtime/sync").count >= 3 }
        await store.hostedGateway.setMasterPreference(.thisDevice, for: settings.id)
        #expect(store.hostedGateway.masterNotice(for: settings.id).isThisDevice)
        try await Task.sleep(for: .milliseconds(140))
        #expect(store.hostedGateway.masterNotice(for: settings.id).isThisDevice)
        #expect((store.hostedGateway.snapshot?.revision ?? 0) >= 10)
        #expect(store.hostedGateway.problem != .invalidResponse)
        await store.shutdown()
    }

    @Test func nativeRegistrationPublishesWithinOneHeldPoll() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport()
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { await api.bodies(for: "/v1/realtime/sync").count >= 2 }
        let started = Date()
        store.apply(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait {
            guard let body = await api.bodies(for: "/v1/realtime/sync").last,
                  let decoded = try? JSONSerialization.jsonObject(with: body) as? [String: Any] else { return false }
            return decoded["ready_accounts"] as? [String] == [api.account]
        }
        #expect(Date().timeIntervalSince(started) < 0.5, "a 100 ms held-poll fixture must not wait for a maintenance timer")
        for body in await api.bodies(for: "/v1/realtime/sync") {
            let decoded = try require(try JSONSerialization.jsonObject(with: body) as? [String: Any])
            #expect((decoded["wait_seconds"] as? Int ?? 99) <= 1)
        }
        await store.shutdown()
    }

    @Test(arguments: [3, 15])
    func delayedReplyUsesRequestAgeAndExpiresWithoutAnotherModelEvent(_ wireLease: Int) async throws {
        let api = HostedFixtureTransport(remoteMaster: true)
        let (store, _, settings) = try await preferenceRig(api: api)
        // Capture a fresh response now, then deliver it 1.6s later. Future renewals fail.
        await api.configureLease(wireLease, syncDelay: 1_600, failAfterNext: true)
        try await wait { store.hostedGateway.snapshot?.revision == 10 }
        #expect(store.hostedGateway.shouldSuppressIncoming(for: settings.id))
        let received = Date()
        try await wait(seconds: 2) { store.hostedGateway.snapshot == nil }
        #expect(Date().timeIntervalSince(received) < 1.7,
                "a held reply cannot start a new three-second authority window on receipt")
        #expect(store.hostedGateway.masterNotice(for: settings.id).destination == .unknown)
        #expect(!store.hostedGateway.shouldSuppressIncoming(for: settings.id))
        await store.shutdown()
    }

    @Test func realisticHeartbeatJitterDoesNotFlapAndRealtimeCommandsNeverOverlap() async throws {
        let api = HostedFixtureTransport(remoteMaster: true)
        let (store, _, settings) = try await preferenceRig(api: api)
        await api.configureJitter([1_150, 850, 1_300, 900])
        let selection = Task { await store.hostedGateway.setMasterPreference(.thisDevice, for: settings.id) }
        for _ in 0..<45 {
            try await Task.sleep(for: .milliseconds(100))
            #expect(store.hostedGateway.masterNotice(for: settings.id).destination != .unknown)
        }
        await selection.value
        #expect(store.hostedGateway.masterNotice(for: settings.id).isThisDevice)
        #expect(await api.realtimeConcurrency() == 1)
        #expect(await api.gatewayReadinessHeaders().allSatisfy(\.isEmpty), "a directly registered SIP account never claims gateway REGISTER")
        await store.shutdown()
    }

    @Test func eightSecondRouteAcknowledgementDoesNotPauseUnchangedHeartbeat() async throws {
        let api = HostedFixtureTransport()
        await api.delayRoute(8_000)
        let (store, _, settings) = try await preferenceRig(api: api)
        for _ in 0..<80 {
            try await Task.sleep(for: .milliseconds(100))
            #expect(store.hostedGateway.masterNotice(for: settings.id).isThisDevice)
        }
        let times = await api.heartbeatTimes()
        #expect(times.count >= 8 && times.count <= 12)
        let gaps = zip(times, times.dropFirst()).map { $1.timeIntervalSince($0) }
        #expect((gaps.max() ?? 99) < 1.6)
        #expect(await api.realtimeConcurrency() == 1)
        for body in await api.bodies(for: "/v1/realtime/sync").dropFirst() {
            let decoded = try require(try JSONSerialization.jsonObject(with: body) as? [String: Any])
            #expect(decoded["ready_accounts"] as? [String] == [api.account])
        }
        await store.shutdown()
    }

    @Test func offlineSignalWithdrawsEligibilityWithoutWaitingForExpiry() async throws {
        let api = HostedFixtureTransport()
        let (store, _, settings) = try await preferenceRig(api: api)
        let started = Date()
        store.setNetwork(.offline)
        try await wait {
            guard let body = await api.bodies(for: "/v1/realtime/sync").last,
                  let decoded = try? JSONSerialization.jsonObject(with: body) as? [String: Any] else { return false }
            return decoded["enabled_accounts"] as? [String] == [] && decoded["ready_accounts"] as? [String] == []
        }
        #expect(Date().timeIntervalSince(started) < 0.5)
        #expect(store.hostedGateway.masterNotice(for: settings.id).destination == .unknown)
        await store.shutdown()
    }

    @Test func blockedNativeSecretReadDoesNotPauseHeartbeat() async throws {
        let secrets = BlockedProfileSecretStore(), fake = FakeEngine(), api = HostedFixtureTransport()
        fake.autoIncrement = true
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = AppStore(factory: { fake }, secrets: secrets, hostedTransport: api, hostedDefaults: defaults(),
                             hostedCryptography: HostedFixtureCrypto(), hostedDeviceName: "Desk")
        await store.start(); try await wait { store.hostedGateway.snapshot != nil }
        store.apply(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait { store.hostedGateway.masterNotice(for: settings.id).canReceiveHere }
        secrets.blockNextRead(settings.id)
        let refresh = Task { await store.refreshHostedConfiguration(settings.id) }
        defer { secrets.release() }
        try await wait { secrets.isBlocked }
        for _ in 0..<40 {
            try await Task.sleep(for: .milliseconds(100))
            #expect(store.hostedGateway.masterNotice(for: settings.id).isThisDevice)
        }
        let times = await api.heartbeatTimes()
        #expect(times.count >= 5)
        let gaps = zip(times, times.dropFirst()).map { $1.timeIntervalSince($0) }
        #expect((gaps.max() ?? 99) < 1.6)
        secrets.release(); #expect(await refresh.value)
        await store.shutdown()
    }

    @Test func delayedGeneratedRouteCannotAssertGatewayReadinessBeforeNativeRegistration() async throws {
        let api = HostedFixtureTransport(hasHostedRoute: true), secrets = InMemorySecretStore(), fake = FakeEngine()
        fake.autoIncrement = true
        await api.delayRoute(8_000)
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { store.hostedGateway.snapshot != nil }
        store.apply(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait(seconds: 10) { fake.addedConfigs.last?.domain == "phone.dringg.com:5061" }
        #expect(await api.gatewayReadinessHeaders().allSatisfy(\.isEmpty),
                "even an eight-second successful allocation cannot turn old direct REGISTER into gateway readiness")
        store.apply(.registration(accountID: AccountID(rawValue: 2), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait { await api.gatewayReadinessHeaders().last == [api.account] }
        #expect(await api.realtimeConcurrency() == 1)
        await store.shutdown()
    }

    @Test func registrationRecoveryInterruptsRetryBackoff() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport(failSync: true)
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { store.hostedGateway.problem == .unavailable }
        await api.setSyncFailure(false)
        let started = Date()
        store.apply(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait { store.hostedGateway.masterNotice(for: settings.id).canReceiveHere }
        #expect(Date().timeIntervalSince(started) < 0.5, "a native readiness change wakes the retry immediately")
        await store.shutdown()
    }

    @Test func changedAuthoritativeMasterTriggersPromptExistingGatewayDiscovery() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport()
        fake.autoIncrement = true
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { store.hostedGateway.snapshot != nil }
        await api.enableHostedRouteAndChooseAnotherMaster()
        let started = Date()
        try await wait(seconds: 4) { fake.addedConfigs.last?.domain == "phone.dringg.com:5061" }
        #expect(Date().timeIntervalSince(started) < 3, "discovery follows the revision change, not the 30-second maintenance interval")
        #expect(await api.bodies(for: "/v1/presence/route").count <= 3, "signals are coalesced per account")
        await store.shutdown()
    }

    @Test func readinessChangedDuringARequestFailureDoesNotStartStaleBackoff() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport()
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { await api.bodies(for: "/v1/realtime/sync").count >= 2 }
        await api.setSyncFailure(true)
        try await wait { await api.bodies(for: "/v1/realtime/sync").count >= 3 }
        let started = Date()
        store.apply(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        await api.setSyncFailure(false)
        try await wait { store.hostedGateway.masterNotice(for: settings.id).canReceiveHere }
        #expect(Date().timeIntervalSince(started) < 0.5)
        await store.shutdown()
    }

    @Test(arguments: ["disable", "delete", "edit"])
    func automaticRouteRefreshCannotOverwriteAQueuedUserIntent(_ intent: String) async throws {
        let secrets = BlockedProfileSecretStore(), fake = FakeEngine()
        fake.autoIncrement = true
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = AppStore(factory: { fake }, secrets: secrets, hostedDefaults: defaults())
        await store.start()
        secrets.blockNextRead(settings.id)
        let refresh = Task { await store.refreshHostedConfiguration(settings.id) }
        try await wait { secrets.isBlocked }
        var completed = false
        let user = Task { @MainActor in
            let error: PresentableError?
            switch intent {
            case "disable": error = await store.setAccountEnabled(false, for: settings.id)
            case "delete": error = await store.deleteAccount(settings.id)
            default:
                var edited = settings; edited.username = "edited"
                error = await store.saveAccount(edited, password: nil)
            }
            #expect(error == nil)
            completed = true
        }
        try await Task.sleep(for: .milliseconds(20))
        #expect(!completed, "account mutations share the native route queue across Keychain awaits")
        let push = Task { await store.setPushParameters(PushParameters(provider: "apns", param: "fixture.app.voip", prid: "00"), for: settings.id) }
        try await Task.sleep(for: .milliseconds(10))
        secrets.release()
        #expect(await refresh.value)
        await user.value
        #expect(await push.value == nil, "automatic push refresh reads the newer user intent after acquiring the same gate")
        switch intent {
        case "disable":
            #expect(store.state.profiles.first?.settings.enabled == false)
            #expect(fake.calls.contains("setRegistered:2:false"))
        case "delete":
            #expect(store.state.profiles.isEmpty)
            #expect(try secrets.password(for: settings.id) == nil)
        default:
            #expect(store.state.profiles.first?.settings.username == "edited")
            #expect(fake.addedConfigs.last?.username == "edited")
        }
        await store.shutdown()
    }

    @Test func actualShutdownWithdrawsEligibilityAndBackgroundSuspensionDoesNot() async throws {
        let api = HostedFixtureTransport()
        let (store, _, _) = try await preferenceRig(api: api)
        store.hostedGateway.setSuspended(true)
        let before = await api.bodies(for: "/v1/realtime/sync")
        for body in before {
            let decoded = try require(try JSONSerialization.jsonObject(with: body) as? [String: Any])
            #expect(!(decoded["enabled_accounts"] as? [String] ?? []).isEmpty, "background suspension retains eligibility")
        }
        await store.shutdown()
        let after = await api.bodies(for: "/v1/realtime/sync")
        let last = try require(try JSONSerialization.jsonObject(with: require(after.last)) as? [String: Any])
        #expect(last["ready_accounts"] as? [String] == [])
        #expect(last["enabled_accounts"] as? [String] == [])
        #expect(last["wait_seconds"] as? Int == 0)
        try await Task.sleep(for: .milliseconds(130))
        #expect(await api.bodies(for: "/v1/realtime/sync").count == after.count, "an older task must never advertise after withdrawal")
    }

    @Test func automaticPresencePreservesProviderRoutingAndSecrets() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport()
        let original = StoredAccount(displayName: "My Office", username: "alice", domain: "SIP.Example.com.:5061", transport: .tls, hasPassword: true)
        fake.seedSaved([original.saved()]); try secrets.setPassword("original-provider-secret", for: original.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start()
        try await wait { store.hostedGateway.snapshot != nil }
        #expect(store.hostedGateway.connected)
        #expect(fake.addedConfigs.count == 1)
        #expect(fake.addedConfigs.last?.domain == original.domain)
        #expect(fake.addedConfigs.last?.password == "original-provider-secret")
        #expect(try secrets.password(for: original.id) == "original-provider-secret")
        #expect(!store.hostedGateway.isHosted(original.id))
        let claims = await api.bodies(for: "/v1/presence/accounts")
        let request = try require(try JSONSerialization.jsonObject(with: require(claims.first)) as? [String: [[String: String]]])
        let claim = try require(request["accounts"]?.first)
        #expect(claim["client_account_id"] == original.id.uuidString.lowercased())
        #expect(claim["proof"] == HostedFixtureCrypto().sha256(Data("DRINGGPHONE-ACCOUNT-V1\n15:sip.example.com5:alice5:alice24:original-provider-secret".utf8)))
        #expect(!String(decoding: claims[0], as: UTF8.self).contains("original-provider-secret"))
        #expect(store.hostedGateway.masterText(for: original.id)?.contains("this device") == true)
        let saved = try require(secrets.password(for: HostedGatewayModel.vaultKey))
        let vault = try JSONDecoder().decode(HostedVault.self, from: Data(saved.utf8))
        #expect(vault.routes.isEmpty)
        #expect(vault.presence?.first?.profileID == original.id)
        #expect(String(reflecting: vault) == "HostedVault(<redacted>)")
        await store.shutdown()
    }

    @Test func missingVaultKeepsLegacyHostedProfileFailClosed() async throws {
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", transport: .udp), prefs = defaults()
        prefs.set([settings.id.uuidString], forKey: AppIdentity.current.defaultsKey("hostedGatewayProfiles"))
        let fake = FakeEngine(); fake.seedSaved([settings.saved()])
        let store = AppStore(factory: { fake }, secrets: InMemorySecretStore(), hostedTransport: HostedFixtureTransport(), hostedDefaults: prefs)
        await store.start()
        #expect(fake.addedConfigs.first?.domain == "phone.dringg.com:5061")
        #expect(fake.addedConfigs.first?.username == "unavailable")
        #expect(fake.addedConfigs.first?.registerOnAdd == false)
        #expect(fake.addedConfigs.first?.password == nil)
        await store.shutdown()
    }

    @Test func matchingHostedAccountAdoptsGeneratedRouteOnlyAfterWithdrawingReadiness() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport(hasHostedRoute: true)
        fake.autoIncrement = true
        let original = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([original.saved()]); try secrets.setPassword("provider-secret", for: original.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start()
        try await wait { fake.addedConfigs.last?.domain == "phone.dringg.com:5061" && store.hostedGateway.snapshot != nil }
        #expect(store.hostedGateway.isHosted(original.id))
        #expect(fake.calls.contains("removeAccountIfIdle:1"))
        #expect(!fake.calls.contains("removeAccount:1"))
        #expect(fake.savedRows.first?.domain == original.domain)
        #expect(try secrets.password(for: original.id) == "provider-secret")
        #expect(fake.addedConfigs.last?.password == String(repeating: "g", count: 43))
        #expect(fake.addedConfigs.last?.transport == .tls)
        #expect(fake.addedConfigs.last?.srtp == .mandatory)
        let bodies = await api.bodies(for: "/v1/realtime/sync")
        #expect(!bodies.isEmpty)
        for body in bodies {
            let decoded = try require(try JSONSerialization.jsonObject(with: body) as? [String: Any])
            #expect(decoded["ready_accounts"] as? [String] == [], "a route allocation is not SIP registration")
        }
        store.apply(.registration(accountID: AccountID(rawValue: 2), state: .registered, sipStatus: 200, reason: "OK"))
        store.hostedGateway.setSuspended(true); store.hostedGateway.setSuspended(false)
        try await wait { await api.bodies(for: "/v1/realtime/sync").count > bodies.count }
        let registered = try require(try JSONSerialization.jsonObject(with: require(await api.bodies(for: "/v1/realtime/sync").last)) as? [String: Any])
        #expect(registered["ready_accounts"] as? [String] == [api.account])
        #expect(await api.gatewayReadinessHeaders().last == [api.account], "only the accepted generated route's native REGISTER can assert gateway readiness")
        var edited = original; edited.username = "bob"
        #expect(store.engineConfiguration(edited, password: "provider-secret").domain == original.domain)
        #expect(store.engineConfiguration(edited, password: "provider-secret").username == "bob")
        #expect(store.engineConfiguration(original, password: "new-provider-password").password == "new-provider-password")
        await store.shutdown()
    }

    @Test func automaticGatewayRouteWaitsForExistingCallToEnd() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport(hasHostedRoute: true)
        fake.autoIncrement = true
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        fake.eventsBeforeReturn = [.callState(callID: CallID(rawValue: 50), accountID: AccountID(rawValue: 1), state: .active,
                                              direction: .outgoing, remoteURI: "sip:callee@example.com", sipStatus: 200, reason: "OK")]
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { store.hostedGateway.isHosted(settings.id) && store.hostedGateway.snapshot != nil }
        #expect(fake.addedConfigs.count == 1)
        #expect(!fake.calls.contains(where: { $0.hasPrefix("removeAccount") }))
        #expect(store.state.calls[CallID(rawValue: 50)]?.state == .active)
        fake.eventsBeforeReturn = []
        store.apply(.callState(callID: CallID(rawValue: 50), accountID: AccountID(rawValue: 1), state: .ended,
                               direction: .outgoing, remoteURI: "sip:callee@example.com", sipStatus: 200, reason: "OK"))
        store.hostedGateway.setSuspended(true); store.hostedGateway.setSuspended(false)
        try await wait { fake.addedConfigs.count == 2 }
        #expect(fake.calls.contains("removeAccountIfIdle:1"))
        #expect(fake.addedConfigs.last?.domain == "phone.dringg.com:5061")
        await store.shutdown()
    }

    @Test func readinessFollowsActualRegistrationAndExplicitOff() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport()
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { store.hostedGateway.snapshot != nil }
        let first = try require(await api.bodies(for: "/v1/realtime/sync").first)
        let body = try require(try JSONSerialization.jsonObject(with: first) as? [String: Any])
        #expect(body["ready_accounts"] as? [String] == [])
        #expect(body["enabled_accounts"] as? [String] == [api.account])
        store.hostedGateway.setSuspended(true)
        store.apply(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        store.hostedGateway.setSuspended(false)
        try await wait { await api.bodies(for: "/v1/realtime/sync").count >= 2 }
        let registered = try require(try JSONSerialization.jsonObject(with: require(await api.bodies(for: "/v1/realtime/sync").last)) as? [String: Any])
        #expect(registered["ready_accounts"] as? [String] == [api.account])
        #expect(await store.setAccountEnabled(false, for: settings.id) == nil)
        store.hostedGateway.setSuspended(true); store.hostedGateway.setSuspended(false)
        try await wait { await api.bodies(for: "/v1/realtime/sync").count >= 3 }
        let disabled = try require(try JSONSerialization.jsonObject(with: require(await api.bodies(for: "/v1/realtime/sync").last)) as? [String: Any])
        #expect(disabled["enabled_accounts"] as? [String] == [])
        #expect(disabled["ready_accounts"] as? [String] == [])
        await store.shutdown()
    }

    @Test func legacyImportedRouteWithoutOriginalPasswordIsNeverSilentlyRevoked() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport()
        let settings = StoredAccount(username: "alice", domain: "sip.example.com")
        fake.seedSaved([settings.saved()])
        let session = HostedSession(installationID: "ins_" + String(repeating: "1", count: 32),
                                    tenantID: "ten_" + String(repeating: "3", count: 32), bearer: "dpi_" + String(repeating: "a", count: 43))
        let route = HostedRoute(accountID: "acc_" + String(repeating: "2", count: 32), profileID: settings.id,
                                username: "dgp_" + String(repeating: "4", count: 32), password: String(repeating: "g", count: 43))
        let vault = HostedVault(session: session, routes: [route], deviceName: "Desk")
        try secrets.setPassword(String(decoding: JSONEncoder().encode(vault), as: UTF8.self), for: HostedGatewayModel.vaultKey)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { store.hostedGateway.problem == .storage }
        #expect(await api.bodies(for: "/v1/presence/accounts").isEmpty)
        #expect(store.hostedGateway.snapshot == nil)
        #expect(fake.addedConfigs.last?.domain == "phone.dringg.com:5061")
        let restored = try JSONDecoder().decode(HostedVault.self, from: Data(require(secrets.password(for: HostedGatewayModel.vaultKey)).utf8))
        #expect(restored.routes.first?.username == route.username)
        #expect(restored.routes.first?.accountID == route.accountID)
        await store.shutdown()
    }

    @Test func failedRealtimeDiscardsMaster() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport(failSync: true)
        let settings = StoredAccount(username: "alice", domain: "sip.example.com")
        fake.seedSaved([settings.saved()]); try secrets.setPassword("secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait(seconds: 4) { store.hostedGateway.snapshot == nil && store.hostedGateway.problem == .unavailable }
        #expect(store.hostedGateway.snapshot == nil)
        #expect(!store.hostedGateway.shouldSuppressIncoming(for: settings.id))
        await store.shutdown()
    }

    @Test func lostEnrollmentResponseReusesPersistedPrivateIdentity() async throws {
        let api = HostedFixtureTransport(loseEnrollmentResponse: true), secrets = InMemorySecretStore(), prefs = defaults()
        let store = makeStore(api: api, secrets: secrets, fake: FakeEngine(), prefs: prefs)
        await store.start(); try await wait { store.hostedGateway.problem == .unavailable }
        let original = try require(secrets.password(for: HostedGatewayModel.identityKey))
        #expect(!store.hostedGateway.connected)
        await store.shutdown()
        let reopened = makeStore(api: api, secrets: secrets, fake: FakeEngine(), prefs: prefs)
        await reopened.start(); try await wait { reopened.hostedGateway.connected }
        #expect(try secrets.password(for: HostedGatewayModel.identityKey) == original)
        let bodies = await api.bodies(for: "/v1/enrollment/begin")
        #expect(bodies.count == 1)
        let first = try require(try JSONSerialization.jsonObject(with: bodies[0]) as? [String: String])
        #expect(first["public_key"] != nil && first["bearer_hash"] != nil)
        let completions = await api.bodies(for: "/v1/enrollment/complete")
        #expect(completions.count == 2)
        #expect(completions.first == completions.last, "lost success retries the exact persisted proof without another challenge")
        await reopened.shutdown()
    }

    @Test func enrollmentRateLimitSurvivesRelaunchAndReadinessWakeWithoutIdentityOrProofChurn() async throws {
        let api = HostedFixtureTransport(), secrets = InMemorySecretStore(), prefs = defaults()
        await api.limitNext("/v1/enrollment/complete", seconds: 2)
        let store = makeStore(api: api, secrets: secrets, fake: FakeEngine(), prefs: prefs)
        let started = ContinuousClock().now
        await store.start()
        try await wait { store.hostedGateway.problem == .rateLimited(retryAfter: 2) && !store.hostedGateway.busy }
        let original = try require(secrets.password(for: HostedGatewayModel.identityKey))
        let identity = try JSONDecoder().decode(HostedInstallationIdentity.self, from: Data(original.utf8))
        #expect(identity.pending != nil && identity.retryNotBefore != nil)
        #expect(!store.hostedGateway.connected)
        store.hostedGateway.accountsChanged(); store.hostedGateway.availabilityChanged()
        try await Task.sleep(for: .milliseconds(150))
        #expect(await api.bodies(for: "/v1/enrollment/complete").count == 1)
        await store.shutdown()
        let reopened = makeStore(api: api, secrets: secrets, fake: FakeEngine(), prefs: prefs)
        await reopened.start()
        reopened.hostedGateway.availabilityChanged()
        try await Task.sleep(for: .milliseconds(150))
        #expect(await api.bodies(for: "/v1/enrollment/begin").count == 1)
        #expect(await api.bodies(for: "/v1/enrollment/complete").count == 1)
        try await wait { reopened.hostedGateway.connected }
        #expect(started.duration(to: ContinuousClock().now) >= .seconds(2))
        #expect(try secrets.password(for: HostedGatewayModel.identityKey) == original)
        #expect(await api.bodies(for: "/v1/enrollment/begin").count == 1)
        let completions = await api.bodies(for: "/v1/enrollment/complete")
        #expect(completions.count == 2 && completions.first == completions.last)
        await reopened.shutdown()
    }

    @Test func routeRateLimitKeepsHealthyHeartbeatAndOriginalAuthorityFresh() async throws {
        let api = HostedFixtureTransport(), secrets = InMemorySecretStore(), fake = FakeEngine()
        await api.limitNext("/v1/presence/route", seconds: 4)
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start()
        try await wait { store.hostedGateway.problem == .rateLimited(retryAfter: 4) && store.hostedGateway.snapshot != nil }
        store.apply(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait { store.hostedGateway.masterNotice(for: settings.id).canReceiveHere }
        for _ in 0..<6 {
            try await Task.sleep(for: .milliseconds(500))
            #expect(store.hostedGateway.masterNotice(for: settings.id).destination != .unknown)
            #expect(store.hostedGateway.problem == .rateLimited(retryAfter: 4))
        }
        let times = await api.heartbeatTimes()
        #expect(times.count >= 4)
        #expect(zip(times, times.dropFirst()).allSatisfy { $1.timeIntervalSince($0) < 1.5 })
        #expect(await api.bodies(for: "/v1/presence/route").count == 1)
        #expect(await api.realtimeConcurrency() == 1)
        #expect(store.state.registration(of: try require(store.state.profiles.first))?.registration == .registered)
        await store.shutdown()
    }

    @Test func expiredRateLimitedChallengeIsReplacedWithoutReplacingInstallationIdentity() async throws {
        let api = HostedFixtureTransport(), secrets = InMemorySecretStore(), prefs = defaults()
        var identity = try HostedInstallationIdentity.make(cryptography: HostedFixtureCrypto())
        let originalKey = identity.privateKey, originalBearer = identity.bearer, originalNonce = identity.clientNonce
        identity.pending = HostedEnrollmentProof(challengeID: "dge_" + String(repeating: "f", count: 32),
            signature: String(repeating: "A", count: 90), expiresAt: Date().addingTimeInterval(-1).timeIntervalSince1970)
        identity.retryNotBefore = Date().addingTimeInterval(0.3).timeIntervalSince1970
        try secrets.setPassword(String(decoding: JSONEncoder().encode(identity), as: UTF8.self), for: HostedGatewayModel.identityKey)
        let store = makeStore(api: api, secrets: secrets, fake: FakeEngine(), prefs: prefs)
        await store.start()
        try await Task.sleep(for: .milliseconds(100))
        #expect(await api.bodies(for: "/v1/enrollment/begin").isEmpty)
        #expect(await api.bodies(for: "/v1/enrollment/complete").isEmpty)
        try await wait { store.hostedGateway.connected }
        let restored = try JSONDecoder().decode(HostedInstallationIdentity.self,
            from: Data(require(secrets.password(for: HostedGatewayModel.identityKey)).utf8))
        #expect(restored.privateKey == originalKey && restored.bearer == originalBearer)
        #expect(restored.clientNonce != originalNonce)
        #expect(restored.pending?.challengeID != identity.pending?.challengeID)
        #expect(await api.bodies(for: "/v1/enrollment/begin").count == 1)
        #expect(await api.bodies(for: "/v1/enrollment/complete").count == 1)
        await store.shutdown()
    }

    @Test func syncRateLimitHonorsCooldownButNeverExtendsThreeSecondAuthority() async throws {
        let api = HostedFixtureTransport()
        let (store, _, settings) = try await preferenceRig(api: api)
        await api.limitNext("/v1/realtime/sync", seconds: 4)
        try await wait(seconds: 2) { store.hostedGateway.problem?.retryAfterSeconds != nil }
        let attempts = await api.bodies(for: "/v1/realtime/sync").count
        store.hostedGateway.availabilityChanged()
        try await Task.sleep(for: .milliseconds(3_100))
        #expect(store.hostedGateway.masterNotice(for: settings.id).destination == .unknown)
        #expect(!store.hostedGateway.shouldSuppressIncoming(for: settings.id))
        #expect(store.hostedGateway.problem?.retryAfterSeconds != nil, "rate limiting must not become a false unreachable diagnosis on expiry")
        #expect(await api.bodies(for: "/v1/realtime/sync").count == attempts)
        try await wait { store.hostedGateway.masterNotice(for: settings.id).destination != .unknown }
        #expect(await api.bodies(for: "/v1/enrollment/begin").count == 1)
        #expect(await api.realtimeConcurrency() == 1)
        await store.shutdown()
    }

    @Test func suspensionDuringVaultSaveCannotPublishOrClaimFromCanceledEnrollment() async throws {
        let api = HostedFixtureTransport(), secrets = BlockedEnrollmentSecretStore(target: HostedGatewayModel.vaultKey)
        let store = AppStore(factory: { FakeEngine() }, secrets: secrets, hostedTransport: api,
            hostedDefaults: defaults(), hostedCryptography: HostedFixtureCrypto(), hostedDeviceName: "Desk")
        await store.start(); try await wait { secrets.isBlocked }
        store.hostedGateway.setSuspended(true)
        secrets.release()
        try await wait { !store.hostedGateway.busy }
        #expect(!store.hostedGateway.connected && store.hostedGateway.snapshot == nil)
        #expect(await api.bodies(for: "/v1/presence/accounts").isEmpty)
        store.hostedGateway.setSuspended(false)
        try await wait { store.hostedGateway.connected }
        #expect(await api.bodies(for: "/v1/enrollment/begin").count == 1)
        await store.shutdown()
    }

    @Test(arguments: [100, 1_100]) func challengeExpiringDuringKeychainProofSaveIsRefreshedBeforeCompletion(_ delay: Int) async throws {
        let api = HostedFixtureTransport(), secrets = BlockedEnrollmentSecretStore(target: HostedGatewayModel.identityKey, proofOnly: true)
        await api.configureChallengeLifetimes([1, 120])
        let store = AppStore(factory: { FakeEngine() }, secrets: secrets, hostedTransport: api,
            hostedDefaults: defaults(), hostedCryptography: HostedFixtureCrypto(), hostedDeviceName: "Desk")
        await store.start(); try await wait { secrets.isBlocked }
        try await Task.sleep(for: .milliseconds(delay))
        #expect(await api.bodies(for: "/v1/enrollment/complete").isEmpty)
        secrets.release()
        try await wait { store.hostedGateway.connected }
        let begins = await api.bodies(for: "/v1/enrollment/begin")
        #expect(begins.count == 2)
        let times = await api.enrollmentBeginTimes()
        #expect(times[1].timeIntervalSince(times[0]) >= 1, "do not create overlapping pending challenges while the previous proof is nearly expired")
        let first = try require(try JSONSerialization.jsonObject(with: begins[0]) as? [String: String])
        let second = try require(try JSONSerialization.jsonObject(with: begins[1]) as? [String: String])
        #expect(first["public_key"] == second["public_key"] && first["bearer_hash"] == second["bearer_hash"])
        #expect(first["client_nonce"] != second["client_nonce"], "only the abandoned challenge's nonce changes")
        let completions = await api.bodies(for: "/v1/enrollment/complete")
        #expect(completions.count == 1)
        let completion = try require(try JSONSerialization.jsonObject(with: completions[0]) as? [String: String])
        #expect(completion["challenge_id"] == "dge_" + String(repeating: "e", count: 32))
        await store.shutdown()
    }

    @Test func lostCompletionPastChallengeExpiryUsesNewNonceAndSamePrivateIdentity() async throws {
        let api = HostedFixtureTransport(loseEnrollmentResponse: true), secrets = InMemorySecretStore(), prefs = defaults()
        let store = makeStore(api: api, secrets: secrets, fake: FakeEngine(), prefs: prefs)
        await store.start(); try await wait { store.hostedGateway.problem == .unavailable }
        await store.shutdown()
        var identity = try JSONDecoder().decode(HostedInstallationIdentity.self,
            from: Data(require(secrets.password(for: HostedGatewayModel.identityKey)).utf8))
        let originalKey = identity.privateKey, originalBearer = identity.bearer, originalNonce = identity.clientNonce
        let proof = try require(identity.pending)
        // Advance the fixture's client/server challenge ages without a two-minute wall-clock delay.
        identity.pending = HostedEnrollmentProof(challengeID: proof.challengeID, signature: proof.signature,
            expiresAt: Date().addingTimeInterval(-1).timeIntervalSince1970)
        try secrets.setPassword(String(decoding: JSONEncoder().encode(identity), as: UTF8.self), for: HostedGatewayModel.identityKey)
        await api.expireCompletedChallenge()
        let reopened = makeStore(api: api, secrets: secrets, fake: FakeEngine(), prefs: prefs)
        await reopened.start(); try await wait { reopened.hostedGateway.connected }
        let restored = try JSONDecoder().decode(HostedInstallationIdentity.self,
            from: Data(require(secrets.password(for: HostedGatewayModel.identityKey)).utf8))
        #expect(restored.privateKey == originalKey && restored.bearer == originalBearer)
        #expect(restored.clientNonce != originalNonce)
        #expect(await api.bodies(for: "/v1/enrollment/begin").count == 2)
        #expect(await api.bodies(for: "/v1/enrollment/complete").count == 2)
        await reopened.shutdown()
    }

    @Test func otherMasterSuppressesOnlyNewIncomingForks() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport(remoteMaster: true)
        let settings = StoredAccount(username: "alice", domain: "sip.example.com")
        fake.seedSaved([settings.saved()]); try secrets.setPassword("secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { store.hostedGateway.snapshot != nil }
        let incoming = CallID(rawValue: 40)
        store.apply(.callState(callID: incoming, accountID: AccountID(rawValue: 1), state: .incoming, direction: .incoming, remoteURI: "sip:caller@example.com", sipStatus: 0, reason: ""))
        try await wait { fake.calls.contains("declineFork:40") }
        #expect(store.state.calls[incoming] == nil)
        #expect(!fake.calls.contains("hangUp:40"))
        store.apply(.callState(callID: incoming, accountID: AccountID(rawValue: 1), state: .ended, direction: .incoming, remoteURI: "sip:caller@example.com", sipStatus: 486, reason: "Busy Here"))
        #expect(store.state.missedCalls.isEmpty)
        let existing = CallID(rawValue: 41)
        store.apply(.callState(callID: existing, accountID: AccountID(rawValue: 1), state: .active, direction: .incoming, remoteURI: "sip:caller@example.com", sipStatus: 200, reason: "OK"))
        store.apply(.callState(callID: existing, accountID: AccountID(rawValue: 1), state: .incoming, direction: .incoming, remoteURI: "sip:caller@example.com", sipStatus: 0, reason: ""))
        #expect(!fake.calls.contains("declineFork:41"))
        await store.shutdown()
    }

    /// "Move to device", corrected behaviour 5: while a source handoff of the account is live, the provider's park ring-back
    /// (an ordinary incoming call) stays answerable even though another device is the elected master.
    @Test func aLiveMoveToDeviceKeepsTheParkRingBackAnswerable() async throws {
        let secrets = InMemorySecretStore(), fake = FakeEngine(), api = HostedFixtureTransport(remoteMaster: true)
        let settings = StoredAccount(username: "alice", domain: "sip.example.com")
        fake.seedSaved([settings.saved()]); try secrets.setPassword("secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start(); try await wait { store.hostedGateway.snapshot != nil }
        store.handoff.gateway = FakeHandoffGateway(links: [settings.id: hoHosted])
        #expect(store.handoff.saveSettings(HandoffSettingsForm(parkTemplate: "8{slot}", parkSlots: "701-720"), for: settings.id) == nil)
        let account = AccountID(rawValue: 1)
        store.apply(.callState(callID: CallID(rawValue: 1), accountID: account, state: .active, direction: .outgoing, remoteURI: "sip:bob@example.com", sipStatus: 200, reason: "OK"))
        _ = await store.handoff.begin(CallID(rawValue: 1), targets: [hoPeer])
        store.apply(.callTransfer(accountID: account, callID: CallID(rawValue: 1), state: .succeeded, sipStatus: 200, reason: "OK"))
        store.apply(.callState(callID: CallID(rawValue: 1), accountID: account, state: .ended, direction: .outgoing, remoteURI: "sip:bob@example.com", sipStatus: 200, reason: "OK"))
        await store.handoff.settle()
        #expect(store.handoff.liveSourceProfile == settings.id)
        #expect(store.hostedGateway.shouldSuppressIncoming(for: settings.id), "another device is master")
        store.apply(.callState(callID: CallID(rawValue: 40), accountID: account, state: .incoming, direction: .incoming, remoteURI: "sip:bob@example.com", sipStatus: 0, reason: ""))
        #expect(store.state.calls[CallID(rawValue: 40)]?.state == .incoming)
        #expect(!fake.calls.contains("declineFork:40"))
        await store.shutdown()
    }

    @Test func identityCanonicalizationAndFraming() throws {
        let vector = StoredAccount(username: "Alice", domain: "SIP.EXAMPLE.COM.:5061")
        #expect(try HostedAccountIdentity.proof(settings: vector, password: "sëcret", cryptography: HostedFixtureCrypto()) == "4b717a03faac0a89b3d5a4a828af8082818949ce08e0f0a9aa24ef36a798126d")
        #expect(try HostedAccountIdentity.canonicalHost("SIP.Example.COM.:5061") == "sip.example.com")
        #expect(try HostedAccountIdentity.canonicalHost("bücher.de:5060") == "xn--bcher-kva.de")
        #expect(try HostedAccountIdentity.canonicalHost("[2001:db8::1]:5061") == "2001:db8::1")
        let first = StoredAccount(username: "a", domain: "sip.example.com", authUsername: "bc")
        let second = StoredAccount(username: "ab", domain: "sip.example.com", authUsername: "c")
        #expect(try HostedAccountIdentity.proof(settings: first, password: "d", cryptography: HostedFixtureCrypto()) != HostedAccountIdentity.proof(settings: second, password: "d", cryptography: HostedFixtureCrypto()))
    }

    @Test(arguments: [
        ("[2001:0DB8:0:0:0:0:0:1]:5061", "2001:db8::1"),
        ("[0:0:0:0:0:0:0:0]", "::"),
        ("[2001:db8:0:1:0:0:0:0]", "2001:db8:0:1::"),
        ("[2001:0:0:1:0:0:1:1]", "2001::1:0:0:1:1"),
        ("[2001:db8:1:2:3:4:0:5]", "2001:db8:1:2:3:4:0:5"),
        ("[::ffff:192.0.2.128]", "::ffff:c000:280"),
        ("faß.de", "fass.de"), ("FAẞ.de", "fass.de"),
        ("ς.gr", "xn--4xa.gr"), ("a\u{200D}b.com", "ab.com"),
    ])
    func ipv6AndTransitionalIDNAHaveTheSameCanonicalFormEverywhere(_ raw: String, _ expected: String) throws {
        #expect(try HostedAccountIdentity.canonicalHost(raw) == expected)
    }

    @Test func accountProofMatchesExpandedIPv6AndIDNA2003ServerVectors() throws {
        for (domain, expected) in [
            ("[2001:0DB8:0:0:0:0:0:1]:5061", "f01ab41f3e00d29663b3b8e4ccad14e6f04ad29aedeb363acbbf52cd5d54b63d"),
            ("faß.de", "e4bf02dd659fc1736320506b9b47745230ee2546e62d48ec995942592749ebc3"),
            ("ς.gr", "52043e92de6b3c6f09b81f334b7e8d68a9ff8913c695358b34db9cd51aad70c2"),
            ("a\u{200D}b.com", "74c44e2fe87d16b592b9a145020348724243912b995ce460510758c4e04c22fd"),
        ] {
            let settings = StoredAccount(username: "Alice", domain: domain)
            #expect(try HostedAccountIdentity.proof(settings: settings, password: "sëcret", cryptography: HostedFixtureCrypto()) == expected)
        }
        for invalid in ["[1::2::3]", "[1:2:3:4:5:6:7:8:9]", "[::ffff:192.000.2.1]", "[fe80::1%en0]"] {
            #expect(throws: HostedGatewayError.rejected) { try HostedAccountIdentity.canonicalHost(invalid) }
        }
    }

    @Test func snapshotRejectsMasterOutsideDeviceList() throws {
        let invalid = Data("{\"revision\":1,\"lease_seconds\":15,\"accounts\":[{\"account_id\":\"acc_22222222222222222222222222222222\",\"label\":\"Office\",\"master\":{\"installation_id\":\"ins_11111111111111111111111111111111\",\"name\":\"Desk\",\"kind\":\"desktop\"}}],\"devices\":[]}".utf8)
        #expect(throws: HostedGatewayError.invalidResponse) { try JSONDecoder().decode(HostedRealtimeSnapshot.self, from: invalid).validated() }
    }

    @Test func snapshotDecodesNegotiatedEpochAndProviderStatus() throws {
        let valid = Data("""
            {"revision":2,"lease_seconds":3,"accounts":[
              {"account_id":"acc_22222222222222222222222222222222","label":"Office","master":null,
               "direct_registration_epoch":4,"provider_status":"failed","observed_at":1700000000}
            ],"devices":[]}
            """.utf8)
        let decoded = try JSONDecoder().decode(HostedRealtimeSnapshot.self, from: valid).validated()
        #expect(decoded.accounts.first?.directRegistrationEpoch == 4)
        #expect(decoded.accounts.first?.providerStatus == .failed)
        #expect(decoded.accounts.first?.observedAt == 1_700_000_000)

        let badEpoch = Data("""
            {"revision":2,"lease_seconds":3,"accounts":[
              {"account_id":"acc_22222222222222222222222222222222","label":"Office","master":null,
               "direct_registration_epoch":-1}
            ],"devices":[]}
            """.utf8)
        #expect(throws: HostedGatewayError.invalidResponse) { try JSONDecoder().decode(HostedRealtimeSnapshot.self, from: badEpoch).validated() }
    }

    @Test func directRegistrationEpochIncreaseTriggersRefreshOnMaster() async throws {
        let api = HostedFixtureTransport()
        await api.setDirectEpoch(0)
        let secrets = InMemorySecretStore(), fake = FakeEngine()
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start()
        store.apply(.registration(accountID: AccountID(rawValue: 1), state: .registered, sipStatus: 200, reason: "OK"))
        try await wait { store.hostedGateway.snapshot?.accounts.first?.directRegistrationEpoch == 0 }
        let baselineCalls = fake.calls.filter { $0.hasPrefix("setRegistered:") }.count
        #expect(baselineCalls == 0, "initial baseline epoch must not trigger recovery")

        await api.setDirectEpoch(1)
        try await wait { fake.calls.contains("setRegistered:1:true") }
        #expect(fake.calls.filter { $0 == "setRegistered:1:true" }.count == 1)
        await store.shutdown()
    }

    @Test func providerHealthDegradesOnFailureAndStaleness() async throws {
        let api = HostedFixtureTransport(hasHostedRoute: true)
        let now = Date(timeIntervalSince1970: 1_700_000_100)
        await api.setProviderStatus("registered", observedAt: 1_700_000_090)
        let secrets = InMemorySecretStore(), fake = FakeEngine()
        let settings = StoredAccount(username: "alice", domain: "sip.example.com", hasPassword: true)
        fake.seedSaved([settings.saved()]); try secrets.setPassword("provider-secret", for: settings.id)
        let store = makeStore(api: api, secrets: secrets, fake: fake)
        await store.start()
        try await wait { store.hostedGateway.isHosted(settings.id) && store.hostedGateway.snapshot?.accounts.first?.providerStatus == .registered }
        #expect(store.hostedGateway.providerHealth(for: settings.id, now: now) == .registered)
        #expect(store.hostedGateway.providerHealth(for: settings.id, now: now.addingTimeInterval(120)) == .stale)

        await api.setProviderStatus("failed", observedAt: 1_700_000_095)
        try await wait { store.hostedGateway.snapshot?.accounts.first?.providerStatus == .failed }
        #expect(store.hostedGateway.providerHealth(for: settings.id, now: now) == .failed)
        #expect(store.hostedGateway.providerHealth(for: settings.id, now: now).presentation?.color == DGColor.stateError)
        #expect(store.hostedGateway.providerHealth(for: settings.id, now: now).noticeText != nil)
        await store.shutdown()
    }
}
