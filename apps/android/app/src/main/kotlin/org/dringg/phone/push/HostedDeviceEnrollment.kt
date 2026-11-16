package org.dringg.phone.push

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.io.File
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.util.Base64
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.SecretStore
import org.dringg.phone.security.AesGcmCipherBox
import org.dringg.phone.security.AndroidKeystoreKey
import org.dringg.phone.security.FileSecretStore

class HostedEnrollmentRequest(val publicKey: String, val clientNonce: String, val bearerHash: String) {
    override fun toString(): String = "HostedEnrollmentRequest(<redacted>)"
}

class HostedEnrollmentChallenge(val challengeId: String, val nonce: String, val expiresAt: Long) {
    override fun toString(): String = "HostedEnrollmentChallenge(<redacted>)"
}

class HostedEnrollmentCompletion(val installationId: String, val tenantId: String) {
    override fun toString(): String = "HostedEnrollmentCompletion(<redacted>)"
}

interface HostedEnrollmentApi {
    fun beginEnrollment(request: HostedEnrollmentRequest): HostedEnrollmentChallenge
    fun completeEnrollment(challengeId: String, signature: String): HostedEnrollmentCompletion
}

/** A dedicated installation key; its private part never leaves Android Keystore. All methods run on native IO. */
interface HostedEnrollmentSigner {
    fun publicKeyDer(): ByteArray
    fun sign(payload: ByteArray): ByteArray
}

/**
 * No person account or invitation is needed. Possession of the installation key binds a pre-persisted bearer hash
 * to a short-lived server challenge. Retrying after a lost response recovers the same installation, not a new tenant.
 * This proves installation-key possession, not Play/app attestation or ownership of any SIP provider account.
 */
