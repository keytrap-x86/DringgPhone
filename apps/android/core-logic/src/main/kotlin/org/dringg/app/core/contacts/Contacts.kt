package org.dringg.app.core.contacts

import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.IdGenerator
import org.dringg.app.core.presentation.Dial
import java.util.Locale

data class Contact(val id: Uuid, val name: String, val address: String, val email: String = "", val notes: String = "") {
    fun draft() = ContactDraft(name, address, email, notes)
}
data class ContactDraft(val name: String = "", val address: String = "", val email: String = "", val notes: String = "")
data class ContactImportResult(val imported: Int, val skipped: Int)
enum class ContactError { NotLoaded, Name, Address, Email, Notes, Duplicate, Missing, Limit, TooLarge, Csv, Storage }
class ContactsException(val reason: ContactError, cause: Throwable? = null) : Exception(reason.name, cause)

interface ContactsRepository {
    fun load(): List<Contact>
    /** Save the entire list or throw, leaving the previous list intact. */
    fun save(contacts: List<Contact>)
}
class MemoryContactsRepository : ContactsRepository {
    private var contacts = emptyList<Contact>()
    @Synchronized override fun load() = contacts.toList()
    @Synchronized override fun save(contacts: List<Contact>) { this.contacts = contacts.toList() }
}

/** Access from the app's serial intent queue. A failed load disables writes until a successful retry. */
class ContactsModel(private val repository: ContactsRepository, private val ids: IdGenerator) {
    private class SearchKey(val name: String, val address: String, val email: String, val notes: String)

    var loaded = false; private set
    var contacts: List<Contact> = emptyList(); private set
    private var searchIndex: List<SearchKey> = emptyList()

    fun load() {
        loaded = false
        val next = repository.load()
        ContactsCsv.validateBook(next)
        applyOrdered(sorted(next))
        loaded = true
    }
    fun search(query: String): List<Contact> {
        val needle = query.trim().lowercase(Locale.ROOT)
        if (needle.isEmpty()) return contacts.toList()
        val phone = Dial.sanitisePaste(needle)
        val checkPhone = phone.isNotEmpty() && phone != needle
        val out = ArrayList<Contact>()
        for (i in contacts.indices) {
            val key = searchIndex[i]
            if (key.name.contains(needle) ||
                key.address.contains(needle) ||
                key.email.contains(needle) ||
                key.notes.contains(needle) ||
                (checkPhone && key.address.contains(phone))
            ) {
                out.add(contacts[i])
            }
        }
        return out
    }
    fun save(id: Uuid?, draft: ContactDraft): Contact {
        requireLoaded()
        val d = ContactsCsv.validate(draft)
        if (id != null && contacts.none { it.id == id }) fail(ContactError.Missing)
        if (contacts.any { it.id != id && ContactsCsv.addressKey(it.address) == ContactsCsv.addressKey(d.address) }) fail(ContactError.Duplicate)
        val c = Contact(id ?: freshId(contacts), d.name, d.address, d.email, d.notes)
        commit(if (id == null) contacts + c else contacts.map { if (it.id == id) c else it })
        return c
    }
    fun delete(id: Uuid) {
        requireLoaded()
        if (contacts.none { it.id == id }) fail(ContactError.Missing)
        commit(contacts.filterNot { it.id == id })
    }
    fun importCsv(text: String): ContactImportResult {
        requireLoaded()
        val drafts = ContactsCsv.import(text)
        val next = contacts.toMutableList()
        val keys = contacts.mapTo(HashSet(contacts.size + drafts.size)) { ContactsCsv.addressKey(it.address) }
        val existingIds = contacts.mapTo(HashSet(contacts.size + drafts.size)) { it.id }
        var skipped = 0
        for (d in drafts) {
            if (!keys.add(ContactsCsv.addressKey(d.address))) { skipped++; continue }
            next += Contact(freshId(existingIds), d.name, d.address, d.email, d.notes)
        }
        if (next.size != contacts.size) commit(next)
        return ContactImportResult(drafts.size - skipped, skipped)
    }
    fun exportCsv(): String { requireLoaded(); return ContactsCsv.export(contacts) }
    private fun freshId(existing: List<Contact>): Uuid = freshId(existing.mapTo(HashSet(existing.size)) { it.id })
    private fun freshId(existingIds: MutableSet<Uuid>): Uuid {
        repeat(100) { val id = ids.newUuid(); if (existingIds.add(id)) return id }
        fail(ContactError.Storage)
    }
    private fun requireLoaded() { if (!loaded) fail(ContactError.NotLoaded) }
    private fun sorted(rows: List<Contact>) = rows.sortedWith(compareBy({ it.name.lowercase(Locale.ROOT) }, { it.address }, { it.id }))
    private fun applyOrdered(ordered: List<Contact>) {
        contacts = ordered
        searchIndex = ordered.map {
            SearchKey(
                name = it.name.lowercase(Locale.ROOT),
                address = it.address.lowercase(Locale.ROOT),
                email = it.email.lowercase(Locale.ROOT),
                notes = it.notes.lowercase(Locale.ROOT),
            )
        }
    }
    private fun commit(next: List<Contact>) {
        ContactsCsv.validateBook(next)
        val ordered = sorted(next)
        repository.save(ordered)
        applyOrdered(ordered)
    }
}

