package org.dringg.phone.push

import java.io.ByteArrayOutputStream
import java.net.URI
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import javax.net.ssl.HttpsURLConnection
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.handoff.HandoffAction
import org.dringg.app.core.handoff.HandoffFetch
import org.dringg.app.core.handoff.HandoffGatewayClient
import org.dringg.app.core.handoff.HandoffOffer
import org.dringg.app.core.handoff.HandoffPeer
import org.dringg.app.core.handoff.HandoffRecord
import org.dringg.app.core.handoff.HandoffReply
import org.dringg.app.core.handoff.HandoffStatus
import org.dringg.app.core.handoff.HandoffWire
import org.json.JSONObject
import org.json.JSONArray

/** Fixed HTTPS origin, platform TLS verification, no redirects/cookies/logging, bounded bytes and connection time. */
class HostedGatewayHttpClient internal constructor(apiUrl: String, private val gatewayDomain: String,
    private val openConnection: (URI) -> HttpsURLConnection) : HostedGatewayApi, HostedEnrollmentApi {
    constructor(apiUrl: String, gatewayDomain: String) : this(apiUrl, gatewayDomain,
        { uri -> uri.toURL().openConnection() as HttpsURLConnection })
    private val heldRealtime = AtomicReference<HttpsURLConnection?>()
    override fun pendingRealtimeWaitCancellation(): (() -> Unit)? = heldRealtime.get()?.let { connection ->
        { heldRealtime.compareAndSet(connection, null); connection.disconnect() }
    }
    private val origin = URI(apiUrl).also {
        require(it.scheme == "https" && !it.host.isNullOrEmpty() && it.userInfo == null && it.query == null &&
            it.fragment == null && it.path.orEmpty() in setOf("", "/") && it.port in setOf(-1, 443)) { "Invalid hosted gateway URL" }
    }.toString().removeSuffix("/")

    override fun realtimeSync(session: HostedGatewaySession, name: String, readyAccounts: Set<String>, afterRevision: Long?, enabledAccounts: Set<String>, gatewayReadyAccounts: Set<String>): HostedRealtimeSnapshot {
        if (readyAccounts.size > 3 || enabledAccounts.size > 3 || !enabledAccounts.containsAll(readyAccounts) || !readyAccounts.containsAll(gatewayReadyAccounts)) invalidResponse()
        val body = JSONObject().put("kind", "mobile").put("name", name)
            .put("ready_accounts", JSONArray(readyAccounts.sorted().map { it.checked("acc_[0-9a-f]{32}") }))
            .put("enabled_accounts", JSONArray(enabledAccounts.sorted().map { it.checked("acc_[0-9a-f]{32}") }))
            .put("wait_seconds", if (afterRevision == null) 0 else 1)
        afterRevision?.let { if (it < 0) invalidResponse(); body.put("after_revision", it) }
        return realtimeSnapshot(request("POST", "/v1/realtime/sync", session, body, heldObservation = afterRevision != null, realtimeRequest = true,
            gatewayReadyHeader = gatewayReadyAccounts.sorted().joinToString(",") { it.checked("acc_[0-9a-f]{32}") }), session)
    }

    override fun setMasterPreference(session: HostedGatewaySession, remoteId: String, receiveHere: Boolean): HostedRealtimeSnapshot =
        realtimeSnapshot(request("POST", "/v1/realtime/master", session,
            JSONObject().put("account_id", remoteId.checked("acc_[0-9a-f]{32}"))
                .put("mode", if (receiveHere) "this_device" else "automatic"), masterPreference = true, realtimeRequest = true), session)

    override fun existingAccountRoute(session: HostedGatewaySession, remoteId: String): HostedCreatedAccount = parse {
        val value = createdAccount(request("POST", "/v1/presence/route", session,
            JSONObject().put("account_id", remoteId.checked("acc_[0-9a-f]{32}"))))
        if (value.remoteId != remoteId) invalidResponse()
        value
    }

    private fun realtimeSnapshot(json: JSONObject, session: HostedGatewaySession): HostedRealtimeSnapshot = parse {
            // handoff_revision is optional: present only from a gateway that supports "Move to device" (asked for with
            // X-Dringg-Realtime-Handoff: 1); any other unknown key is still refused.
            val handoffRevision = if (json.has("handoff_revision")) when (val raw = json.get("handoff_revision")) {
                is Int -> raw.toLong().takeIf { it >= 0 } ?: invalidResponse()
                is Long -> raw.takeIf { it >= 0 } ?: invalidResponse()
                else -> invalidResponse()
            } else null
            requireKeys(json, setOf("revision", "lease_seconds", "accounts", "devices") + if (handoffRevision != null) setOf("handoff_revision") else emptySet())
            val revision = json.getLong("revision").takeIf { it >= 0 } ?: invalidResponse()
            val lease = json.getInt("lease_seconds").takeIf { it in 1..60 } ?: invalidResponse()
            fun kind(value: String): HostedDeviceKind = when (value) {
                "desktop" -> HostedDeviceKind.Desktop; "mobile" -> HostedDeviceKind.Mobile; else -> invalidResponse()
            }
            fun name(value: String): String = value.takeIf {
                it.isNotBlank() && it.codePointCount(0, it.length) <= 80 && it.none { c -> c.code < 32 || c.code == 127 }
            } ?: invalidResponse()
            val deviceJson = json.getJSONArray("devices")
            if (deviceJson.length() > 24) invalidResponse()
            val devices = (0 until deviceJson.length()).map { index ->
                val device = deviceJson.getJSONObject(index)
                requireKeys(device, setOf("installation_id", "name", "kind", "online"))
                if (device.get("online") !is Boolean) invalidResponse()
                HostedRealtimeDevice(device.getString("installation_id").checked("ins_[0-9a-f]{32}"),
                    name(device.getString("name")), kind(device.getString("kind")), device.getBoolean("online"))
            }
            if (devices.map { it.installationId }.toSet().size != devices.size || devices.none { it.installationId == session.installationId }) invalidResponse()
            val accountJson = json.getJSONArray("accounts")
            if (accountJson.length() > 3) invalidResponse()
            val accounts = (0 until accountJson.length()).map { index ->
                val account = accountJson.getJSONObject(index)
                val expectedKeys = mutableSetOf("account_id", "label", "master")
                val epoch = if (account.has("direct_registration_epoch")) {
                    expectedKeys.add("direct_registration_epoch")
                    // getLong also coerces strings/floats and can overflow; the wire contract permits integers only.
                    when (val raw = account.get("direct_registration_epoch")) {
                        is Int -> raw.toLong().takeIf { it >= 0 } ?: invalidResponse()
                        is Long -> raw.takeIf { it >= 0 } ?: invalidResponse()
                        else -> invalidResponse()
                    }
                } else null
                val providerStatus = if (account.has("provider_status")) {
                    expectedKeys.add("provider_status")
                    expectedKeys.add("observed_at")
                    when (account.getString("provider_status")) {
                        "pending" -> HostedProviderStatus.Pending
                        "registered" -> HostedProviderStatus.Registered
                        "failed" -> HostedProviderStatus.Failed
                        "disabled" -> HostedProviderStatus.Disabled
                        else -> invalidResponse()
                    }
                } else null
                val observedAt = if (providerStatus != null) {
                    if (!account.has("observed_at")) invalidResponse()
                    if (account.isNull("observed_at")) null else when (val raw = account.get("observed_at")) {
                        is Int -> timestamp(raw.toLong())
                        is Long -> timestamp(raw)
                        else -> invalidResponse()
                    }
                } else null
                requireKeys(account, expectedKeys)
                val master = if (account.isNull("master")) null else account.getJSONObject("master").let { device ->
                    requireKeys(device, setOf("installation_id", "name", "kind"))
                    val selected = HostedMasterDevice(device.getString("installation_id").checked("ins_[0-9a-f]{32}"),
                        name(device.getString("name")), kind(device.getString("kind")))
                    if (devices.none { it.installationId == selected.installationId && it.name == selected.name && it.kind == selected.kind }) invalidResponse()
                    selected
                }
                HostedRealtimeAccount(account.getString("account_id").checked("acc_[0-9a-f]{32}"), account.getString("label"), master, epoch, providerStatus, observedAt)
            }
            if (accounts.map { it.accountId }.toSet().size != accounts.size) invalidResponse()
            HostedRealtimeSnapshot(revision, lease, accounts, devices, handoffRevision)
    }

    override fun replacePresenceAccounts(session: HostedGatewaySession, accounts: List<HostedPresenceClaim>): List<HostedPresenceAccount> = parse {
        if (accounts.size > 3 || accounts.map { it.account }.toSet().size != accounts.size) invalidResponse()
        val claims = JSONArray(accounts.map { claim ->
            JSONObject().put("client_account_id", claim.account.toString()).put("label", claim.label)
                .put("proof", claim.proof.checked("[0-9a-f]{64}"))
        })
        val json = request("POST", "/v1/presence/accounts", session, JSONObject().put("accounts", claims))
        requireKeys(json, setOf("accounts"))
        val items = json.getJSONArray("accounts")
        if (items.length() != accounts.size) invalidResponse()
        val result = (0 until items.length()).map { index ->
            val item = items.getJSONObject(index)
            requireKeys(item, setOf("id", "client_account_id", "label", "mode"))
            val id = Uuid.parse(item.getString("client_account_id")) ?: invalidResponse()
            if (accounts.none { it.account == id }) invalidResponse()
            val mode = item.getString("mode")
            if (mode !in setOf("direct", "gateway")) invalidResponse()
            HostedPresenceAccount(item.getString("id").checked("acc_[0-9a-f]{32}"), id, item.getString("label"), mode == "gateway")
        }
        if (result.map { it.account }.toSet().size != result.size) invalidResponse()
        result
    }

    override fun createAccount(session: HostedGatewaySession, id: Uuid, label: String, provider: HostedProviderUpload): HostedCreatedAccount {
        val config = serverJson(provider.server).put("username", provider.username).put("password", provider.password)
            .put("domain", provider.domain).put("srtp", provider.srtp).put("registration_expiry", provider.registrationExpiry)
        provider.authUsername?.let { config.put("auth_username", it) }
        provider.outboundProxy?.let { config.put("outbound_proxy", serverJson(it)) }
        val body = JSONObject().put("client_account_id", id.toString()).put("label", label).put("provider", config)
        val json = request("POST", "/v1/accounts", session, body)
        return parse { createdAccount(json) }
    }

    private fun createdAccount(json: JSONObject): HostedCreatedAccount {
        val remoteId = json.getString("id").checked("acc_[0-9a-f]{32}")
        val revision = json.getInt("revision").takeIf { it > 0 } ?: invalidResponse()
        if (json.getString("status") !in setOf("pending", "registered", "failed", "disabled")) invalidResponse()
        val gateway = json.getJSONObject("gateway")
        requireKeys(gateway, setOf("host", "port", "transport", "srtp", "username", "password"))
        if (gateway.getString("transport") != "tls" || gateway.getString("srtp") != "mandatory") invalidResponse()
        val host = gateway.getString("host")
        val port = gateway.getInt("port")
        if (!"$host:$port".equals(gatewayDomain, ignoreCase = true)) invalidResponse()
        val username = gateway.getString("username").checked("dgp_[0-9a-f]{32}")
        val password = gateway.getString("password").checked("[A-Za-z0-9_-]{43}")
        return HostedCreatedAccount(remoteId, revision, GatewayRoute(username, gatewayDomain, password, remoteId = remoteId))
    }

    override fun beginEnrollment(request: HostedEnrollmentRequest): HostedEnrollmentChallenge {
        val publicKey = request.publicKey
        val clientNonce = request.clientNonce
        val bearerHash = request.bearerHash
        if (publicKey.length !in 80..256 || !publicKey.matches(Regex("[A-Za-z0-9_-]+")) ||
            !clientNonce.matches(Regex("[A-Za-z0-9_-]{43}")) || !bearerHash.matches(Regex("[0-9a-f]{64}"))) invalidResponse()
        val json = this.request("POST", "/v1/enrollment/begin", null, JSONObject().put("public_key", publicKey)
            .put("client_nonce", clientNonce).put("bearer_hash", bearerHash).put("installation_name", "Android"))
        return parse {
            requireKeys(json, setOf("challenge_id", "nonce", "expires_at"))
            HostedEnrollmentChallenge(json.getString("challenge_id").checked("dge_[0-9a-f]{32}"),
                json.getString("nonce").checked("[A-Za-z0-9_-]{43}"), timestamp(json.getLong("expires_at")))
        }
    }

    override fun completeEnrollment(challengeId: String, signature: String): HostedEnrollmentCompletion {
        challengeId.checked("dge_[0-9a-f]{32}")
        signature.checked("[A-Za-z0-9_-]{80,128}")
        val json = request("POST", "/v1/enrollment/complete", null, JSONObject().put("challenge_id", challengeId).put("signature", signature))
        return parse {
            requireKeys(json, setOf("installation_id", "tenant_id"))
            HostedEnrollmentCompletion(json.getString("installation_id").checked("ins_[0-9a-f]{32}"),
                json.getString("tenant_id").checked("ten_[0-9a-f]{32}"))
        }
    }

    override fun setAccountEnabled(session: HostedGatewaySession, remoteId: String, enabled: Boolean): HostedAccountStatus {
        remoteId.checked("acc_[0-9a-f]{32}")
        return status(request("PATCH", "/v1/accounts/$remoteId", session, JSONObject().put("desired_enabled", enabled)), remoteId)
    }

    override fun accountStatus(session: HostedGatewaySession, remoteId: String): HostedAccountStatus {
        remoteId.checked("acc_[0-9a-f]{32}")
        return status(request("GET", "/v1/accounts/$remoteId/status", session), remoteId)
    }

    private fun status(json: JSONObject, expectedId: String): HostedAccountStatus = parse {
        requireKeys(json, setOf("id", "revision", "desired_enabled", "provider_status", "observed_at", "configuration_ready"))
        if (json.getString("id") != expectedId || json.getInt("revision") <= 0 ||
            json.get("desired_enabled") !is Boolean || json.get("configuration_ready") !is Boolean) invalidResponse()
        val provider = when (json.getString("provider_status")) {
            "pending" -> HostedProviderStatus.Pending; "registered" -> HostedProviderStatus.Registered
            "failed" -> HostedProviderStatus.Failed; "disabled" -> HostedProviderStatus.Disabled
            else -> invalidResponse()
        }
        HostedAccountStatus(expectedId, json.getInt("revision"), json.getBoolean("desired_enabled"), provider,
            if (json.isNull("observed_at")) null else timestamp(json.getLong("observed_at")), json.getBoolean("configuration_ready"))
    }

    private fun requireKeys(json: JSONObject, expected: Set<String>) {
        if (json.keys().asSequence().toSet() != expected) invalidResponse()
    }
    private fun timestamp(value: Long): Long = value.takeIf { it in 0..4_102_444_800L } ?: invalidResponse()

    override fun deleteAccount(session: HostedGatewaySession, remoteId: String) {
        remoteId.checked("acc_[0-9a-f]{32}")
        request("DELETE", "/v1/accounts/$remoteId", session, allowNotFound = true)
    }

    override fun registerToken(session: HostedGatewaySession, token: String) {
        if (!PushRegistration.validToken(token)) throw HostedGatewayFailure(HostedGatewayProblem.Response)
        request("POST", "/v1/push/token", session, JSONObject().put("token", token), requiredStatus = 204)
    }

    override fun deleteToken(session: HostedGatewaySession) { request("DELETE", "/v1/push/token", session) }
    override fun revokeInstallation(session: HostedGatewaySession) { request("DELETE", "/v1/installation", session) }

    // ---- "Move to device" (/v1/handoff/peers|offer|list|claim|complete|release|decline|cancel) ----

    override fun handoffPeers(session: HostedGatewaySession, accountId: String): HandoffFetch<List<HandoffPeer>> {
        if (!HandoffWire.opaque(accountId, "acc_")) return HandoffFetch.failed()
        return fetch(handoffExchange(session, HandoffWire.PATH_PEERS, HandoffWire.peersBody(accountId)), HandoffWire::decodePeers)
    }

    override fun handoffList(session: HostedGatewaySession): HandoffFetch<List<HandoffRecord>> =
        fetch(handoffExchange(session, HandoffWire.PATH_LIST, HandoffWire.LIST_BODY), HandoffWire::decodeList)

    /** 2xx and a valid body: the value; 404: the gateway has no handoff endpoints; 429: Retry-After; else a failure. */
    private fun <T> fetch(answer: HandoffAnswer?, decode: (String) -> T?): HandoffFetch<T> = when {
        answer == null -> HandoffFetch.failed()
        answer.status == 404 -> HandoffFetch(null, unsupported = true)
        answer.status == 429 -> HandoffFetch(null, retryAfterMillis = answer.retryAfterMillis ?: 1_000)
        answer.status in 200..299 && answer.body != null -> HandoffFetch(decode(answer.body))
        else -> HandoffFetch.failed()
    }

    override fun handoffOffer(session: HostedGatewaySession, offer: HandoffOffer): HandoffReply {
        val body = HandoffWire.offerBody(offer) ?: return HandoffReply(HandoffStatus.Rejected)
        val answer = handoffExchange(session, HandoffWire.PATH_OFFER, body)
        return HandoffWire.offerReply(answer?.status, answer?.body)
    }

    override fun handoffAct(session: HostedGatewaySession, action: HandoffAction, handoffId: String): HandoffReply {
        if (!HandoffWire.validActRequest(handoffId)) return HandoffReply(HandoffStatus.Rejected)
        val answer = handoffExchange(session, HandoffWire.actionPath(action), HandoffWire.actBody(handoffId))
        return HandoffWire.actReply(action, handoffId, answer?.status, answer?.body)
    }

    /**
     * One handoff POST: (HTTP status, body of a 2xx answer) or null on a transport failure. Bounded to three seconds
     * (a claim and its one retry fit the gateway's claim window), no redirects, at most 64 KiB read. The body carries the
     * slot and the caller (offer, claim answer): it is never logged.
     */
    private class HandoffAnswer(val status: Int, val body: String?, val retryAfterMillis: Long?)

    private fun handoffExchange(session: HostedGatewaySession, path: String, body: String): HandoffAnswer? {
        val bearer = session.bearer.takeIf { it.matches(bearerRegex) } ?: return null
        val connection = try { openConnection(URI(origin + path)) } catch (_: Exception) { return null }
        val deadline = deadlines.schedule({ connection.disconnect() }, HandoffGatewayClient.REQUEST_TIMEOUT_MS, TimeUnit.MILLISECONDS)
        val bytes = body.encodeToByteArray()
        try {
            connection.instanceFollowRedirects = false
            connection.connectTimeout = 1_500
            connection.readTimeout = 2_500
            connection.useCaches = false
            connection.requestMethod = "POST"
            connection.setRequestProperty("Accept", "application/json")
            connection.setRequestProperty("Authorization", "Bearer $bearer")
            connection.doOutput = true
            connection.setRequestProperty("Content-Type", "application/json; charset=utf-8")
            connection.setFixedLengthStreamingMode(bytes.size)
            connection.outputStream.use { it.write(bytes) }
            val status = connection.responseCode
            if (status !in 200..299) {
                val retry = connection.getHeaderField("Retry-After")?.trim()?.toLongOrNull()?.takeIf { it in 1..3_600 }?.times(1_000)
                return HandoffAnswer(status, null, retry)
            }
            if (connection.contentLengthLong > 65_536) return HandoffAnswer(status, null, null)
            val output = ByteArrayOutputStream()
            connection.inputStream.use { input ->
                val buffer = ByteArray(4096)
                while (true) {
                    val count = input.read(buffer)
                    if (count < 0) break
                    if (output.size() + count > 65_536) return HandoffAnswer(status, null, null)
                    output.write(buffer, 0, count)
                }
            }
            return HandoffAnswer(status, output.toString("UTF-8"), null)
        } catch (_: Exception) {
            return null
        } finally {
            bytes.fill(0)
            deadline.cancel(false)
            connection.disconnect()
        }
    }

    private fun serverJson(server: HostedServer) = JSONObject().put("host", server.host).put("port", server.port).put("transport", server.transport)

    private fun request(method: String, path: String, session: HostedGatewaySession?, body: JSONObject? = null, allowNotFound: Boolean = false, requiredStatus: Int? = null, masterPreference: Boolean = false, heldObservation: Boolean = false, realtimeRequest: Boolean = false, gatewayReadyHeader: String? = null): JSONObject {
        val connection = openConnection(URI(origin + path))
        if (heldObservation) heldRealtime.set(connection)
        val deadline = deadlines.schedule({ connection.disconnect() }, if (realtimeRequest) 2_750 else 12_000, TimeUnit.MILLISECONDS)
        try {
            connection.instanceFollowRedirects = false
            connection.connectTimeout = if (realtimeRequest) 1_250 else 5_000
            connection.readTimeout = if (realtimeRequest) 1_750 else 5_000
            connection.useCaches = false
            connection.requestMethod = method
            connection.setRequestProperty("Accept", "application/json")
            if (realtimeRequest) {
                connection.setRequestProperty("X-Dringg-Realtime-Lease", "3")
                connection.setRequestProperty("X-Dringg-Realtime-Direct-Recovery", "1")
                connection.setRequestProperty("X-Dringg-Realtime-Provider-Status", "1")
            }
            // Ask a supporting gateway for handoff_revision (an older one ignores the header).
            if (path == "/v1/realtime/sync") connection.setRequestProperty("X-Dringg-Realtime-Handoff", "1")
            gatewayReadyHeader?.let { connection.setRequestProperty("X-Dringg-Realtime-Gateway-Ready", it) }
            session?.let { connection.setRequestProperty("Authorization", "Bearer ${it.bearer.checked("dpi_[A-Za-z0-9_-]{43}")}") }
            if (body != null) {
                val bytes = body.toString().encodeToByteArray()
                if (bytes.size > 32_768) throw HostedGatewayFailure(HostedGatewayProblem.UnsupportedSettings)
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json; charset=utf-8")
                connection.setFixedLengthStreamingMode(bytes.size)
                try { connection.outputStream.use { it.write(bytes) } } finally { bytes.fill(0) }
            }
            val status = connection.responseCode
            if (allowNotFound && status == 404) return JSONObject()
            if (status == 409 && masterPreference) {
                val error = runCatching {
                    connection.errorStream?.use { input ->
                        val bytes = ByteArray(1025)
                        var used = 0
                        while (used < bytes.size) {
                            val count = input.read(bytes, used, bytes.size - used)
                            if (count < 0) break
                            used += count
                        }
                        if (used > 1024) invalidResponse()
                        val json = JSONObject(String(bytes, 0, used, Charsets.UTF_8))
                        requireKeys(json, setOf("error"))
                        json.getString("error")
                    }
                }.getOrNull()
                throw HostedGatewayFailure(when (error) {
                    "device_not_ready" -> HostedGatewayProblem.DeviceNotReady
                    "gateway_route_required" -> HostedGatewayProblem.GatewayRouteRequired
                    else -> HostedGatewayProblem.Conflict
                })
            }
            if (status !in 200..299) throw HostedGatewayFailure(when (status) {
                401, 403 -> HostedGatewayProblem.Unauthorized
                409 -> HostedGatewayProblem.Conflict
                400, 404, 422 -> HostedGatewayProblem.Rejected
                else -> HostedGatewayProblem.Network
            })
            if (requiredStatus != null && status != requiredStatus) invalidResponse()
            val contentLength = connection.contentLengthLong
            if (contentLength > 65_536) invalidResponse()
            val output = ByteArrayOutputStream()
            connection.inputStream.use { input ->
                val buffer = ByteArray(4096)
                while (true) {
                    val count = input.read(buffer)
                    if (count < 0) break
                    if (output.size() + count > 65_536) invalidResponse()
                    output.write(buffer, 0, count)
                }
            }
            return if (output.size() == 0) JSONObject() else parse { JSONObject(output.toString("UTF-8")) }
        } catch (error: HostedGatewayFailure) {
            throw error
        } catch (_: Exception) {
            throw HostedGatewayFailure(HostedGatewayProblem.Network)
        } finally {
            if (heldObservation) heldRealtime.compareAndSet(connection, null)
            deadline.cancel(false)
            connection.disconnect()
        }
    }

    private fun String.checked(pattern: String): String =
        takeIf { matches(regexCache.computeIfAbsent(pattern, ::Regex)) } ?: invalidResponse()
    private inline fun <T> parse(block: () -> T): T = try { block() } catch (error: HostedGatewayFailure) { throw error }
        catch (_: Exception) { invalidResponse() }
    private fun invalidResponse(): Nothing = throw HostedGatewayFailure(HostedGatewayProblem.Response)

    companion object {
        private val regexCache = java.util.concurrent.ConcurrentHashMap<String, Regex>()
        private val bearerRegex = Regex("dpi_[A-Za-z0-9_-]{43}")
        private val deadlines = Executors.newSingleThreadScheduledExecutor { runnable ->
            Thread(runnable, "dringg-hosted-deadline").apply { isDaemon = true }
        }
    }
}
