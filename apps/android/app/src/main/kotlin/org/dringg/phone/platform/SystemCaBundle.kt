package org.dringg.phone.platform

import java.io.File
import java.security.KeyStore
import java.security.MessageDigest
import java.security.cert.X509Certificate
import java.util.Base64

/**
 * TLS trust on Android without shipping or downloading anything: the device's SYSTEM certificate authorities (the
 * `AndroidCAStore` KeyStore, aliases "system:..." only; user-added CAs ("user:...") are NOT trusted, like apps that
 * target API 24+ by default) are exported as a PEM bundle into app-private storage at start and handed to the core with
 * DG_TLS_TRUST_FILE_ONLY (the core has no Android system trust store). The file is rewritten only when the set changes
 * (a system update, a CA disabled by the user in Settings > Security, which removes it from `AndroidCAStore`).
 *
 * Certificate verification is never switched off: without a usable bundle TLS stays unavailable, with the reason.
 */
object SystemCaBundle {
    const val FILE_NAME = "system-ca-bundle.pem"
    const val SYSTEM_PREFIX = "system:"

    /** What was exported, for the engine and Diagnostics (no certificate contents). */
    data class Status(val path: String, val count: Int, val exists: Boolean, val rewritten: Boolean, val error: String?) {
        val usable: Boolean get() = exists && count > 0 && error == null
    }

    /** True for an `AndroidCAStore` alias of a system (pre-installed / APEX-updated) CA; false for user-added ones. */
    fun isSystemAlias(alias: String): Boolean = alias.startsWith(SYSTEM_PREFIX)

    /** One "BEGIN CERTIFICATE" block per DER certificate, base64 in 64-column lines (RFC 7468 strict encoding). */
    fun pem(ders: List<ByteArray>): String {
        val enc = Base64.getMimeEncoder(64, "\n".toByteArray())
        val sb = StringBuilder()
        for (der in ders) {
            require(der.isNotEmpty()) { "empty certificate" }
            sb.append("-----BEGIN CERTIFICATE-----\n")
            sb.append(enc.encodeToString(der))
            sb.append("\n-----END CERTIFICATE-----\n")
        }
        return sb.toString()
    }

    /**
     * Writes the bundle of the SYSTEM entries among `entries` (alias -> DER) into `dir/FILE_NAME`, sorted by alias so the
     * same set gives the same bytes; rewrites (atomically, temp file + rename) only when the content changed.
     * Pure JVM: unit-tested without Android.
     */
    fun write(dir: File, entries: List<Pair<String, ByteArray>>): Status {
        val file = File(dir, FILE_NAME)
        val system = entries.filter { isSystemAlias(it.first) }.sortedBy { it.first }.map { it.second }
        return try {
            if (system.isEmpty()) {
                // An empty bundle would make the core refuse TLS anyway; leave no stale file behind.
                file.delete()
                return Status(file.path, 0, false, false, "no system certificate authorities were found")
            }
            val bytes = pem(system).toByteArray(Charsets.US_ASCII)
            val same = file.isFile && file.length() == bytes.size.toLong() && sha256(file.readBytes()).contentEquals(sha256(bytes))
            if (!same) {
                dir.mkdirs()
                val tmp = File(dir, "$FILE_NAME.tmp")
                tmp.writeBytes(bytes)
                if (!tmp.renameTo(file)) {
                    tmp.delete()
                    return Status(file.path, system.size, file.isFile, false, "could not write the certificate bundle")
                }
            }
            Status(file.path, system.size, file.isFile, !same, null)
        } catch (e: Exception) {
            Status(file.path, system.size, file.isFile, false, "could not write the certificate bundle (${e.javaClass.simpleName})")
        }
    }

    /** Reads `AndroidCAStore` (Android only) and writes the bundle into `dir`. Never throws. */
    fun export(dir: File): Status = try {
        val ks = KeyStore.getInstance("AndroidCAStore")
        ks.load(null)
        val entries = ks.aliases().toList().filter(::isSystemAlias).mapNotNull { alias ->
            (ks.getCertificate(alias) as? X509Certificate)?.let { alias to it.encoded }
        }
        write(dir, entries)
    } catch (e: Exception) {
        Status(File(dir, FILE_NAME).path, 0, File(dir, FILE_NAME).isFile, false, "the system certificate store could not be read (${e.javaClass.simpleName})")
    }

    private fun sha256(b: ByteArray): ByteArray = MessageDigest.getInstance("SHA-256").digest(b)
}
