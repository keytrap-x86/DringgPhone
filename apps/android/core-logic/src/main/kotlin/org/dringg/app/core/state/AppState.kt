package org.dringg.app.core.state

import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.SrtpMode
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Transport
import org.dringg.app.core.domain.TransferPhase
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.MAX_CALLS
import org.dringg.app.core.platform.NetworkStatus

/** Account configuration minus the password. The state never retains secrets. */
data class AccountSummary(
    val username: String,
    val domain: String,
    val displayName: String?,
    val authUsername: String?,
    val outboundProxy: String?,
    val transport: Transport,
    val srtp: SrtpMode,
    val registrationExpirySeconds: Int,
    val srtpAllowInsecureSignaling: Boolean,
) {
    /** "user@domain", or the display name when set. */
    val title: String get() = displayName?.takeIf { it.isNotEmpty() } ?: "$username@$domain"

    companion object {
        fun from(c: AccountConfiguration) = AccountSummary(
            c.username, c.domain, c.displayName, c.authUsername, c.outboundProxy, c.transport, c.srtp,
            c.registrationExpirySeconds, c.srtpAllowInsecureSignaling,
        )
    }
}

data class AccountState(
    val id: AccountId,
    /** null until `addAccount` returned (events may arrive earlier) or when the id is unknown to the app. */
    val config: AccountSummary? = null,
    val registration: RegistrationState = RegistrationState.Unregistered,
    val lastSipStatus: Int = 0,
    val lastReason: String = "",
)

/** An incoming call that ended while it was ringing without the user answering or declining it. */
data class MissedCall(val id: CallId, val account: AccountId?, val remoteUri: String, val time: Timestamp)

/** A saved account (non-secret settings) and its link to the running engine. */
data class AccountProfile(
    val settings: StoredAccount,
    /** null while the account is not known to the engine (password required, engine error, engine not running). */
    val engineId: AccountId? = null,
    /** The password was saved but the secret store has no usable item: the user must enter it again. */
    val passwordRequired: Boolean = false,
    /** Why the account could not be handed to the engine, if that failed. */
    val engineError: String? = null,
) {
    val id: Uuid get() = settings.id
}

sealed class EngineStatus {
    data object Starting : EngineStatus()
    data object Running : EngineStatus()
    data class Failed(val error: PresentableError) : EngineStatus()
    data object Stopped : EngineStatus()
}

/**
 * State of the sound device as the core last reported it. `Closed` and "never reported" are the same ([Idle]); the
 * notice shown to the user is derived from this together with the live calls, so a stale `Failed` never shows without a
 * call.
 */
sealed class AudioStatus {
    data object Idle : AudioStatus()
    data object Opening : AudioStatus()
    data object Open : AudioStatus()
    data class Failed(val reason: String) : AudioStatus()
    /** App-controlled audio session only (not used on Android): shown like [Opening]. */
    data object WaitingForSession : AudioStatus()
}

/** How a transfer is carried out: blind (immediate REFER) or supervised (consult then RFC 3891 REFER with Replaces). */
enum class TransferMode { Blind, Supervised }

/** Lifecycle phase of an in-flight supervised (attended) transfer consultation. */
enum class SupervisedTransferPhase { Dialing, Ready, Transferring, Failed }

/** State of an active supervised transfer session (matches Apple SupervisedTransfer). */
data class SupervisedTransfer(
    val id: Long,
    val sourceId: CallId,
    val consultationId: CallId? = null,
    val destination: String,
    val phase: SupervisedTransferPhase = SupervisedTransferPhase.Dialing,
    val isBusy: Boolean = true,
    val pendingHangup: Boolean = false,
) {
    val canComplete: Boolean get() = phase == SupervisedTransferPhase.Ready && !isBusy
    val canCancel: Boolean get() = phase != SupervisedTransferPhase.Transferring && !isBusy
}

/**
 * Everything the views read. An immutable value: the reducer and the bookkeeping functions below return new states.
 * No passwords, ever.
 */
