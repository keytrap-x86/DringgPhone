package org.dringg.phone.push

import android.content.ContextWrapper
import android.os.Bundle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.ByteArrayOutputStream
import java.io.File
import java.net.InetSocketAddress
import java.net.Socket
import java.security.KeyFactory
import java.security.KeyStore
import java.security.MessageDigest
import java.security.Signature
import java.security.spec.X509EncodedKeySpec
import java.util.Base64
import java.util.UUID
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

/** Test-only loopback transport to a disposable Python backend; never use the live gateway or real account AVD. */
@RunWith(AndroidJUnit4::class)
class HostedDeviceEnrollmentIntegrationTest {
    private class LocalApi(private val port: Int) : HostedEnrollmentApi {
        var loseFirstReply = true
        var firstCompletion: HostedEnrollmentCompletion? = null
        var lastPublicKey: String? = null
        var independentSignatureChecks = 0
        private lateinit var request: HostedEnrollmentRequest
        private lateinit var challenge: HostedEnrollmentChallenge

        override fun beginEnrollment(request: HostedEnrollmentRequest): HostedEnrollmentChallenge {
            this.request = request
            lastPublicKey = request.publicKey
            val json = call("POST", "/begin", JSONObject().put("public_key", request.publicKey)
                .put("client_nonce", request.clientNonce).put("bearer_hash", request.bearerHash).put("installation_name", "Isolated Android fixture"))
            return HostedEnrollmentChallenge(json.getString("challenge_id"), json.getString("nonce"), json.getLong("expires_at"))
                .also { challenge = it }
        }

        override fun completeEnrollment(challengeId: String, signature: String): HostedEnrollmentCompletion {
            val publicBytes = Base64.getUrlDecoder().decode(request.publicKey)
            val fingerprint = MessageDigest.getInstance("SHA-256").digest(publicBytes)
                .joinToString("") { "%02x".format(it.toInt() and 255) }
            // Independent literal protocol construction: do not use the production signingPayload helper.
            val payload = ("DRINGGPHONE-DEVICE-ENROLLMENT-V1\nhttps://phone.dringg.com\n" +
                "$challengeId\n${challenge.nonce}\n$fingerprint\n${request.clientNonce}\n${request.bearerHash}\n")
                .toByteArray(Charsets.US_ASCII)
            val public = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(publicBytes))
            assertTrue("Android Keystore signature must verify against the independent protocol payload",
                Signature.getInstance("SHA256withECDSA").run {
                    initVerify(public); update(payload); verify(Base64.getUrlDecoder().decode(signature))
                })
            independentSignatureChecks++
            val json = call("POST", "/complete", JSONObject().put("challenge_id", challengeId).put("signature", signature))
            val completion = HostedEnrollmentCompletion(json.getString("installation_id"), json.getString("tenant_id"))
            if (firstCompletion == null) firstCompletion = completion
            if (loseFirstReply) {
                loseFirstReply = false
                throw HostedGatewayFailure(HostedGatewayProblem.Network) // The Python server has already committed.
            }
            return completion
        }

        fun revoke(session: HostedGatewaySession) { call("DELETE", "/installation", bearer = session.bearer) }

