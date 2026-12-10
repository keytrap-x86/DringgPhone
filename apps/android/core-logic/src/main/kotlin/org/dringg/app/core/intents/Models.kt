package org.dringg.app.core.intents

import org.dringg.app.core.contacts.Contact
import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.i18n.Action
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.ErrorKind
import org.dringg.app.core.domain.HistoryEntry
import org.dringg.app.core.domain.PersistenceStatus
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.presentation.Dial
import org.dringg.app.core.presentation.HistoryRowPresentation
import org.dringg.app.core.presentation.Text
import org.dringg.app.core.presentation.TimeContext
import org.dringg.app.core.presentation.TransferPresentation
import org.dringg.app.core.state.AccountProfile
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.TransferMode
import java.util.Locale

/** What the pad keys do while a call is on the speaker: send tones to it, or build the number of a second call. */
enum class PadMode { Tones, Dial }

/**
 * State and actions of the Keypad screen (port of intents/dial_pad.rs and DialPadModel.swift). All rules are in [Dial].
 *
 * Thread-safe: text edits (no engine) may run on the main thread while engine work ([call], [press] in tone mode) runs on
 * the intent queue. The engine call itself is made outside the model's lock, so typing never waits for the engine.
 */
class DialPadModel {
    private val lock = Any()

    var text: String = ""
        get() = synchronized(lock) { field }
        set(value) = synchronized(lock) { field = value }

    /** Chosen account (profile id); falls back to the first registered one. */
    @Volatile var selectedProfile: Uuid? = null
    @Volatile var padMode: PadMode = PadMode.Tones

    @Volatile var error: PresentableError? = null
        private set
    @Volatile var placing: Boolean = false
        private set
    /** DTMF digits sent during the current call (display only). */
    var sentTones: String = ""
        get() = synchronized(lock) { field }
        private set(value) = synchronized(lock) { field = value }
    private var suppressNextZero = false

    fun dialable(s: AppState): List<AccountProfile> = s.dialableProfiles

    /** The account a call would use now. */
    fun effectiveProfile(s: AppState): AccountProfile? {
        val d = s.dialableProfiles
        return d.find { it.id == selectedProfile } ?: d.firstOrNull()
    }

    fun showsAccountSelector(s: AppState): Boolean = s.dialableProfiles.size > 1

    /** Pad keys send tones now (a call is on the speaker and the user did not choose to dial a new number). */
    fun padSendsTones(s: AppState): Boolean = Dial.dtmfTarget(s.audioFocusCall) != null && padMode == PadMode.Tones

    fun disabledReason(s: AppState): String? =
        Dial.callDisabledReason(s.engine, s.profiles.isNotEmpty(), s.dialableProfiles.isNotEmpty(), text, placing, s.liveCalls.size)

    fun textChanged(old: String, new: String) = synchronized(lock) {
        text = Dial.sanitiseChange(old, new)
        error = null
    }

    /** A pad key press: DTMF to the focused call while one is connected, otherwise appended to the field. */
    fun press(store: Store, key: Char) {
        val tone = synchronized(lock) {
            if (key == '0' && suppressNextZero) {
                suppressNextZero = false
                return
            }
            if (padSendsTones(store.state)) {
                if (!Dial.isDtmfCharacter(key)) return
                sentTones += key
                true
            } else {
                sentTones = ""
                text += key
                error = null
                false
            }
        }
        if (tone) store.sendDtmf(key.toString()) // a failure is shown by the global banner
    }

    /**
     * Long-press on 0 yields "+" (field only; "+" is not a DTMF character). The release of the key that follows must not
     * type "0": the UI calls [clearZeroSuppression] about a second later in case the release never arrives.
     */
    fun longPressZero(store: Store) = synchronized(lock) {
        suppressNextZero = true
        if (!padSendsTones(store.state)) text += '+'
    }

    fun clearZeroSuppression() = synchronized(lock) { suppressNextZero = false }

