package org.dringg.phone.security

import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.SecretStoreException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import javax.crypto.KeyGenerator

/**
 * The storage logic of the Keystore-backed secret store, on the JVM: the same AES-256-GCM construction with a software
 * key instead of the Keystore one (the real Keystore is covered by the instrumented KeystoreSecretStoreTest).
 */
class FileSecretStoreTest {
    @get:Rule val tmp = TemporaryFolder()

    private val key = KeyGenerator.getInstance("AES").apply { init(256) }.generateKey()
    private fun store(dir: File = tmp.root) = FileSecretStore(dir, AesGcmCipherBox { key })
    private val a = Uuid.of(1)
    private val b = Uuid.of(2)

    @Test
    fun roundTripOverwriteAndIdempotentDelete() {
        val s = store()
        assertNull(s.password(a))
        s.setPassword("first", a)
        s.setPassword("s\u00E9cond \uD83D\uDD11", a)
        assertEquals("s\u00E9cond \uD83D\uDD11", s.password(a))
        assertNull("accounts are separate", s.password(b))
        s.deletePassword(a)
        assertNull(s.password(a))
        s.deletePassword(a) // deleting a missing item is not an error
        assertFalse("no temporary file left behind", tmp.root.listFiles()!!.any { it.name.endsWith(".tmp") })
    }

    @Test
    fun ciphertextAtRestNeverContainsThePassword() {
        val s = store()
        s.setPassword("hunter2-hunter2", a)
        val f = File(tmp.root, "$a.pw")
        assertTrue(f.exists())
        val bytes = f.readBytes()
        assertEquals("format version", FileSecretStore.VERSION, bytes[0])
        assertFalse(String(bytes, Charsets.ISO_8859_1).contains("hunter2"))
        // A fresh IV every time: the same password never produces the same file.
        s.setPassword("hunter2-hunter2", a)
        assertFalse(bytes.contentEquals(f.readBytes()))
    }

    @Test
    fun aFileCopiedToAnotherAccountDoesNotOpen() {
        val s = store()
        s.setPassword("secret-a", a)
        File(tmp.root, "$a.pw").copyTo(File(tmp.root, "$b.pw"))
        val e = runCatching { s.password(b) }.exceptionOrNull() as SecretStoreException
        assertEquals("read", e.operation)
        assertFalse(e.toString().contains("secret-a"))
    }

    @Test
    fun tamperingAndForeignFormatsAreReportedNotSilent() {
        val s = store()
        s.setPassword("pw", a)
        val f = File(tmp.root, "$a.pw")
        val bytes = f.readBytes()
        bytes[bytes.size - 1] = (bytes[bytes.size - 1].toInt() xor 1).toByte()
        f.writeBytes(bytes)
        assertTrue(runCatching { s.password(a) }.exceptionOrNull() is SecretStoreException)
        f.writeBytes(byteArrayOf(9, 1, 2, 3))
        val e = runCatching { s.password(a) }.exceptionOrNull() as SecretStoreException
        assertTrue(e.message.contains("unknown format"))
    }

    @Test
    fun anotherKeyCannotRead() {
        store().setPassword("pw", a)
        val other = KeyGenerator.getInstance("AES").apply { init(256) }.generateKey()
        val s2 = FileSecretStore(tmp.root, AesGcmCipherBox { other })
        assertTrue(runCatching { s2.password(a) }.exceptionOrNull() is SecretStoreException)
    }

    @Test
    fun theDirectoryIsCreatedOnFirstWriteAndWriteFailuresAreReported() {
        val dir = File(tmp.root, "nested/credentials")
        val s = store(dir)
        assertNull(s.password(a))
        s.setPassword("pw", a)
        assertEquals("pw", s.password(a))
        val blocker = File(tmp.root, "blocker").apply { writeText("x") }
        val broken = store(File(blocker, "sub"))
        val e = runCatching { broken.setPassword("pw-secret", a) }.exceptionOrNull() as SecretStoreException
        assertEquals("write", e.operation)
        assertFalse(e.toString().contains("pw-secret"))
    }
}
