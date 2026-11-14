package org.dringg.phone.platform

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import java.util.Base64

/** The PEM writer and the system-alias filter of [SystemCaBundle] (pure JVM; the KeyStore read is tested on a device). */
class SystemCaBundleTest {
    @get:Rule val tmp = TemporaryFolder()

    private fun der(n: Int, size: Int = 100) = ByteArray(size) { (it * 7 + n).toByte() }

    @Test
    fun onlySystemAliasesCount() {
        assertTrue(SystemCaBundle.isSystemAlias("system:a1b2c3d4.0"))
        assertFalse(SystemCaBundle.isSystemAlias("user:a1b2c3d4.0"))
        assertFalse(SystemCaBundle.isSystemAlias("System:a1b2c3d4.0"))
        assertFalse(SystemCaBundle.isSystemAlias("a1b2c3d4.0"))
        assertFalse(SystemCaBundle.isSystemAlias(""))
    }

    @Test
    fun pemHasOneBlockPerCertificateWith64ColumnLinesAndRoundTrips() {
        val certs = listOf(der(1, 200), der(2, 48), der(3, 1))
        val pem = SystemCaBundle.pem(certs)
        val blocks = Regex("-----BEGIN CERTIFICATE-----\n(.*?)\n-----END CERTIFICATE-----\n", RegexOption.DOT_MATCHES_ALL)
            .findAll(pem).map { it.groupValues[1] }.toList()
        assertEquals(3, blocks.size)
        assertEquals("nothing outside the blocks", pem.length, blocks.sumOf { it.length + 28 + 27 })
        blocks.forEachIndexed { i, b ->
            val lines = b.split('\n')
            assertTrue("64-column lines: $lines", lines.dropLast(1).all { it.length == 64 } && lines.last().length in 1..64)
            assertArrayEquals(certs[i], Base64.getDecoder().decode(b.replace("\n", "")))
        }
        assertTrue(pem.all { it.code in 0x20..0x7e || it == '\n' })
        assertEquals("", SystemCaBundle.pem(emptyList()))
    }

    @Test
    fun writeKeepsSystemEntriesOnlySortedAndRewritesOnlyOnChange() {
        val dir = tmp.newFolder("tls")
        val entries = listOf("user:ffff.0" to der(9), "system:bbbb.0" to der(2), "system:aaaa.0" to der(1))
        val st = SystemCaBundle.write(dir, entries)
        assertTrue(st.usable)
        assertEquals(2, st.count)
        assertTrue(st.rewritten)
        val file = File(st.path)
        assertEquals(SystemCaBundle.pem(listOf(der(1), der(2))), file.readText())
        assertFalse("no temp file left", File(dir, SystemCaBundle.FILE_NAME + ".tmp").exists())

        // Same set (other order, other user entries): not rewritten.
        val again = SystemCaBundle.write(dir, listOf("system:aaaa.0" to der(1), "user:x.0" to der(5), "system:bbbb.0" to der(2)))
        assertFalse(again.rewritten)
        assertNull(again.error)

        // One system CA removed (e.g. disabled by the user): rewritten.
        val fewer = SystemCaBundle.write(dir, listOf("system:aaaa.0" to der(1)))
        assertTrue(fewer.rewritten)
        assertEquals(1, fewer.count)
        assertEquals(SystemCaBundle.pem(listOf(der(1))), file.readText())
    }

    @Test
    fun noSystemEntriesMeansNoBundleAndAReason() {
        val dir = tmp.newFolder("tls")
        SystemCaBundle.write(dir, listOf("system:aaaa.0" to der(1)))
        val st = SystemCaBundle.write(dir, listOf("user:only.0" to der(1)))
        assertFalse(st.usable)
        assertEquals(0, st.count)
        assertFalse("a stale bundle is removed", File(st.path).exists())
        assertTrue(st.error!!.contains("no system certificate authorities"))
    }
}