private fun fail(reason: ContactError): Nothing = throw ContactsException(reason)

/** Shared UTF-8 interchange: name,address,email,notes; private storage adds a version and stable id column. */
object ContactsCsv {
    const val MAX_BYTES = 5 * 1024 * 1024
    const val MAX_STORAGE_BYTES = 8 * 1024 * 1024
    const val MAX_CONTACTS = 10_000
    private const val HEADER = "# dringg-contacts 1\n"
    private val columns = listOf("name", "address", "email", "notes")

    fun validate(draft: ContactDraft): ContactDraft {
        val raw = draft.address.trim()
        if (raw.isEmpty() || raw.toByteArray(Charsets.UTF_8).size > 1024 || raw.any(Char::isISOControl)) fail(ContactError.Address)
        val d = draft.copy(name = draft.name.trim(), address = Dial.sanitisePaste(raw), email = draft.email.trim())
        fun bytes(s: String) = s.toByteArray(Charsets.UTF_8).size
        fun controls(s: String) = s.any(Char::isISOControl)
        if (d.name.isBlank() || bytes(d.name) > 256 || controls(d.name)) fail(ContactError.Name)
        if (d.address.isBlank() || bytes(d.address) > 1024 || controls(d.address) || d.address.any(Char::isWhitespace) || d.address.any { it in "<>\"" }) fail(ContactError.Address)
        if (bytes(d.email) > 320 || controls(d.email) || d.email.any(Char::isWhitespace)) fail(ContactError.Email)
        if (bytes(d.notes) > 4096 || d.notes.any { it.isISOControl() && it !in "\r\n\t" }) fail(ContactError.Notes)
        return d
    }
    fun addressKey(address: String): String {
        var a = Dial.sanitisePaste(address)
        val lower = a.lowercase(Locale.ROOT)
        val scheme = when { lower.startsWith("sips:") -> "sips:"; lower.startsWith("sip:") -> "sip:"; else -> "" }
        if (lower.startsWith("sip:") || lower.startsWith("sips:")) a = a.substringAfter(':')
        val at = a.lastIndexOf('@')
        if (at >= 0) {
            val hostEnd = a.indexOfAny(charArrayOf(';', '?'), at + 1).let { if (it < 0) a.length else it }
            return scheme.ifEmpty { "sip:" } + a.substring(0, at + 1) + a.substring(at + 1, hostEnd).lowercase(Locale.ROOT) + a.substring(hostEnd)
        }
        return if (scheme.isNotEmpty()) scheme + a else if (lower.startsWith("tel:")) Dial.sanitisePaste(a.substring(4)) else a
    }
    fun validateBook(rows: List<Contact>) {
        if (rows.size > MAX_CONTACTS) fail(ContactError.Limit)
        val ids = HashSet<Uuid>(rows.size)
        val addresses = HashSet<String>(rows.size)
        var csvBytes = 26 // "name,address,email,notes\r\n"
        for (c in rows) {
            val d = c.draft()
            if (validate(d) != d) fail(ContactError.Storage)
            if (!ids.add(c.id) || !addresses.add(addressKey(c.address))) fail(ContactError.Storage)
            csvBytes += 13 + utf8CsvFieldSize(c.name) + utf8CsvFieldSize(c.address) +
                utf8CsvFieldSize(c.email) + utf8CsvFieldSize(c.notes)
        }
        if (csvBytes > MAX_BYTES) fail(ContactError.TooLarge)
    }