data class AppState(
    val accounts: Map<AccountId, AccountState> = emptyMap(),
    val calls: Map<CallId, CallInfo> = emptyMap(),
    val engine: EngineStatus = EngineStatus.Starting,
    val lastError: PresentableError? = null,
    /** Whether the device has a usable network path (Online until a path report says otherwise). */
    val network: NetworkStatus = NetworkStatus.Online,
    /** Saved accounts in creation order. Never holds passwords. */
    val profiles: List<AccountProfile> = emptyList(),
    /** Missed incoming calls not yet seen by the user (badge). Capped; cleared when the Calls view is shown. */
    val missedCalls: List<MissedCall> = emptyList(),
    /** Accounts removed by the user; late registration events for them are ignored. */
    internal val removedAccounts: Set<AccountId> = emptySet(),
    internal val nextSequence: Long = 0,
    /**
     * The call connected to the sound device (the core's "focused" call), derived by the reducer from the media events: a
     * call takes the focus when its media becomes ACTIVE from nothing or from local hold. Cleared when that call ends and
     * never moves by itself.
     */
    val audioFocus: CallId? = null,
    val audio: AudioStatus = AudioStatus.Idle,
    /** Bumped by `Event.AudioDevicesChanged`. */
    val audioDevicesRevision: Long = 0,
    /** Bumped by `Event.HistoryChanged`; the history model re-reads the pages it shows when it changes. */
    val historyRevision: Long = 0,
    /** Active supervised (attended) transfer session, if any. */
    val supervisedTransfer: SupervisedTransfer? = null,
    /** Calls dismissed from the UI; retained so supervised-transfer reconciliation knows a consultation ended. */
    internal val retiredCalls: Set<CallId> = emptySet(),
) {
    /** Accounts in id order (ids are assigned increasingly by the core). */
    val accountList: List<AccountState> get() = accounts.values.sortedBy { it.id }

    /** Profiles that can place calls right now: known to the engine and registered. */
    val dialableProfiles: List<AccountProfile>
        get() = profiles.filter { p -> p.engineId?.let { accounts[it] }?.registration == RegistrationState.Registered }

    fun registrationOf(p: AccountProfile): AccountState? = p.engineId?.let { accounts[it] }

    /** Retired native ids cannot receive new calls while removal is still settling. */
    fun wasAccountRemoved(id: AccountId): Boolean = id in removedAccounts

    /** Calls in creation order. */
    val callList: List<CallInfo> get() = calls.values.sortedBy { it.sequence }

    /** Calls that are not ended (they count against the core's limit of [MAX_CALLS]). */
    val liveCalls: List<CallInfo> get() = callList.filter { !it.isEnded }

    fun isRetired(id: CallId): Boolean = id in retiredCalls

    val canPlaceCall: Boolean get() = liveCalls.size < MAX_CALLS

    /** The call currently chosen as audio focus, if it is still live. It may be on hold (the user held it). */
    val audioFocusCall: CallInfo? get() = audioFocus?.let { calls[it] }?.takeIf { !it.isEnded }

    /** True when this call is the focused call AND its media flows: it is what the speaker and microphone carry. */
    fun isOnSpeaker(c: CallInfo): Boolean = audioFocus == c.id && c.state == CallState.Active && c.media == MediaState.Active

    /** True when some live call is connected to the sound device. */
    val hasCallOnSpeaker: Boolean get() = audioFocusCall?.let { isOnSpeaker(it) } ?: false

    /**
     * The call the UI should concentrate on: an incoming call first, then the call on the speaker, then a live call that is
     * not held, then any other live call (oldest first); if all calls ended, the most recently created one.
     */
    val focusedCall: CallInfo?
        get() {
            val live = liveCalls
            live.find { it.state == CallState.Incoming }?.let { return it }
            audioFocusCall?.let { if (isOnSpeaker(it)) return it }
            live.find { it.state == CallState.Active && !it.isLocallyHeld && it.media != MediaState.RemoteHold }?.let { return it }
            live.firstOrNull()?.let { return it }
            return callList.lastOrNull()
        }

    // ---- user-requested flags and bookkeeping (not events) ----

    /** Records the config of an account after `addAccount` returned its id. */
    fun accountAdded(id: AccountId, config: AccountSummary): AppState = copy(
        removedAccounts = removedAccounts - id,
        accounts = (accounts + (id to (accounts[id] ?: AccountState(id)).copy(config = config))).toSortedMap(),
    )

    fun accountRemoved(id: AccountId): AppState = copy(accounts = accounts - id, removedAccounts = removedAccounts + id)

    /** Inserts or replaces a profile, keeping its position. */
    fun profileUpserted(p: AccountProfile): AppState {
        val i = profiles.indexOfFirst { it.id == p.id }
        return copy(profiles = if (i >= 0) profiles.toMutableList().also { it[i] = p } else profiles + p)
    }

    fun profileRemoved(id: Uuid): AppState = copy(profiles = profiles.filter { it.id != id })

    fun withNetwork(s: NetworkStatus): AppState = copy(network = s)

    private fun updateCall(id: CallId, f: (CallInfo) -> CallInfo): AppState {
        val c = calls[id] ?: return this
        return copy(calls = calls + (id to f(c)))
    }

    fun holdRequested(id: CallId, on: Boolean) = updateCall(id) { it.copy(holdRequested = on) }
    fun muteRequested(id: CallId, on: Boolean) = updateCall(id) { it.copy(muteRequested = on) }

    /** The user answered or declined this ringing call: its end is not a missed call. */
    fun userHandled(id: CallId) = updateCall(id) { it.copy(userHandled = true) }

    fun missedCallsCleared(): AppState = copy(missedCalls = emptyList())

    /** The user asked the core to move the focus to this live call (`setHold(false)` succeeded). */
    fun withAudioFocus(id: CallId): AppState =
        if (calls[id]?.isEnded == false) copy(audioFocus = id) else this

    fun callDismissed(id: CallId): AppState =
        if (calls[id]?.isEnded == true) copy(calls = calls - id, retiredCalls = retiredCalls + id) else this

    /** The user dismissed the failure / outcome-unknown message of this call's transfer. */
    fun transferMessageDismissed(id: CallId): AppState = updateCall(id) { c ->
        val t = c.transfer
        if (t != null && (t.phase == TransferPhase.Failed || t.phase == TransferPhase.OutcomeUnknown)) {
            c.copy(transfer = t.copy(messageDismissed = true))
        } else {
            c
        }
    }

    companion object {
        const val MISSED_CALL_LIMIT = 99
    }
}
