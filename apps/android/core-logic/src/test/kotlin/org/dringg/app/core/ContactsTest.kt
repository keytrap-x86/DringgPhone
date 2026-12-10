package org.dringg.app.core

import org.dringg.app.core.contacts.*
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.IdGenerator
import org.junit.Assert.*
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.File
import java.nio.file.Files

class ContactsTest {
    private class Repo : ContactsRepository {
        var rows = emptyList<Contact>()
        var failRead = false
        var failWrite = false
        override fun load(): List<Contact> { if (failRead) throw ContactsException(ContactError.Storage); return rows }
        override fun save(contacts: List<Contact>) { if (failWrite) throw ContactsException(ContactError.Storage); rows = contacts.toList() }
    }
    private fun model(repo: ContactsRepository = MemoryContactsRepository()): ContactsModel {
        var id = 1L
        return ContactsModel(repo, IdGenerator { Uuid.of(id++) }).apply { load() }
    }
    private fun failure(reason: ContactError, action: () -> Unit) {
        val error = assertThrows(ContactsException::class.java) { action() }
        assertEquals(reason, error.reason)
    }
    private fun fixture(name: String): String {
        val root = generateSequence(File(".").canonicalFile) { it.parentFile }.first { File(it, "tests/fixtures/contacts/$name").isFile }
        return File(root, "tests/fixtures/contacts/$name").readText()
    }
    @Test fun createEditDeleteAndSearchPreserveIds() {
        val repo = Repo()
        val m = model(repo)
        val a = m.save(null, ContactDraft(" Alice ", "+33 (1) 23-45", "alice@example.com", " Support\n "))
        assertEquals("+3312345", a.address)
        assertEquals(" Support\n ", a.notes)
        assertEquals(listOf(a), m.search("SUPPORT"))
        assertEquals(listOf(a), m.search("(1) 23-45"))
        val edited = m.save(a.id, a.draft().copy(name = "Alice Cooper"))
        assertEquals(a.id, edited.id)
        assertEquals(edited, model(repo).contacts.single())
        m.delete(a.id)
        assertTrue(repo.rows.isEmpty())
    }
    @Test fun sharedCsvFixtureRoundtripsAndReimportSkipsDuplicates() {
        val m = model()
        assertEquals(ContactImportResult(3, 0), m.importCsv(fixture("portable.csv")))
        assertEquals("+33123456789", m.contacts.first { it.name.startsWith("Élodie") }.address)
        assertTrue(m.contacts.first { it.name.startsWith("Élodie") }.notes.contains("Second line with \"quotes\""))
        assertEquals(ContactImportResult(0, 3), m.importCsv(fixture("portable.csv")))
        val other = model()
        other.importCsv(m.exportCsv())
        assertEquals(m.contacts.map { it.draft() }, other.contacts.map { it.draft() })
        assertEquals(m.contacts, ContactsCsv.decodeStorage(ContactsCsv.encodeStorage(m.contacts)))
    }
    @Test fun failedImportAndPersistenceLeaveExistingBookUntouched() {
        val repo = Repo()
        val m = model(repo)
        val a = m.save(null, ContactDraft("Alice", "600"))
        assertThrows(ContactsException::class.java) { m.importCsv(fixture("malformed.csv")) }
        assertEquals(listOf(a), m.contacts)
        repo.failWrite = true
        failure(ContactError.Storage) { m.save(a.id, a.draft().copy(name = "Changed")) }
        failure(ContactError.Storage) { m.delete(a.id) }
        failure(ContactError.Storage) { m.importCsv("name,address\nBob,700\n") }
        assertEquals(listOf(a), m.contacts)
        assertEquals(listOf(a), repo.rows)
        repo.failRead = true
        failure(ContactError.Storage) { m.load() }
        assertFalse(m.loaded)
        failure(ContactError.NotLoaded) { m.delete(a.id) }
        assertEquals(listOf(a), repo.rows)
    }
    @Test fun sipUsersAndParametersRemainCaseSensitiveButHostAndSchemeDoNot() {
        val m = model()
        m.save(null, ContactDraft("Alice", "sip:Alice@EXAMPLE.com;tag=Case"))
        failure(ContactError.Duplicate) { m.save(null, ContactDraft("Duplicate", "SIP:Alice@example.com;tag=Case")) }
        m.save(null, ContactDraft("User case", "sip:alice@example.com;tag=Case"))
        m.save(null, ContactDraft("Parameter case", "sip:Alice@example.com;tag=case"))
        m.save(null, ContactDraft("Tel", "tel:+3312345"))
        failure(ContactError.Duplicate) { m.save(null, ContactDraft("Phone", "+33 12345")) }
        m.save(null, ContactDraft("Extension", "support"))
    }
    @Test fun csvRequiresUniqueHeadersAndCompleteRecords() {
        for (csv in listOf("", "name,name,address\na,b,c", "name,address,\na,b,c", "name,address\nAlice", "name,address\nAlice,600,extra", "name,address\n\"Alice,600", "name,address\n\"Alice\"x,600", "name,address\n,", "name,address\n\"\",\"\"")) {
            assertThrows(csv, ContactsException::class.java) { model().importCsv(csv) }
        }
        assertEquals(ContactImportResult(1, 0), model().importCsv("\uFEFFname,phone,notes\r\nAlice,600,\"a\r\nb\"\r\n\r\n"))
        assertEquals(ContactImportResult(0, 0), model().importCsv("name,address\n"))
        failure(ContactError.Csv) { model().importCsv((1..100).joinToString(",") { "field$it" }) }
    }
    @Test fun invalidInputsAndOversizedFilesAreRejected() {
        failure(ContactError.Name) { model().save(null, ContactDraft("", "600")) }
        failure(ContactError.Address) { model().save(null, ContactDraft("Alice", "60\n0")) }
        failure(ContactError.Email) { model().save(null, ContactDraft("Alice", "600", "a b@example.com")) }
        failure(ContactError.TooLarge) { FileContactsRepository.readUtf8(ByteArrayInputStream(ByteArray(20)), 10) }
        failure(ContactError.Csv) { FileContactsRepository.readUtf8(ByteArrayInputStream(byteArrayOf(0xc3.toByte(), 0x28))) }
    }
    @Test fun filePersistenceReloadsAndCorruptionDoesNotGetReplaced() {
        val dir = Files.createTempDirectory("dringg-contacts-test").toFile()
        val file = File(dir, "contacts.csv")
        try {
            val m = model(FileContactsRepository(file))
            val a = m.save(null, ContactDraft("Alice", "600"))
            assertEquals(listOf(a), model(FileContactsRepository(file)).contacts)
            m.save(a.id, a.draft().copy(notes = "Updated"))
            assertEquals("Updated", model(FileContactsRepository(file)).contacts.single().notes)
            file.writeText("broken")
            assertThrows(ContactsException::class.java) { m.load() }
            failure(ContactError.NotLoaded) { m.save(null, ContactDraft("Bob", "700")) }
            assertEquals("broken", file.readText())
        } finally { file.delete(); dir.delete() }
    }
    @Test fun searchIndexStaysConsistentAcrossUnicodePhoneAndMutations() {
        val repo = Repo()
        val m = model(repo)
        assertTrue(m.search("").isEmpty())
        assertTrue(m.search("   ").isEmpty())

        val elodie = m.save(null, ContactDraft("Élodie", "+33 (1) 23-45", "Elodie@Example.ORG", "Support équipe"))
        val bob = m.save(null, ContactDraft("Bob", "(555) 123-4567", "bob@example.com", "Sales"))

        assertEquals(2, m.search("").size)
        assertEquals(2, m.search("   ").size)
        assertEquals(listOf(elodie), m.search("éLO"))
        assertEquals(listOf(elodie), m.search("ÉQUIPE"))
        assertEquals(listOf(elodie), m.search("(1) 23-45"))
        assertEquals(listOf(elodie), m.search("+33 (1) 23-45"))
        assertEquals(listOf(bob), m.search("555-123-4567"))
        assertTrue(m.search("no-match").isEmpty())

        val updated = m.save(elodie.id, ContactDraft("Zara Updated", "+44 (20) 7946-0958", "zara@newdomain.io", "Updated"))
        assertTrue(m.search("éLO").isEmpty())
        assertEquals(listOf(updated), m.search("zara"))
        assertEquals(listOf(updated), m.search("+44 (20) 7946"))

        assertEquals(ContactImportResult(1, 0), m.importCsv("name,address,email,notes\r\nCharlie,+1 (800) 555-0199,charlie@corp.test,VIP\r\n"))
        assertEquals(1, m.search("charlie").size)
        assertEquals(1, m.search("(800) 555-0199").size)
        assertEquals(1, m.search("vip").size)

        repo.failWrite = true
        failure(ContactError.Storage) { m.save(bob.id, ContactDraft("Rolled Back", "999")) }
        repo.failWrite = false
        assertTrue(m.search("rolled back").isEmpty())
        assertEquals(listOf(bob), m.search("555-123-4567"))

        m.delete(bob.id)
        assertTrue(m.search("bob").isEmpty())

        val reloaded = model(repo)
        assertEquals(listOf(updated), reloaded.search("zara"))
        assertEquals(1, reloaded.search("(800) 555-0199").size)
    }
}
