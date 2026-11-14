package org.dringg.phone.security

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.SecretStoreException
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** The real Android Keystore (AES-256-GCM key, not exportable) behind the file store. Emulator: TEE/StrongBox not checked. */
@RunWith(AndroidJUnit4::class)
class KeystoreSecretStoreTest {
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val alias = "org.dringg.phone.test.keystore-${System.nanoTime()}"
    private val key = AndroidKeystoreKey(alias)
    private val dir = File(context.cacheDir, "keystore-test-${System.nanoTime()}")

    @After
    fun cleanUp() {
        key.deleteForTests()
        dir.deleteRecursively()
    }

    @Test
    fun roundTripWithTheKeystoreAndCiphertextAtRest() {
        val s = FileSecretStore(dir, AesGcmCipherBox(key))
        val a = Uuid.of(1)
        assertNull(s.password(a))
        s.setPassword("hunter2-keystore", a)
        assertEquals("hunter2-keystore", s.password(a))
        val bytes = File(dir, "$a.pw").readBytes()
        assertFalse(String(bytes, Charsets.ISO_8859_1).contains("hunter2"))
        // A second store instance (new process after restart) reads it with the same Keystore alias.
        assertEquals("hunter2-keystore", FileSecretStore(dir, AesGcmCipherBox(AndroidKeystoreKey(alias))).password(a))
        s.deletePassword(a)
        assertNull(s.password(a))
    }

    @Test
    fun aDeletedKeyMakesThePasswordUnreadableNotSilentlyEmpty() {
        val s = FileSecretStore(dir, AesGcmCipherBox(key))
        val a = Uuid.of(2)
        s.setPassword("pw", a)
        key.deleteForTests()
        val other = FileSecretStore(dir, AesGcmCipherBox(AndroidKeystoreKey(alias)))
        assertTrue(runCatching { other.password(a) }.exceptionOrNull() is SecretStoreException)
    }
}