    fun backspace() = synchronized(lock) {
        if (text.isNotEmpty()) text = text.substring(0, text.offsetByCodePoints(text.length, -1))
    }

    fun clear() = synchronized(lock) {
        text = ""
        error = null
    }

    fun dismissError() { error = null }

    /**
     * Places the call. The core validates the destination; its error is shown inline ([error]), not as a banner. Returns
     * the new call id on success (the field is cleared; the UI switches to the Calls screen).
     */
    fun call(store: Store): CallId? {
        val (account, dest) = synchronized(lock) {
            val s = store.state
            if (disabledReason(s) != null) return null
            val account = effectiveProfile(s)?.engineId ?: return null
            placing = true
            error = null
            account to Dial.destination(text)
        }
        val r = store.placeCallOn(account, dest)
        synchronized(lock) {
            placing = false
            return when (r) {
                is IntentResult.Ok -> {
                    text = ""
                    sentTones = ""
                    r.value
                }
                is IntentResult.Err -> {
                    error = r.error
                    null
                }
            }
        }
    }
}

/**
 * One person in the transfer sheet's contact picker. The address book stores one number per entry, so entries that
 * share a name (ignoring case and surrounding spaces) are shown as one person with several numbers to choose from.
 */
data class TransferContact(
    /** The first entry's id: stable while the book is unchanged. */
    val id: Uuid,
    val name: String,
    /** The person's entries, in address-book order. Never empty. */
    val numbers: List<Contact>,
) {
    val needsNumberChoice: Boolean get() = numbers.size > 1

    companion object {
        /**
         * Groups `matches` (a search result) by name. A person appears when any of their entries matches, with every
         * number `book` holds for them, so the choice is never silently narrowed by the search text.
         */
        fun group(matches: List<Contact>, book: List<Contact>): List<TransferContact> {
            val byName = LinkedHashMap<String, MutableList<Contact>>()
            for (contact in book) {
                byName.getOrPut(key(contact.name)) { ArrayList() }.add(contact)
            }
            val seen = HashSet<String>()
            val people = ArrayList<TransferContact>()
            for (contact in matches) {
                val k = key(contact.name)
                if (!seen.add(k)) continue
                val numbers = byName[k] ?: continue
                val first = numbers.firstOrNull() ?: continue
                people.add(TransferContact(id = first.id, name = first.name, numbers = numbers.toList()))
            }
            return people
        }

        internal fun key(name: String): String = name.trim().lowercase(Locale.ROOT)

        /** "602" or "602 · Mobile": the first line of the entry's notes tells two numbers of one person apart. */
        fun numberLabel(entry: Contact): String {
            val firstLine = entry.notes.lineSequence().firstOrNull() ?: ""
            val note = Text.sanitize(firstLine, maxCharacters = 40)
            val address = Text.sanitize(entry.address, maxCharacters = 160)
            return if (note.isEmpty()) address else "$address \u00B7 $note"
        }
    }
}

/**
 * State of the transfer sheet: blind or supervised, to a typed destination or a picked contact. The destination
 * follows the dial field's input rules; the core validates it and its error is shown inline in the sheet.
 */