class HostedDeviceEnrollment internal constructor(
    private val secrets: SecretStore,
    private val signer: HostedEnrollmentSigner,
    private val random: (Int) -> ByteArray = { size -> ByteArray(size).also(SecureRandom()::nextBytes) },
    private val nowSeconds: () -> Long = { System.currentTimeMillis() / 1000 },
) {
    @Synchronized
    fun enroll(api: HostedEnrollmentApi): HostedGatewaySession = guarded {
        val publicKey = signer.publicKeyDer()
        if (publicKey.size !in 64..256) fail()
        val fingerprint = sha256(publicKey)
        val bearer = privateBearer(fingerprint) // Commit before the first network request.
        val clientNonce = encodedRandom()
        val bearerHash = sha256(bearer.toByteArray(Charsets.US_ASCII))
        val challenge = api.beginEnrollment(HostedEnrollmentRequest(encode(publicKey), clientNonce, bearerHash))
        val payload = signingPayload(challenge, fingerprint, clientNonce, bearerHash, nowSeconds())
        val signature = try { signer.sign(payload) } finally { payload.fill(0) }
        if (signature.size !in 8..80) fail()
        val completed = api.completeEnrollment(challenge.challengeId, encode(signature))
        if (!completed.installationId.matches(Regex("ins_[0-9a-f]{32}")) ||
            !completed.tenantId.matches(Regex("ten_[0-9a-f]{32}"))) throw HostedGatewayFailure(HostedGatewayProblem.Response)
        HostedGatewaySession(completed.installationId, completed.tenantId, bearer)
    }

    /** Only after remote revocation and local route cleanup have succeeded. The signing key may be retained. */
    @Synchronized
    fun clearBearer() = guarded { secrets.deletePassword(SECRET_ID) }

    private fun privateBearer(fingerprint: String): String {
        val stored = secrets.password(SECRET_ID)
        if (stored != null) {
            if (stored.length > 256) fail()
            val parts = stored.split('\n')
            if (parts.size != 4 || parts[0] != "DRINGGPHONE-DEVICE-KEY-V1" || parts[1] != fingerprint || parts[3].isNotEmpty()) fail()
            return parts[2].also { if (!it.matches(Regex("dpi_[A-Za-z0-9_-]{43}"))) fail() }
        }
        val bearer = "dpi_" + encodedRandom()
        secrets.setPassword("DRINGGPHONE-DEVICE-KEY-V1\n$fingerprint\n$bearer\n", SECRET_ID)
        return bearer
    }

    private fun encodedRandom(): String {
        val bytes = random(32)
        if (bytes.size != 32) fail()
        return try { encode(bytes) } finally { bytes.fill(0) }
    }

    private inline fun <T> guarded(block: () -> T): T = try { block() }
        catch (error: HostedGatewayFailure) { throw error }
        catch (_: Exception) { fail() }

    private fun fail(): Nothing = throw HostedGatewayFailure(HostedGatewayProblem.Storage)

    companion object {
        internal val SECRET_ID = Uuid.of(1)
        const val ORIGIN = "https://phone.dringg.com"

        internal fun sha256(bytes: ByteArray): String = MessageDigest.getInstance("SHA-256").digest(bytes)
            .joinToString("") { "%02x".format(it.toInt() and 255) }

        private fun encode(bytes: ByteArray): String = Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)

        private fun validNonce(value: String): Boolean = try {
            value.matches(Regex("[A-Za-z0-9_-]{43}")) && Base64.getUrlDecoder().decode(value).let {
                it.size == 32 && encode(it) == value
            }
        } catch (_: IllegalArgumentException) { false }

        internal fun signingPayload(challenge: HostedEnrollmentChallenge, fingerprint: String, clientNonce: String,
                                    bearerHash: String, nowSeconds: Long): ByteArray {
            if (!challenge.challengeId.matches(Regex("dge_[0-9a-f]{32}")) ||
                !validNonce(challenge.nonce) || !validNonce(clientNonce) ||
                !fingerprint.matches(Regex("[0-9a-f]{64}")) || !bearerHash.matches(Regex("[0-9a-f]{64}")) ||
                challenge.expiresAt <= nowSeconds || challenge.expiresAt - nowSeconds > 180) {
                throw HostedGatewayFailure(HostedGatewayProblem.Response)
            }
            return ("DRINGGPHONE-DEVICE-ENROLLMENT-V1\n$ORIGIN\n${challenge.challengeId}\n${challenge.nonce}\n" +
                "$fingerprint\n$clientNonce\n$bearerHash\n").toByteArray(Charsets.US_ASCII)
        }

        fun open(context: Context): HostedDeviceEnrollment {
            val directory = File(context.noBackupFilesDir, "hosted-device")
            val cipher = AesGcmCipherBox(AndroidKeystoreKey("${context.packageName}.hosted-device-secrets-v1"))
            return HostedDeviceEnrollment(FileSecretStore(directory, cipher),
                AndroidDeviceSigner("${context.packageName}.hosted-device-signing-v1"))
        }
    }
}

private class AndroidDeviceSigner(private val alias: String) : HostedEnrollmentSigner {
    private fun key(): KeyStore.PrivateKeyEntry {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (store.getEntry(alias, null) as? KeyStore.PrivateKeyEntry)?.let { return it }
        val spec = KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_SIGN or KeyProperties.PURPOSE_VERIFY)
            .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
            .setDigests(KeyProperties.DIGEST_SHA256)
            .setUserAuthenticationRequired(false)
            .build()
        KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore").apply { initialize(spec) }.generateKeyPair()
        return store.getEntry(alias, null) as? KeyStore.PrivateKeyEntry ?: throw HostedGatewayFailure(HostedGatewayProblem.Storage)
    }

    @Synchronized override fun publicKeyDer(): ByteArray = key().certificate.publicKey.encoded
    @Synchronized override fun sign(payload: ByteArray): ByteArray = Signature.getInstance("SHA256withECDSA").run {
        initSign(key().privateKey)
        update(payload)
        sign()
    }
}
