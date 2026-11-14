package org.dringg.phone.security

import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.SecretStore
import org.dringg.app.core.platform.SecretStoreException
import java.io.File
import java.io.IOException
import java.security.GeneralSecurityException
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Authenticated encryption of small secrets. [seal] returns IV || ciphertext+tag; [open] reverses it and fails on any
 * tampering. The associated data binds a ciphertext to its account (a file copied to another account does not open).
 */
interface CipherBox {
    @Throws(GeneralSecurityException::class)
    fun seal(plaintext: ByteArray, aad: ByteArray): ByteArray

    @Throws(GeneralSecurityException::class)
    fun open(sealed: ByteArray, aad: ByteArray): ByteArray
}

/** AES-256-GCM with a key from `keyProvider` (the Android Keystore in the app, a software key in unit tests). */
class AesGcmCipherBox(private val keyProvider: () -> SecretKey) : CipherBox {
    override fun seal(plaintext: ByteArray, aad: ByteArray): ByteArray {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, keyProvider()) // the provider generates a fresh random IV
        cipher.updateAAD(aad)
        val iv = cipher.iv
        check(iv.size == IV_BYTES) { "unexpected IV size ${iv.size}" }
        return iv + cipher.doFinal(plaintext)
    }

    override fun open(sealed: ByteArray, aad: ByteArray): ByteArray {
        if (sealed.size < IV_BYTES + TAG_BITS / 8) throw GeneralSecurityException("sealed data is too short")
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, keyProvider(), GCMParameterSpec(TAG_BITS, sealed, 0, IV_BYTES))
        cipher.updateAAD(aad)
        return cipher.doFinal(sealed, IV_BYTES, sealed.size - IV_BYTES)
    }

    companion object {
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val IV_BYTES = 12
        const val TAG_BITS = 128
    }
}

/**
 * The AES key in the Android Keystore under `alias` (created on first use, never exportable). Not bound to user
 * authentication: the engine needs the password at start, before any unlock prompt could be shown. StrongBox is used
 * when the device has it.
 */
class AndroidKeystoreKey(private val alias: String) : () -> SecretKey {
    @Volatile private var cached: SecretKey? = null

    @Synchronized
    override fun invoke(): SecretKey {
        cached?.let { return it }
        val ks = KeyStore.getInstance(PROVIDER).apply { load(null) }
        val existing = (ks.getEntry(alias, null) as? KeyStore.SecretKeyEntry)?.secretKey
        val key = existing ?: generate(strongBox = android.os.Build.VERSION.SDK_INT >= 28)
        cached = key
        return key
    }

    private fun generate(strongBox: Boolean): SecretKey {
        val spec = android.security.keystore.KeyGenParameterSpec.Builder(
            alias,
            android.security.keystore.KeyProperties.PURPOSE_ENCRYPT or android.security.keystore.KeyProperties.PURPOSE_DECRYPT,
        )
            .setBlockModes(android.security.keystore.KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(android.security.keystore.KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .setRandomizedEncryptionRequired(true)
            .apply { if (strongBox && android.os.Build.VERSION.SDK_INT >= 28) setIsStrongBoxBacked(true) }
            .build()
        return try {
            KeyGenerator.getInstance(android.security.keystore.KeyProperties.KEY_ALGORITHM_AES, PROVIDER).run {
                init(spec)
                generateKey()
            }
        } catch (e: GeneralSecurityException) {
            if (strongBox) generate(strongBox = false) else throw e
        } catch (e: java.security.ProviderException) {
            // StrongBoxUnavailableException (API 28+) is a ProviderException: fall back to the TEE-backed key.
            if (strongBox) generate(strongBox = false) else throw e
        }
    }

    /** Deletes the key (tests only: every stored password becomes unreadable). */
    fun deleteForTests() {
        KeyStore.getInstance(PROVIDER).apply { load(null) }.deleteEntry(alias)
        cached = null
    }

    companion object {
        const val PROVIDER = "AndroidKeyStore"
    }
}

/**
 * [SecretStore] over files in app-private, non-backed-up storage: one file per account (`<uuid>.pw`) holding
 * `version(1) || IV || AES-GCM(password)` with the account uuid as associated data. Writes go to a temporary file that
 * is renamed over the old one, so a crash never leaves half a secret. Error messages never contain a secret.
 * (No EncryptedSharedPreferences: it is deprecated; this is the plain Keystore + AES-GCM construction it wrapped.)
 */
class FileSecretStore(private val directory: File, private val cipher: CipherBox) : SecretStore {
    private val lock = Any()

    private fun file(account: Uuid) = File(directory, "$account.pw")
    private fun aad(account: Uuid) = "dringg-password:$account".encodeToByteArray()

    override fun password(account: Uuid): String? = synchronized(lock) {
        val f = file(account)
        if (!f.exists()) return null
        val data = try {
            f.readBytes()
        } catch (e: IOException) {
            throw SecretStoreException("read", null, "the password file could not be read (${e.javaClass.simpleName})")
        }
        if (data.isEmpty() || data[0] != VERSION) throw SecretStoreException("read", null, "the password file has an unknown format")
        val plain = try {
            cipher.open(data.copyOfRange(1, data.size), aad(account))
        } catch (e: GeneralSecurityException) {
            throw SecretStoreException("read", null, "the password could not be decrypted (${e.javaClass.simpleName})")
        } catch (e: RuntimeException) {
            throw SecretStoreException("read", null, "the Keystore refused the key (${e.javaClass.simpleName})")
        }
        try {
            String(plain, Charsets.UTF_8)
        } finally {
            plain.fill(0)
        }
    }

    override fun setPassword(password: String, account: Uuid) = synchronized(lock) {
        val plain = password.encodeToByteArray()
        val sealed = try {
            cipher.seal(plain, aad(account))
        } catch (e: GeneralSecurityException) {
            throw SecretStoreException("write", null, "the password could not be encrypted (${e.javaClass.simpleName})")
        } catch (e: RuntimeException) {
            throw SecretStoreException("write", null, "the Keystore refused the key (${e.javaClass.simpleName})")
        } finally {
            plain.fill(0)
        }
        try {
            if (!directory.exists() && !directory.mkdirs()) throw IOException("cannot create the directory")
            val tmp = File(directory, "$account.pw.tmp")
            tmp.writeBytes(byteArrayOf(VERSION) + sealed)
            if (!tmp.renameTo(file(account))) {
                tmp.delete()
                throw IOException("rename failed")
            }
        } catch (e: IOException) {
            throw SecretStoreException("write", null, "the password file could not be written (${e.message})")
        }
    }

    override fun deletePassword(account: Uuid) = synchronized(lock) {
        val f = file(account)
        if (f.exists() && !f.delete()) throw SecretStoreException("delete", null, "the password file could not be deleted")
    }

    companion object {
        const val VERSION: Byte = 1
    }
}