class TransferSheetModel(
    val call: CallId,
    remoteName: String,
    initialContacts: List<Contact> = emptyList(),
) {
    val remoteName: String = Text.sanitize(remoteName)
    @Volatile var destination: String = ""
    @Volatile var mode: TransferMode = TransferMode.Blind
        private set
    @Volatile var error: PresentableError? = null
        private set
    @Volatile var submitting: Boolean = false
        private set

    /** Search text of the contact picker. */
    @Volatile var contactQuery: String = ""
    /** The picked person, null while the destination is typed by hand. */
    @Volatile var selectedContact: TransferContact? = null
        private set
    /** The entry of [selectedContact] whose number is the destination. null until chosen when the person has several. */
    @Volatile var selectedNumberId: Uuid? = null
        private set
    /** Why the address book could not be loaded for the picker (typing a number still works). */
    @Volatile var contactsError: PresentableError? = null
        private set

    @Volatile private var allContacts: List<Contact> = initialContacts

    fun updateContacts(contacts: List<Contact>, error: PresentableError? = null) {
        allContacts = contacts
        contactsError = error
    }

    val hasContacts: Boolean get() = allContacts.isNotEmpty()

    private fun searchContacts(query: String): List<Contact> {
        val needle = query.trim().lowercase(Locale.ROOT)
        val phone = Dial.sanitisePaste(needle)
        return allContacts.filter { c ->
            needle.isEmpty() ||
                listOf(c.name, c.address, c.email, c.notes).any { it.lowercase(Locale.ROOT).contains(needle) } ||
                (phone.isNotEmpty() && phone != needle && c.address.lowercase(Locale.ROOT).contains(phone))
        }
    }

    private val matchingContacts: List<TransferContact>
        get() = TransferContact.group(searchContacts(contactQuery), allContacts)

    /**
     * People matching [contactQuery], capped at [CONTACT_LIMIT]. The picked person stays listed even when the search
     * text no longer matches, so the picker never shows a selection it does not list.
     */
    val contactChoices: List<TransferContact>
        get() {
            val list = matchingContacts.take(CONTACT_LIMIT).toMutableList()
            val sel = selectedContact
            if (sel != null && list.none { it.id == sel.id }) list.add(0, sel)
            return list
        }

    val contactChoicesTruncated: Boolean get() = matchingContacts.size > CONTACT_LIMIT

    fun setMode(newMode: TransferMode) {
        if (submitting || mode == newMode) return
        mode = newMode
        error = null
    }

    /** Picks a person (null: back to a typed destination). One number becomes the destination at once; with several the destination stays empty until [selectNumber]. */
    fun selectContact(id: Uuid?) {
        if (submitting) return
        if (id == null) {
            if (selectedContact != null) {
                selectedContact = null
                selectedNumberId = null
                destination = ""
                error = null
            }
            return
        }
        val person = contactChoices.firstOrNull { it.id == id } ?: return
        if (person == selectedContact) return
        selectedContact = person
        error = null
        if (person.needsNumberChoice) {
            selectedNumberId = null
            destination = ""
        } else {
            selectedNumberId = person.numbers[0].id
            destination = person.numbers[0].address
        }
    }

    /** Chooses which number of the picked person to transfer to. */
    fun selectNumber(id: Uuid?) {
        if (submitting) return
        val entry = selectedContact?.numbers?.firstOrNull { it.id == id } ?: return
        selectedNumberId = entry.id
        destination = entry.address
        error = null
    }

    private val selectedAddress: String?
        get() = selectedContact?.numbers?.firstOrNull { it.id == selectedNumberId }?.address

    /** Why Transfer is disabled, null when it can be submitted. */
    fun disabledReason(s: AppState): String? {
        val c = s.calls[call]?.takeIf { it.state == CallState.Active } ?: return L10n.s.callNoLongerActive
        if (s.supervisedTransfer != null) return L10n.s.supervisedTransferInProgress
        if (!TransferPresentation.canStart(c.transfer)) return L10n.s.transferInProgress
        if (Dial.destination(destination).isEmpty()) {
            if (selectedContact?.needsNumberChoice == true && selectedNumberId == null) return L10n.s.chooseNumberToUse
            return L10n.s.enterNumberOrAddress
        }
        if (submitting) return L10n.s.transferring
        return null
    }

    /**
     * The destination field changed. A picked contact's address is kept exactly as saved; anything else is the user
     * typing or pasting, which ends the contact selection.
     */
    fun destinationChanged(old: String, new: String) {
        if (selectedContact != null) {
            if (new == (selectedAddress ?: "")) {
                error = null
                return
            }
            selectedContact = null
            selectedNumberId = null
        }
        destination = Dial.sanitiseChange(old, new)
        error = null
    }

    /**
     * Asks the core to transfer. true when it accepted the request (the sheet closes; progress shows on the call). The
     * core's error (bad destination, wrong state) stays in [error].
     */
    fun submit(store: Store): Boolean {
        if (disabledReason(store.state) != null) return false
        submitting = true
        error = null
        val dest = Dial.destination(destination)
        val r = if (mode == TransferMode.Supervised) {
            store.beginSupervisedTransfer(call, dest)
        } else {
            store.transfer(call, dest)
        }
        submitting = false
        return when (r) {
            is IntentResult.Ok -> true
            is IntentResult.Err -> {
                error = r.error
                false
            }
        }
    }

    companion object {
        const val CONTACT_LIMIT = 64
    }
}