        private fun call(method: String, path: String, json: JSONObject? = null, bearer: String? = null): JSONObject {
            val body = json?.toString()?.toByteArray(Charsets.UTF_8) ?: ByteArray(0)
            val header = "$method $path HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n" +
                "Content-Type: application/json\r\nContent-Length: ${body.size}\r\n" +
                (bearer?.let { "Authorization: Bearer $it\r\n" } ?: "") + "\r\n"
            return Socket().use { socket ->
                socket.connect(InetSocketAddress("127.0.0.1", port), 2_000)
                socket.soTimeout = 5_000
                socket.getOutputStream().apply { write(header.toByteArray(Charsets.US_ASCII)); write(body); flush() }
                val result = ByteArrayOutputStream()
                val buffer = ByteArray(1024)
                while (true) {
                    val count = socket.getInputStream().read(buffer)
                    if (count < 0) break
                    assertTrue("Fixture response must stay bounded", result.size() + count <= 8192)
                    result.write(buffer, 0, count)
                }
                val response = result.toString("UTF-8")
                assertTrue("Local fixture must return success", response.startsWith("HTTP/1.0 20") || response.startsWith("HTTP/1.1 20"))
                val split = response.indexOf("\r\n\r\n")
                assertTrue("Fixture response must include HTTP headers", split >= 0)
                val text = response.substring(split + 4)
                if (text.isBlank()) JSONObject() else JSONObject(text)
            }
        }
    }

    @Test fun actualAndroidKeystoreProofRecoversLostCompletionAndReenrollsAfterRevocation() {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val configuredPort = InstrumentationRegistry.getArguments().getString("enrollmentFixturePort")
        assumeTrue("Opt-in test requires an isolated loopback backend", configuredPort != null)
        val port = configuredPort?.toIntOrNull()
            ?: throw AssertionError("An isolated local backend port is required")
        assertTrue("Fixture port must be unprivileged", port in 1024..65535)
        val base = instrumentation.targetContext
        val suffix = UUID.randomUUID().toString().replace("-", "")
        val fixturePackage = "${base.packageName}.enrollmentfixture$suffix"
        val directory = File(base.noBackupFilesDir, "enrollment-fixture-$suffix")
        val context = object : ContextWrapper(base) {
            override fun getPackageName(): String = fixturePackage
            override fun getNoBackupFilesDir(): File = directory
        }
        val aliases = listOf("$fixturePackage.hosted-device-secrets-v1", "$fixturePackage.hosted-device-signing-v1")
        val api = LocalApi(port)
        var current: HostedGatewaySession? = null
        var cleanupSucceeded = false
        try {
            val firstIdentity = HostedDeviceEnrollment.open(context)
            try { firstIdentity.enroll(api); fail("First committed response is deliberately lost") }
            catch (error: HostedGatewayFailure) { assertEquals(HostedGatewayProblem.Network, error.problem) }
            val recovered = firstIdentity.enroll(api).also { current = it }
            assertTrue("Lost completion must recover the same installation", recovered.installationId == api.firstCompletion?.installationId)
            val firstKey = api.lastPublicKey
            val reopened = HostedDeviceEnrollment.open(context).enroll(api).also { current = it }
            assertTrue("Private bearer must survive helper reconstruction", reopened.bearer == recovered.bearer)
            assertTrue("Keystore key must survive helper reconstruction", firstKey == api.lastPublicKey)
            api.revoke(reopened)
            current = null
            firstIdentity.clearBearer()
            val reenabled = HostedDeviceEnrollment.open(context).enroll(api).also { current = it }
            assertTrue("Confirmed revoke permits a new bearer without rotating the signing key", reenabled.bearer != reopened.bearer)
            assertTrue("Re-enrollment must retain the same Keystore public key", firstKey == api.lastPublicKey)
            assertTrue("Re-enrollment creates a fresh installation", reenabled.installationId != reopened.installationId)
            assertEquals(4, api.independentSignatureChecks)
            api.revoke(reenabled)
            current = null
        } finally {
            current?.let { runCatching { api.revoke(it) } }
            val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
            aliases.forEach { store.deleteEntry(it) }
            assertFalse("Fixture signing/sealing aliases must be removed", aliases.any(store::containsAlias))
            assertTrue("Only the exact fixture directory is removed", !directory.exists() || directory.deleteRecursively())
            cleanupSucceeded = true
            instrumentation.sendStatus(0, Bundle().apply {
                putBoolean("enrollmentFixtureKeysRemoved", cleanupSucceeded)
                putBoolean("enrollmentFixtureFilesRemoved", !directory.exists())
            })
        }
        assertTrue(cleanupSucceeded)
    }
}
