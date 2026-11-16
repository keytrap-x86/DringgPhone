package org.dringg.phone.i18n

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Every translation of the app's text resources has exactly the keys of the English base (lint's MissingTranslation also
 * checks this, but only when lint runs) and uses the same format arguments, so adding a language cannot silently
 * leave text in English or crash on a missing `%1$s`.
 */
class StringsParityTest {
    private val res = listOf(File("src/main/res"), File("app/src/main/res")).first { it.isDirectory }

    private class Entry(val name: String, val kind: String, val translatable: Boolean, val placeholders: Set<String>)

    private fun parse(file: File): Map<String, Entry> {
        val xml = file.readText()
        val out = LinkedHashMap<String, Entry>()
        val re = Regex("""<(string|plurals|string-array)\s+name="([^"]+)"([^>]*)>(.*?)</\1>""", RegexOption.DOT_MATCHES_ALL)
        for (m in re.findAll(xml)) {
            val body = m.groupValues[4]
            val placeholders = Regex("""%(\d+)\$([sd])""").findAll(body).map { "${it.groupValues[1]}:${it.groupValues[2]}" }.toSet()
            val name = m.groupValues[2]
            assertTrue("${file.path}: duplicate text resource $name", name !in out)
            out[name] = Entry(name, m.groupValues[1], !m.groupValues[3].contains("translatable=\"false\""), placeholders)
        }
        return out
    }

    /** Include hosted, incoming-call, background and layout copy, not just the original strings.xml. */
    private fun parseBundles(directory: File): Map<String, Entry> {
        val out = LinkedHashMap<String, Entry>()
        for (file in directory.listFiles { f -> f.isFile && f.extension == "xml" }!!.sortedBy { it.name }) {
            for ((name, entry) in parse(file)) {
                assertTrue("${directory.name}: duplicate text resource $name across bundles", name !in out)
                out[name] = entry
            }
        }
        return out
    }

    @Test fun everyTranslationHasExactlyTheBaseKeys() {
        val base = parseBundles(File(res, "values"))
        assertTrue(base.size > 100)
        val translations = res.listFiles { f -> f.isDirectory && f.name.startsWith("values-") && File(f, "strings.xml").isFile }!!
        assertTrue("no translation found", translations.isNotEmpty())
        for (dir in translations) {
            val tr = parseBundles(dir)
            val expected = base.values.filter { it.translatable }.map { it.name }.toSet()
            assertEquals("${dir.name}: missing keys", emptySet<String>(), expected - tr.keys)
            assertEquals("${dir.name}: keys not in the base", emptySet<String>(), tr.keys - base.keys)
            for (e in tr.values) {
                assertEquals("${dir.name}/${e.name}: resource kind", base.getValue(e.name).kind, e.kind)
                assertEquals("${dir.name}/${e.name}: format arguments", base.getValue(e.name).placeholders, e.placeholders)
            }
        }
    }

    @Test fun everySupportedLanguageIsDeclaredInTheLocaleConfig() {
        val declared = Regex("""android:name="([^"]+)"""").findAll(File(res, "xml/locales_config.xml").readText()).map { it.groupValues[1] }.toSet()
        val translated = res.listFiles { f -> f.isDirectory && f.name.startsWith("values-") && File(f, "strings.xml").isFile }!!
            .map { it.name.removePrefix("values-") }.toSet()
        assertEquals(setOf("en") + translated, declared)
        // The shared logic must know the same languages (core-logic L10n.all).
        assertEquals(declared, org.dringg.app.core.i18n.L10n.all.map { it.language }.toSet())
        // The APK keeps only these languages from the libraries' translations (androidResources.localeFilters).
        val gradle = listOf(File("build.gradle.kts"), File("app/build.gradle.kts")).first { it.isFile }.readText()
        val filters = Regex("""localeFilters\s*\+=\s*listOf\(([^)]*)\)""").find(gradle)!!.groupValues[1]
        assertEquals(declared, Regex(""""([^"]+)"""").findAll(filters).map { it.groupValues[1] }.toSet())
    }
}