/**
 * The History screen's state (port of intents/history_model.rs and HistoryModel.swift): a read-through of the core's call
 * history. Only the pages that were loaded are held (newest first, [PAGE_SIZE] per page); nothing is mirrored into
 * [AppState]. Re-read when the core emits `HistoryChanged` ([needsReload]). Run it on the intent queue (it calls the engine).
 */
class HistoryModel {
    private val lock = Any()
    private var _entries: List<HistoryEntry> = emptyList()
    val entries: List<HistoryEntry> get() = synchronized(lock) { _entries }
    @Volatile var total: Int = 0
        private set
    /** The first read finished (successfully or not). */
    @Volatile var loaded: Boolean = false
        private set
    @Volatile var error: PresentableError? = null
        private set
    @Volatile private var callingBack = false

    fun dismissError() { error = null }
    val canLoadMore: Boolean get() = entries.size < total
    fun entry(id: Long): HistoryEntry? = entries.find { it.id == id }
    fun rows(ctx: TimeContext): List<HistoryRowPresentation> = entries.map { HistoryRowPresentation.make(it, ctx) }

    /** Re-reads the pages currently shown (at least the first page) and the total. */
    fun reload(store: Store): Unit = synchronized(lock) {
        if (!store.meta.persistence.isEnabled) {
            _entries = emptyList()
            total = 0
            loaded = true
            return
        }
        val limit = maxOf(_entries.size, PAGE_SIZE)
        when (val r = store.performResult(Action.LoadHistory) { it.history(0, limit) to it.historyCount() }) {
            is IntentResult.Ok -> {
                _entries = r.value.first
                total = r.value.second
                loaded = true
                error = null
            }
            is IntentResult.Err -> {
                loaded = true
                error = r.error
            }
        }
    }

    /** Paging on scroll: call when the row with `id` appears; loads the next page when it is (near) the last loaded row. Returns true if a load ran. */
    fun loadMoreIfNeeded(store: Store, after: Long): Boolean {
        val e = entries
        if (canLoadMore && e.takeLast(5).any { it.id == after }) {
            loadMore(store)
            return true
        }
        return false
    }

    fun loadMore(store: Store): Unit = synchronized(lock) {
        if (!canLoadMore || !store.meta.persistence.isEnabled) return
        val offset = _entries.size
        when (val r = store.performResult(Action.LoadHistory) { it.history(offset, PAGE_SIZE) }) {
            is IntentResult.Ok -> {
                val known = _entries.map { it.id }.toHashSet()
                if (r.value.isEmpty()) total = _entries.size // the table shrank; nothing more to load
                _entries = _entries + r.value.filter { it.id !in known }
            }
            is IntentResult.Err -> error = r.error
        }
    }

    /** Deletes one row in the core. The list is re-read (the core also emits HistoryChanged). */
    fun delete(store: Store, id: Long) {
        val r = store.performResult(Action.DeleteHistoryEntry) { it.deleteHistoryEntry(id) }
        if (r is IntentResult.Err && r.error.code != ErrorKind.NotFound) error = r.error
        reload(store)
    }

    fun clear(store: Store) {
        val r = store.performResult(Action.ClearHistory) { it.clearHistory() }
        if (r is IntentResult.Err) error = r.error
        reload(store)
    }

