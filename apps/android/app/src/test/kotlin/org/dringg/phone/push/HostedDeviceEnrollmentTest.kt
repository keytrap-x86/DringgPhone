package org.dringg.phone.push

import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.security.spec.X509EncodedKeySpec
import java.util.Base64
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.platform.SecretStore
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class HostedDeviceEnrollmentTest {
    private val now = 1_800_000_000L
    private fun encode(value: ByteArray) = Base64.getUrlEncoder().withoutPadding().encodeToString(value)
    private class Signer : HostedEnrollmentSigner {
        private val pair = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()
        var signatures = 0
        override fun publicKeyDer(): ByteArray = pair.public.encoded
        override fun sign(payload: ByteArray): ByteArray = Signature.getInstance("SHA256withECDSA").run {
            signatures++
            initSign(pair.private); update(payload); sign()
        }
    }

    private inner class Api(private val stored: SecretStore) : HostedEnrollmentApi {
        var begins = 0
        var completes = 0
        var failFirstCompletion = false
        var expired = false
        val hashes = mutableListOf<String>()
        private lateinit var request: HostedEnrollmentRequest
        private lateinit var challenge: HostedEnrollmentChallenge
        override fun beginEnrollment(request: HostedEnrollmentRequest): HostedEnrollmentChallenge {
            // Enrollment never starts before its bearer has been committed privately.
            assertTrue(stored.password(HostedDeviceEnrollment.SECRET_ID) != null)
            this.request = request
            hashes += request.bearerHash
            begins++
            return HostedEnrollmentChallenge("dge_" + "1".repeat(32), encode(ByteArray(32) { 4 }), if (expired) now else now + 120)
                .also { challenge = it }
        }
        override fun completeEnrollment(challengeId: String, signature: String): HostedEnrollmentCompletion {
            completes++
            assertEquals(challenge.challengeId, challengeId)
            val publicBytes = Base64.getUrlDecoder().decode(request.publicKey)
            val payload = HostedDeviceEnrollment.signingPayload(challenge, HostedDeviceEnrollment.sha256(publicBytes),
                request.clientNonce, request.bearerHash, now)
            val public = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(publicBytes))
            assertTrue(Signature.getInstance("SHA256withECDSA").run {
                initVerify(public); update(payload); verify(Base64.getUrlDecoder().decode(signature))
            })
            if (failFirstCompletion && completes == 1) throw HostedGatewayFailure(HostedGatewayProblem.Network)
            return HostedEnrollmentCompletion("ins_" + "2".repeat(32), "ten_" + "3".repeat(32))
        }
    }

    private fun identity(store: SecretStore, signer: Signer = Signer()): HostedDeviceEnrollment {
        var counter = 0
        return HostedDeviceEnrollment(store, signer, random = { size -> ByteArray(size) { (++counter % 255).toByte() } }, nowSeconds = { now })
    }

    private fun rejected(problem: HostedGatewayProblem, action: () -> Unit) {
        try { action(); fail("Expected enrollment rejection") }
        catch (error: HostedGatewayFailure) { assertEquals(problem, error.problem) }
    }

    @Test fun signingPayloadMatchesIndependentLiteralProtocolVectorIncludingFinalLf() {
        val expected = "DRINGGPHONE-DEVICE-ENROLLMENT-V1\n" +
            "https://phone.dringg.com\n" +
            "dge_11111111111111111111111111111111\n" +
            "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n" +
            "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n" +
            "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n" +
            "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff\n"
        val actual = HostedDeviceEnrollment.signingPayload(
            HostedEnrollmentChallenge("dge_11111111111111111111111111111111", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", now + 120),
            "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
            "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
            "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff", now)
        assertEquals(expected, actual.toString(Charsets.US_ASCII))
    }

    @Test fun keyProofBindsThePrivatelyStoredBearerWithoutTransmittingIt() {
        val stored = InMemorySecretStore()
        val api = Api(stored)
        val session = identity(stored).enroll(api)
        assertTrue(session.bearer.startsWith("dpi_"))
        assertEquals(HostedDeviceEnrollment.sha256(session.bearer.toByteArray(Charsets.US_ASCII)), api.hashes.single())
        assertFalse(session.toString().contains(session.bearer))
        assertEquals(1, api.completes)
    }

    @Test fun retryAfterLostCompletionKeepsTheSameBearerAndInstallation() {
        val stored = InMemorySecretStore()
        val signer = Signer()
        val identity = identity(stored, signer)
        val api = Api(stored).apply { failFirstCompletion = true }
        rejected(HostedGatewayProblem.Network) { identity.enroll(api) }
        val first = identity.enroll(api)
        val next = identity(stored, signer).enroll(api) // Process-like reconstruction with the same private key/store.
        assertTrue(first.bearer == next.bearer)
        assertEquals(first.installationId, next.installationId)
        assertEquals(1, api.hashes.distinct().size)
    }

    @Test fun failedPrivatePersistenceNeverStartsNetworkEnrollment() {
        val failing = object : SecretStore {
            override fun password(account: Uuid): String? = null
            override fun setPassword(password: String, account: Uuid) { throw IllegalStateException("synthetic storage failure") }
            override fun deletePassword(account: Uuid) = Unit
        }
        val api = Api(failing)
        rejected(HostedGatewayProblem.Storage) { identity(failing).enroll(api) }
        assertEquals(0, api.begins)
    }

    @Test fun expiredChallengeIsNotSignedOrCompleted() {
        val stored = InMemorySecretStore()
        val signer = Signer()
        val api = Api(stored).apply { expired = true }
        rejected(HostedGatewayProblem.Response) { identity(stored, signer).enroll(api) }
        assertEquals(0, signer.signatures)
        assertEquals(0, api.completes)
    }

    @Test fun changedSigningKeyCannotSilentlyAdoptAnOldPrivateBearer() {
        val stored = InMemorySecretStore()
        identity(stored).enroll(Api(stored))
        val api = Api(stored)
        rejected(HostedGatewayProblem.Storage) { identity(stored).enroll(api) }
        assertEquals(0, api.begins)
    }

    @Test fun confirmedDisconnectClearsBearerButKeepsTheInstallationSigningKey() {
        val stored = InMemorySecretStore()
        val signer = Signer()
        val identity = identity(stored, signer)
        val api = Api(stored)
        identity.enroll(api)
        val firstHash = api.hashes.last()
        val key = signer.publicKeyDer()
        identity.clearBearer()
        identity.enroll(api)
        assertFalse(firstHash == api.hashes.last())
        assertTrue(key.contentEquals(signer.publicKeyDer()))
    }
}
