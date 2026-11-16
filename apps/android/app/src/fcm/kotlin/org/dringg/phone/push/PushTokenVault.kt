package org.dringg.phone.push

import android.content.Context
import android.util.AtomicFile
import org.dringg.phone.security.AesGcmCipherBox
import org.dringg.phone.security.AndroidKeystoreKey
import java.io.File
import java.io.IOException

/** Token storage is app-private, excluded from backup, encrypted with an independent non-exportable Keystore key. */
internal class PushTokenVault(context: Context) {
    private val directory = File(context.noBackupFilesDir, "push")
    private val file = AtomicFile(File(directory, "fcm-token"))
    private val cipher = AesGcmCipherBox(AndroidKeystoreKey("${context.packageName}.push"))
    private val aad = "dringg-fcm-token:${context.packageName}".encodeToByteArray()

    fun read(): String? {
        if (!file.baseFile.exists()) return null
        if (file.baseFile.length() > 4096) throw IOException("Invalid push token storage")
        val bytes = file.readFully()
        if (bytes.isEmpty() || bytes[0] != VERSION) throw IOException("Invalid push token storage")
        val plaintext = cipher.open(bytes.copyOfRange(1, bytes.size), aad)
        return try {
            String(plaintext, Charsets.UTF_8).takeIf(PushRegistration::validToken)
        } finally {
            plaintext.fill(0)
        }
    }

    fun write(token: String) {
        require(PushRegistration.validToken(token)) { "Invalid push token" }
        if (!directory.exists() && !directory.mkdirs()) throw IOException("Push token storage unavailable")
        val plaintext = token.encodeToByteArray()
        val ciphertext = try { cipher.seal(plaintext, aad) } finally { plaintext.fill(0) }
        val stream = file.startWrite()
        try {
            stream.write(byteArrayOf(VERSION) + ciphertext)
            file.finishWrite(stream)
        } catch (error: Exception) {
            file.failWrite(stream)
            throw error
        }
    }

    fun delete() = file.delete()

    companion object { private const val VERSION: Byte = 1 }
}