    /** Why a call back is not possible right now, null when it is. Same rules as the Keypad's Call button. */
    fun callBackDisabledReason(store: Store, e: HistoryEntry): String? {
        val s = store.state
        return Dial.callDisabledReason(s.engine, s.profiles.isNotEmpty(), s.dialableProfiles.isNotEmpty(), e.remoteUri, callingBack, s.liveCalls.size)
    }

    /** Calls the entry's remote party back through the same rules as the Keypad. Returns the new call id; errors in [error]. */
    fun callBack(store: Store, e: HistoryEntry): CallId? {
        callBackDisabledReason(store, e)?.let {
            error = PresentableError(L10n.s.callBackFailedTitle, it)
            return null
        }
        val s = store.state
        val profile = when (val r = accountForCallBack(e.accountUuid, s.profiles, s.dialableProfiles)) {
            is IntentResult.Ok -> r.value
            is IntentResult.Err -> {
                error = r.error
                return null
            }
        }
        val account = profile.engineId ?: return null
        callingBack = true
        error = null
        val r = store.placeCallOn(account, Dial.destination(e.remoteUri))
        callingBack = false
        return when (r) {
            is IntentResult.Ok -> r.value
            is IntentResult.Err -> {
                error = r.error
                null
            }
        }
    }

    companion object {
        const val PAGE_SIZE = 50

        /** Set when no database is open: the History screen explains that calls are not recorded. */
        fun unavailableReason(store: Store): String? = when (val p = store.meta.persistence) {
            is PersistenceStatus.Enabled -> null
            PersistenceStatus.Unknown -> L10n.s.historyEngineNotStarted
            PersistenceStatus.Disabled -> L10n.s.historyNotRecorded
            is PersistenceStatus.Unavailable ->
                L10n.s.historyDatabaseFailed(Text.sanitize(p.path), Text.sanitize(p.reason))
        }

        /** Follows `AppState.historyRevision` (the core emitted HistoryChanged). */
        fun needsReload(old: AppState, new: AppState): Boolean = old.historyRevision != new.historyRevision

        /**
         * The account a call back should use: the entry's own account when it still exists (it must be registered, else
         * the call would fail and silently using another account would surprise the user); when it was deleted or the entry
         * has none, the default account (the first registered one, as on the Keypad).
         */
        fun accountForCallBack(accountUuid: Uuid?, profiles: List<AccountProfile>, dialable: List<AccountProfile>): IntentResult<AccountProfile> {
            if (accountUuid != null) {
                val own = profiles.find { it.id == accountUuid }
                if (own != null) {
                    dialable.find { it.id == own.id }?.let { return IntentResult.Ok(it) }
                    return IntentResult.Err(
                        PresentableError(L10n.s.callBackFailedTitle, L10n.s.accountNotRegistered(Text.sanitize(own.settings.title))),
                    )
                }
            }
            return dialable.firstOrNull()?.let { IntentResult.Ok(it) }
                ?: IntentResult.Err(PresentableError(L10n.s.callBackFailedTitle, L10n.s.noAccountRegistered))
        }
    }
}

/** What the user did with a notification (incoming-call notification: a later task; the routing is ready). */
sealed class NotificationAction {
    data class Answer(val call: CallId) : NotificationAction()
    data class Decline(val call: CallId) : NotificationAction()
    data object Open : NotificationAction()
}

/** What the UI must do after a notification action was routed. */
enum class NotificationRoute { Done, ShowCalls }

/** Answer / Decline run the intents; a tap on the body asks the UI to show the Calls screen. */
fun Store.handleNotificationAction(action: NotificationAction): NotificationRoute = when (action) {
    is NotificationAction.Answer -> { answer(action.call); NotificationRoute.Done }
    is NotificationAction.Decline -> { hangUp(action.call); NotificationRoute.Done }
    NotificationAction.Open -> NotificationRoute.ShowCalls
}
