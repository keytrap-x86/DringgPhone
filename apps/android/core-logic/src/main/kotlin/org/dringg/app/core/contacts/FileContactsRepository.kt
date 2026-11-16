package org.dringg.app.core.contacts

import java.io.File
import java.io.FileOutputStream
import java.nio.ByteBuffer
import java.nio.charset.CodingErrorAction
import java.nio.file.Files
import java.nio.file.StandardCopyOption

/** App-private local file. A malformed/unreadable file is never treated as an empty book. */
class FileContactsRepository(private val file: File) : ContactsRepository {
    override fun load(): List<Contact> = io {
        if (!file.exists()) emptyList() else ContactsCsv.decodeStorage(readUtf8(file.inputStream(), ContactsCsv.MAX_STORAGE_BYTES))
    }
    override fun save(contacts: List<Contact>) = io {
        ContactsCsv.validateBook(contacts)
        val parent = file.absoluteFile.parentFile ?: throw ContactsException(ContactError.Storage)
        if (!parent.isDirectory && !parent.mkdirs()) throw ContactsException(ContactError.Storage)
        val temp = File.createTempFile(".contacts-", ".tmp", parent)
        try {
            FileOutputStream(temp).use { out -> out.write(ContactsCsv.encodeStorage(contacts).toByteArray(Charsets.UTF_8)); out.fd.sync() }
            Files.move(temp.toPath(), file.toPath(), StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING)
            Unit
        } finally { temp.delete() }
    }
    private fun <T> io(block: () -> T): T = try { block() } catch (e: ContactsException) { throw e } catch (e: Exception) { throw ContactsException(ContactError.Storage, e) }

    companion object {
        /** Bounded strict UTF-8 for both app-private storage and user-selected documents. Closes the input. */
        fun readUtf8(input: java.io.InputStream, limit: Int = ContactsCsv.MAX_BYTES): String = input.use {
            val out = java.io.ByteArrayOutputStream()
            val buffer = ByteArray(8192)
            while (out.size() <= limit) {
                val count = it.read(buffer, 0, minOf(buffer.size, limit + 1 - out.size()))
                if (count < 0) break
                out.write(buffer, 0, count)
            }
            val bytes = out.toByteArray()
            if (bytes.size > limit) throw ContactsException(ContactError.TooLarge)
            try { Charsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT).onUnmappableCharacter(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(bytes)).toString() }
            catch (e: Exception) { throw ContactsException(ContactError.Csv, e) }
        }
    }
}