    private fun utf8CsvFieldSize(s: String): Int {
        var quotes = 0
        for (i in 0 until s.length) if (s[i] == '"') quotes++
        return s.toByteArray(Charsets.UTF_8).size + quotes
    }
    fun import(text: String): List<ContactDraft> {
        if (text.toByteArray(Charsets.UTF_8).size > MAX_BYTES) fail(ContactError.TooLarge)
        val rows = parse(text.removePrefix("\uFEFF"))
        if (rows.isEmpty()) fail(ContactError.Csv)
        val headers = rows.first().map { raw ->
            when (val h = raw.trim().lowercase(Locale.ROOT)) {
                "phone", "number", "phone number", "sip", "sip address" -> "address"
                else -> h
            }
        }
        if ("name" !in headers || "address" !in headers || headers.any(String::isEmpty) || headers.toSet().size != headers.size) fail(ContactError.Csv)
        return rows.drop(1).map { row ->
            if (row.size != headers.size) fail(ContactError.Csv)
            fun field(key: String) = headers.indexOf(key).let { if (it < 0) "" else row[it] }
            validate(ContactDraft(field("name"), field("address"), field("email"), field("notes")))
        }.also { if (it.size > MAX_CONTACTS) fail(ContactError.Limit) }
    }
    fun export(rows: List<Contact>): String = encode(listOf(columns) + rows.map { listOf(it.name, it.address, it.email, it.notes) })
    fun encodeStorage(rows: List<Contact>): String = HEADER + encode(listOf(listOf("id") + columns) + rows.map { listOf(it.id.toString(), it.name, it.address, it.email, it.notes) })
    fun decodeStorage(text: String): List<Contact> {
        if (!text.startsWith(HEADER) || text.toByteArray(Charsets.UTF_8).size > MAX_STORAGE_BYTES) fail(ContactError.Storage)
        val rows = parse(text.removePrefix(HEADER))
        if (rows.firstOrNull() != listOf("id") + columns) fail(ContactError.Storage)
        return rows.drop(1).map { row ->
            if (row.size != 5) fail(ContactError.Storage)
            Contact(Uuid.parse(row[0]) ?: fail(ContactError.Storage), row[1], row[2], row[3], row[4])
        }.also(::validateBook)
    }
    private fun encode(rows: List<List<String>>) = rows.joinToString("") { row -> row.joinToString(",") { "\"${it.replace("\"", "\"\"")}\"" } + "\r\n" }
    private fun parse(text: String): List<List<String>> {
        val rows = mutableListOf<List<String>>()
        val row = mutableListOf<String>()
        val field = StringBuilder()
        var quoted = false
        var closed = false
        var started = false
        var i = 0
        fun endField() { if (row.size >= 64) fail(ContactError.Csv); row += field.toString(); field.setLength(0); closed = false; started = false }
        fun endRow() { endField(); rows += row.toList(); row.clear(); if (rows.size > MAX_CONTACTS + 1) fail(ContactError.Limit) }
        while (i < text.length) {
            val c = text[i++]
            if (c == '\u0000') fail(ContactError.Csv)
            if (quoted) {
                if (c == '"') {
                    if (i < text.length && text[i] == '"') { field.append('"'); i++ } else { quoted = false; closed = true }
                } else field.append(c)
            } else when {
                c == ',' -> endField()
                c == '\r' || c == '\n' -> { if (c == '\r' && i < text.length && text[i] == '\n') i++; if (started || closed || field.isNotEmpty() || row.isNotEmpty()) endRow() }
                closed -> fail(ContactError.Csv)
                c == '"' && !started -> { quoted = true; started = true }
                c == '"' -> fail(ContactError.Csv)
                else -> { field.append(c); started = true }
            }
        }
        if (quoted) fail(ContactError.Csv)
        if (started || closed || field.isNotEmpty() || row.isNotEmpty()) endRow()
        return rows
    }
}
