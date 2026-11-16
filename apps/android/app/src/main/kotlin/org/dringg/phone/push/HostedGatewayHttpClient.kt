package org.dringg.phone.push

import java.io.ByteArrayOutputStream
import java.net.URI
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import javax.net.ssl.HttpsURLConnection
import org.dringg.app.core.domain.Uuid
import org.json.JSONObject

/** Fixed HTTPS origin, platform TLS verification, no redirects/cookies/logging, bounded bytes and connection time. */
class HostedGatewayHttpClient(apiUrl: String, private val gatewayDomain: String) : HostedGatewayApi, HostedEnrollmentApi {
    private val origin = URI(apiUrl).also {
        require(it.scheme == "https" && !it.host.isNullOrEmpty() && it.userInfo == null && it.query == null &&
            it.fragment == null && it.path.orEmpty() in setOf("", "/") && it.port in setOf(-1, 443)) { "Invalid hosted gateway URL" }
    }.toString().removeSuffix("/")

    override fun enroll(invite: String): HostedGatewaySession {
        if (!invite.matches(Regex("dgi_[A-Za-z0-9_-]{43}"))) throw HostedGatewayFailure(HostedGatewayProblem.Unauthorized)
        val json = request("POST", "/v1/enroll", null, JSONObject().put("invite", invite).put("installation_name", "Android"))
        return parse {
            val installation = json.getString("installation_id").checked("ins_[0-9a-f]{32}")
            val tenant = json.getString("tenant_id").checked("ten_[0-9a-f]{32}")
            val bearer = json.getString("bearer").checked("dpi_[A-Za-z0-9_-]{43}")
            HostedGatewaySession(installation, tenant, bearer)
        }
    }

    override fun createAccount(session: HostedGatewaySession, id: Uuid, label: String, provider: HostedProviderUpload): HostedCreatedAccount {
        val config = serverJson(provider.server).put("username", provider.username).put("password", provider.password)
            .put("domain", provider.domain).put("srtp", provider.srtp).put("registration_expiry", provider.registrationExpiry)
        provider.authUsername?.let { config.put("auth_username", it) }
        provider.outboundProxy?.let { config.put("outbound_proxy", serverJson(it)) }
        val body = JSONObject().put("client_account_id", id.toString()).put("label", label).put("provider", config)
        val json = request("POST", "/v1/accounts", session, body)
        return parse {
            val remoteId = json.getString("id").checked("acc_[0-9a-f]{32}")
            val revision = json.getInt("revision").takeIf { it > 0 } ?: invalidResponse()
            if (json.getString("status") !in setOf("pending", "registered", "failed", "disabled")) invalidResponse()
            val gateway = json.getJSONObject("gateway")
            if (gateway.getString("transport") != "tls" || gateway.getString("srtp") != "mandatory") invalidResponse()
            val host = gateway.getString("host")
            val port = gateway.getInt("port")
            if (!"$host:$port".equals(gatewayDomain, ignoreCase = true)) invalidResponse()
            val username = gateway.getString("username").checked("dgp_[0-9a-f]{32}")
            val password = gateway.getString("password").checked("[A-Za-z0-9_-]{43}")
            HostedCreatedAccount(remoteId, revision, GatewayRoute(username, gatewayDomain, password))
        }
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

    private fun serverJson(server: HostedServer) = JSONObject().put("host", server.host).put("port", server.port).put("transport", server.transport)

    private fun request(method: String, path: String, session: HostedGatewaySession?, body: JSONObject? = null, allowNotFound: Boolean = false, requiredStatus: Int? = null): JSONObject {
        val connection = URI(origin + path).toURL().openConnection() as HttpsURLConnection
        val deadline = deadlines.schedule({ connection.disconnect() }, 12, TimeUnit.SECONDS)
        try {
            connection.instanceFollowRedirects = false
            connection.connectTimeout = 5_000
            connection.readTimeout = 5_000
            connection.useCaches = false
            connection.requestMethod = method
            connection.setRequestProperty("Accept", "application/json")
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
            deadline.cancel(false)
            connection.disconnect()
        }
    }

    private fun String.checked(pattern: String): String = takeIf { matches(Regex(pattern)) } ?: invalidResponse()
    private inline fun <T> parse(block: () -> T): T = try { block() } catch (error: HostedGatewayFailure) { throw error }
        catch (_: Exception) { invalidResponse() }
    private fun invalidResponse(): Nothing = throw HostedGatewayFailure(HostedGatewayProblem.Response)

    companion object {
        private val deadlines = Executors.newSingleThreadScheduledExecutor { runnable ->
            Thread(runnable, "dringg-hosted-deadline").apply { isDaemon = true }
        }
    }
}
