package org.dringg.phone.ui

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import org.dringg.app.core.contacts.*
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.ContactAvailability
import org.dringg.app.core.intents.IntentQueue
import org.dringg.app.core.intents.Store
import org.dringg.app.core.intents.Subscriber
import org.dringg.app.core.platform.IdGenerator
import java.io.InputStream
import java.util.concurrent.atomic.AtomicLong

data class ContactsUi(
    val rows: List<Contact> = emptyList(), val allContacts: List<Contact> = emptyList(), val total: Int = 0, val query: String = "",
    val loaded: Boolean = false, val busy: Boolean = false, val error: ContactError? = null,
    val draft: ContactDraft? = null, val editingId: Uuid? = null,
    val imported: ContactImportResult? = null, val exported: Boolean = false,
    val availability: Map<Uuid, ContactAvailability> = emptyMap(),
    /** The engine account the shown availability comes from (the call pickup leaves from it). */
    val presenceAccount: org.dringg.app.core.domain.AccountId? = null,
)

/** One state owner for the address book; blocking persistence and document I/O run on the serial intent queue. */
class ContactsController(private val queue: IntentQueue, repository: ContactsRepository, ids: IdGenerator, private val store: Store? = null) {
    private val model = ContactsModel(repository, ids)
    private val presence = ContactsPresence()
    // State changes may recover before the serial queue runs. Remember every invalidation so a recovered
    // account/network cannot retain an old watcher and resurrect its previously published availability.
    private val presenceRevision = AtomicLong()
    private var reconciledPresenceRevision = -1L
    @Volatile private var selected: Uuid? = null
    @Volatile private var active = false
    @Volatile private var closed = false
    private val _state = MutableStateFlow(ContactsUi())
    val state = _state.asStateFlow()
    private val stopEvents = store?.observeEvents { event ->
        if (event is Event.PresenceChanged && !closed) queue.submit {
            if (!closed) {
                val rows = syncPresence(publish = false)
                presence.receive(event)
                publishPresence(rows)
            }
        }
    }
    private val stopState = store?.observe(Subscriber { old, new ->
        val selection = selected
        if (old.engine != new.engine || old.network != new.network ||
            ContactsPresence.selectedAccount(old, selection) != ContactsPresence.selectedAccount(new, selection)) refreshPresence()
    })
    init { reload() }

    fun setPresenceActive(active: Boolean) {
        if (this.active == active || closed) return
        this.active = active
        refreshPresence()
    }
    fun selectAccount(id: Uuid?) {
        if (selected == id || closed) return
        selected = id
        refreshPresence()
    }
    private fun refreshPresence() {
        presenceRevision.incrementAndGet()
        _state.update { it.copy(availability = emptyMap()) }
        if (!closed) queue.submit { if (!closed) syncPresence() }
    }
    private fun syncPresence(precomputedRows: List<Contact>? = null, publish: Boolean = true): List<Contact> {
        val currentStore = store ?: return precomputedRows ?: emptyList()
        val revision = presenceRevision.get()
        if (revision != reconciledPresenceRevision) {
            presence.clear(currentStore)
            reconciledPresenceRevision = revision
        }
        val rows = precomputedRows ?: if (model.loaded) model.search(_state.value.query) else emptyList()
        presence.reconcile(currentStore, rows, selected, active && !closed)
        if (publish) publishPresence(rows)
        return rows
    }
    private fun publishPresence(precomputedRows: List<Contact>? = null) {
        _state.update { state ->
            val account = store?.let { ContactsPresence.selectedAccount(it.state, selected) }
            val source = precomputedRows ?: model.search(state.query)
            val visible = source.take(ContactsPresence.LIMIT).mapTo(HashSet()) { it.id }
            val current = active && !closed && reconciledPresenceRevision == presenceRevision.get()
            state.copy(availability = if (current) presence.statusesFor(account).filterKeys { it in visible } else emptyMap(),
                presenceAccount = if (current) account else null)
        }
    }
    fun close() {
        closed = true
        active = false
        stopEvents?.invoke()
        stopState?.invoke()
        _state.update { it.copy(availability = emptyMap()) }
        store?.let { queue.submit { presence.clear(it) } }
    }

    private fun job(block: () -> Unit) {
        if (_state.value.busy) return
        _state.update { it.copy(busy = true, error = null, imported = null, exported = false) }
        queue.submit {
            try { block() }
            catch (e: ContactsException) { _state.update { it.copy(error = e.reason) } }
            catch (_: Exception) { _state.update { it.copy(error = ContactError.Storage) } }
            finally {
                val all = if (model.loaded) model.contacts else emptyList()
                val rows = if (model.loaded) model.search(_state.value.query) else emptyList()
                syncPresence(rows)
                _state.update { it.copy(rows = rows, allContacts = all, total = model.contacts.size, loaded = model.loaded, busy = false) }
            }
        }
    }
    fun reload() = job { model.load() }
    fun search(query: String) {
        _state.update { it.copy(query = query, availability = emptyMap()) }
        queue.submit {
            val rows = if (model.loaded) model.search(_state.value.query) else emptyList()
            syncPresence(rows)
            _state.update { it.copy(rows = rows) }
        }
    }
    fun edit(contact: Contact?) {
        if (_state.value.busy || !_state.value.loaded) return
        _state.update { it.copy(draft = contact?.draft() ?: ContactDraft(), editingId = contact?.id, error = null, imported = null, exported = false) }
    }
    fun change(draft: ContactDraft) { if (!_state.value.busy) _state.update { it.copy(draft = draft, error = null) } }
    fun cancelEdit(): Boolean {
        if (_state.value.draft == null) return false
        if (!_state.value.busy) _state.update { it.copy(draft = null, editingId = null, error = null) }
        return true
    }
    fun save() {
        val state = _state.value
        val draft = state.draft ?: return
        job { model.save(state.editingId, draft); _state.update { it.copy(draft = null, editingId = null) } }
    }
    fun delete(id: Uuid) = job { model.delete(id) }
    fun importFrom(open: () -> InputStream) = job {
        val result = model.importCsv(FileContactsRepository.readUtf8(open()))
        _state.update { it.copy(imported = result) }
    }
    fun exportTo(write: (String) -> Unit) = job {
        write(model.exportCsv())
        _state.update { it.copy(exported = true) }
    }
    fun dismissError() { _state.update { it.copy(error = null) } }
}
