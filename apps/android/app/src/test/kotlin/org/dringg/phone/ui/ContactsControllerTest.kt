package org.dringg.phone.ui

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import org.dringg.app.core.contacts.*
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.intents.IntentQueue
import org.dringg.app.core.platform.IdGenerator
import org.junit.Assert.*
import org.junit.Test
import java.io.ByteArrayInputStream
import java.util.concurrent.atomic.AtomicLong

class ContactsControllerTest {
    private fun await(predicate: () -> Boolean) {
        val end = System.currentTimeMillis() + 5000
        while (!predicate()) { if (System.currentTimeMillis() > end) fail("timed out"); Thread.sleep(5) }
    }
    @Test fun controllerPersistsCrudAndExportsWholeBookWhileFiltered() {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val queue = IntentQueue(scope, Dispatchers.IO)
        val repo = MemoryContactsRepository()
        val next = AtomicLong(1)
        val c = ContactsController(queue, repo, IdGenerator { Uuid.of(next.getAndIncrement()) })
        try {
            await { c.state.value.loaded && !c.state.value.busy }
            c.edit(null)
            c.change(ContactDraft("Alice", "600"))
            c.save()
            await { !c.state.value.busy && c.state.value.total == 1 }
            assertNull(c.state.value.draft)
            assertEquals("Alice", repo.load().single().name)
            c.importFrom { ByteArrayInputStream("name,address\nBob,700\nAlice,600\n".toByteArray()) }
            await { !c.state.value.busy && c.state.value.imported != null }
            assertEquals(ContactImportResult(1, 1), c.state.value.imported)
            c.search("Alice")
            await { c.state.value.rows.size == 1 }
            var csv = ""
            c.exportTo { csv = it }
            await { c.state.value.exported && !c.state.value.busy }
            assertEquals(2, ContactsCsv.import(csv).size)
            val alice = repo.load().first { it.name == "Alice" }
            c.edit(alice)
            c.change(alice.draft().copy(name = "Cancelled"))
            c.cancelEdit()
            assertEquals("Alice", repo.load().first { it.id == alice.id }.name)
            c.delete(alice.id)
            await { !c.state.value.busy && c.state.value.total == 1 }
            assertTrue(c.state.value.rows.isEmpty())
        } finally { queue.close(); scope.cancel() }
    }
    @Test fun failedLoadAndMalformedImportShowErrorsWithoutWriting() {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val queue = IntentQueue(scope, Dispatchers.IO)
        var readsFail = true
        var saves = 0
        val repo = object : ContactsRepository {
            override fun load(): List<Contact> { if (readsFail) throw ContactsException(ContactError.Storage); return emptyList() }
            override fun save(contacts: List<Contact>) { saves++ }
        }
        val c = ContactsController(queue, repo, IdGenerator { Uuid.of(1) })
        try {
            await { !c.state.value.busy }
            assertEquals(ContactError.Storage, c.state.value.error)
            c.edit(null)
            assertNull(c.state.value.draft)
            readsFail = false
            c.reload()
            await { c.state.value.loaded && !c.state.value.busy }
            c.importFrom { ByteArrayInputStream("name,address\nAlice,600\n\"broken".toByteArray()) }
            await { !c.state.value.busy }
            assertEquals(ContactError.Csv, c.state.value.error)
            assertEquals(0, saves)
            assertEquals(0, c.state.value.total)
        } finally { queue.close(); scope.cancel() }
    }
}
