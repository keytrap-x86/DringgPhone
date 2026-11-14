package org.dringg.app.core.presentation

import org.dringg.app.core.design.Colors
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.TransferPhase
import org.dringg.app.core.domain.TransferProgress
import org.dringg.app.core.state.AppState

// Call card, multi-call rows and transfer progress (port of call_card.rs, call_list.rs, transfer.rs).

enum class CardAction { Answer, Decline, Mute, Hold, Transfer, Keypad, HangUp, Dismiss }

enum class Security(val text: String?) { Hidden(null), Encrypted("Encrypted (SRTP)"), NotEncrypted("Not encrypted") }

/** Longest remote name a call card or row shows. */
const val REMOTE_NAME_LIMIT = 120

data class CallCardPresentation(
    /** Sanitised (control/bidi characters removed, at most [REMOTE_NAME_LIMIT] characters). */
    val remoteName: String,
    val remoteUri: String,
    val accountTitle: String?,
    val state: StatePresentation,
    val showsDuration: Boolean,
    val codec: String?,
    val security: Security,
    /** In display order. */
    val actions: List<CardAction>,
    /** The hold button reads "Resume". */
    val holdIsResume: Boolean,
    val muted: Boolean,
    /** Progress of a blind transfer (null when none was started or its message was dismissed). */
    val transfer: TransferPresentation?,
    /** Transfer is offered and no transfer of this call is in flight. */
    val transferEnabled: Boolean,
    /** null = stays until dismissed (failures, missed calls and unread transfer messages are never hidden by a timer). */
    val autoDismissAfterSecs: Double?,
) {
    val securityText: String? get() = security.text

    companion object {
        const val ENDED_COLLAPSE_SECONDS = 3.0

        fun make(c: CallInfo, accountTitle: String?): CallCardPresentation {
            val st = callPresentation(c.presentationInput())
            var duration = false
            var showCodec = false
            var security = Security.Hidden
            var autoDismiss: Double? = null
            val actions: List<CardAction> = when (c.state) {
                CallState.Dialing -> listOf(CardAction.HangUp)
                CallState.Ringing -> {
                    showCodec = true // early media only; the codec is empty otherwise
                    listOf(CardAction.HangUp)
                }
                CallState.Incoming -> listOf(CardAction.Answer, CardAction.Decline)
                CallState.Connecting -> {
                    duration = true
                    listOf(CardAction.HangUp)
                }
                CallState.Active -> {
                    duration = true
                    showCodec = true
                    // Before the first media event the core has not said anything about encryption: show nothing.
                    if (c.media != MediaState.Inactive) security = if (c.srtpActive) Security.Encrypted else Security.NotEncrypted
                    when (c.media) {
                        MediaState.LocalHold, MediaState.RemoteHold, MediaState.Error ->
                            listOf(CardAction.Hold, CardAction.Transfer, CardAction.HangUp)
                        else -> listOf(CardAction.Mute, CardAction.Hold, CardAction.Transfer, CardAction.Keypad, CardAction.HangUp)
                    }
                }
                CallState.Ended -> {
                    duration = c.wasConnected
                    val missed = !c.wasConnected && c.direction == CallDirection.Incoming
                    val failed = c.sipStatus >= 400 && c.sipStatus !in listOf(486, 600, 603, 487) && !missed
                    val transferNote = TransferPresentation.make(c.transfer)
                        ?.let { it.kind == TransferKind.OutcomeUnknown || it.kind == TransferKind.Failed } ?: false
                    autoDismiss = if (failed || missed || transferNote) null else ENDED_COLLAPSE_SECONDS
                    listOf(CardAction.Dismiss)
                }
                CallState.Idle, is CallState.Unknown -> emptyList()
            }
            return CallCardPresentation(
                remoteName = Text.sanitize(Text.remotePartyName(c.remoteUri), REMOTE_NAME_LIMIT),
                remoteUri = c.remoteUri,
                accountTitle = accountTitle,
                state = st,
                showsDuration = duration,
                codec = if (showCodec && c.codec.isNotEmpty()) c.codec else null,
                security = security,
                actions = actions,
                holdIsResume = c.isLocallyHeld,
                muted = c.muteRequested,
                transfer = TransferPresentation.make(c.transfer),
                transferEnabled = CardAction.Transfer in actions && TransferPresentation.canStart(c.transfer),
                autoDismissAfterSecs = autoDismiss,
            )
        }
    }
}

enum class TransferKind {
    InProgress,
    Succeeded,
    Failed,
    /** The call ended after the transfer was requested/accepted without a final state. Neutral, not an error. */
    OutcomeUnknown,
}

/** How the progress of a blind transfer is shown on a call card or row. */
data class TransferPresentation(val kind: TransferKind, val text: String, val detail: String? = null) {
    /** Failures and unknown outcomes can be dismissed (the user may also just retry a failure). */
    val isDismissible: Boolean get() = kind == TransferKind.Failed || kind == TransferKind.OutcomeUnknown

    companion object {
        const val OUTCOME_UNKNOWN_TEXT = "Transfer outcome unknown"
        const val OUTCOME_UNKNOWN_DETAIL = "The call ended before the transfer was confirmed. The other party may have completed it."

        /** null when no transfer was started, or when the failure / unknown-outcome message was dismissed. */
        fun make(t: TransferProgress?): TransferPresentation? {
            t ?: return null
            return when (t.phase) {
                TransferPhase.Requested -> TransferPresentation(TransferKind.InProgress, "Transfer requested\u2026")
                TransferPhase.Accepted -> TransferPresentation(TransferKind.InProgress, "Transfer accepted\u2026")
                TransferPhase.Progress -> TransferPresentation(
                    TransferKind.InProgress,
                    when (t.sipStatus) {
                        100 -> "Transferring: trying\u2026"
                        180, 183 -> "Transferring: ringing\u2026"
                        0 -> "Transferring\u2026"
                        else -> "Transferring (${t.sipStatus})\u2026"
                    },
                )
                TransferPhase.Succeeded -> TransferPresentation(TransferKind.Succeeded, "Transferred")
                TransferPhase.Failed ->
                    if (t.messageDismissed) null else TransferPresentation(TransferKind.Failed, failureText(t.sipStatus, t.reason))
                TransferPhase.OutcomeUnknown ->
                    if (t.messageDismissed) null else TransferPresentation(TransferKind.OutcomeUnknown, OUTCOME_UNKNOWN_TEXT, OUTCOME_UNKNOWN_DETAIL)
            }
        }

        /** "Transfer failed (486 Busy Here)". The reason comes from the network, so it is sanitised and shortened. */
        fun failureText(status: Int, reason: String): String {
            val r = Text.sanitize(reason, 80)
            val inner = if (status > 0) "$status${if (r.isEmpty()) "" else " $r"}" else r
            return if (inner.isEmpty()) "Transfer failed" else "Transfer failed ($inner)"
        }

        /** A new transfer can be started: nothing is in flight. (The core also refuses a second one.) */
        fun canStart(t: TransferProgress?): Boolean = t?.isInProgress != true
    }
}

enum class CallRowAction { Answer, Decline, SwitchTo, Hold, Transfer, HangUp, Dismiss }

data class CallRowPresentation(
    val id: CallId,
    val remoteName: String,
    val state: StatePresentation,
    val showsDuration: Boolean,
    /** Display order, left to right; hang up / decline last. */
    val actions: List<CallRowAction>,
    /** The action to emphasise, if any. */
    val prominent: CallRowAction?,
    /** This call is connected to the speaker and microphone. */
    val onSpeaker: Boolean,
    val transfer: TransferPresentation?,
    val transferEnabled: Boolean,
)

/** Per-row actions of the multi-call list. Only operations the core supports exist (blind transfer; no merge). */
object CallList {
    /** All calls in creation order, at most MAX_CALLS live ones plus ended ones awaiting dismissal. */
    fun rows(s: AppState): List<CallRowPresentation> {
        val nothingOnSpeaker = !s.hasCallOnSpeaker
        return s.callList.map { c ->
            val actions = actionsFor(c, s.audioFocus)
            // With nothing on the speaker (the focused call ended or was put on hold) the user must choose: Switch leads.
            val prominent = when {
                c.state == CallState.Incoming -> CallRowAction.Answer
                CallRowAction.SwitchTo in actions && nothingOnSpeaker -> CallRowAction.SwitchTo
                else -> null
            }
            CallRowPresentation(
                id = c.id,
                remoteName = Text.sanitize(Text.remotePartyName(c.remoteUri), REMOTE_NAME_LIMIT),
                state = stateFor(c, s.audioFocus),
                showsDuration = showsDuration(c),
                actions = actions,
                prominent = prominent,
                onSpeaker = s.isOnSpeaker(c),
                transfer = TransferPresentation.make(c.transfer),
                transferEnabled = CallRowAction.Transfer in actions && TransferPresentation.canStart(c.transfer),
            )
        }
    }

    /**
     * Row actions per call, given which call holds the audio focus.
     * - incoming (call waiting): Answer, Decline. Answering holds the others (core policy), nothing is held beforehand.
     * - active, media ACTIVE and focused: Hold, Transfer, Hang up.
     * - active, media ACTIVE, not focused (automatic hold refused): Switch, Hold, Transfer, Hang up.
     * - local hold: Switch, Transfer, Hang up. Held by the remote: Switch unless it is the focused call.
     * - dialling, ringing, connecting: Hang up. Ended: Dismiss.
     */
    fun actionsFor(c: CallInfo, audioFocus: CallId?): List<CallRowAction> {
        val focused = audioFocus == c.id
        return when (c.state) {
            CallState.Incoming -> listOf(CallRowAction.Answer, CallRowAction.Decline)
            CallState.Ended -> listOf(CallRowAction.Dismiss)
            CallState.Dialing, CallState.Ringing, CallState.Connecting -> listOf(CallRowAction.HangUp)
            CallState.Active -> when (c.media) {
                MediaState.Active ->
                    if (focused) listOf(CallRowAction.Hold, CallRowAction.Transfer, CallRowAction.HangUp)
                    else listOf(CallRowAction.SwitchTo, CallRowAction.Hold, CallRowAction.Transfer, CallRowAction.HangUp)
                MediaState.LocalHold -> listOf(CallRowAction.SwitchTo, CallRowAction.Transfer, CallRowAction.HangUp)
                MediaState.RemoteHold ->
                    if (focused) listOf(CallRowAction.Transfer, CallRowAction.HangUp)
                    else listOf(CallRowAction.SwitchTo, CallRowAction.Transfer, CallRowAction.HangUp)
                else -> listOf(CallRowAction.Transfer, CallRowAction.HangUp)
            }
            CallState.Idle, is CallState.Unknown -> emptyList()
        }
    }

    /** The badge. An ACTIVE call that is not the focused one says so, because its party hears silence. */
    fun stateFor(c: CallInfo, audioFocus: CallId?): StatePresentation {
        if (c.state == CallState.Active && c.media == MediaState.Active && audioFocus != c.id && !c.isLocallyHeld) {
            return StatePresentation(
                Colors.STATE_WARN,
                StateIcon.Static(Icon.SpeakerOff),
                "Active (not on speaker)",
                "This call is still connected but not linked to your speaker and microphone, so the other party hears " +
                    "silence. Switch to it or hold it.",
            )
        }
        return callPresentation(c.presentationInput())
    }

    private fun showsDuration(c: CallInfo) = when (c.state) {
        CallState.Connecting, CallState.Active -> true
        CallState.Ended -> c.wasConnected
        else -> false
    }

    /** Hint above the list when connected calls exist but none is on the speaker. */
    fun nothingOnSpeakerHint(s: AppState): String? {
        val connected = s.liveCalls.count { it.state == CallState.Active }
        if (connected == 0 || s.hasCallOnSpeaker) return null
        return if (connected == 1) "This call is not on the speaker. Switch to it to talk."
        else "No call is on the speaker. Switch to the call you want to talk to."
    }

    /**
     * The call shown as the expanded card: the focused call unless the user put it on hold, or the only call while it is
     * not connected yet or already over. Held calls and unfocused ACTIVE calls are always rows, so "Switch to this call"
     * is visible; null when the user must choose.
     */
    fun expandedCallId(s: AppState): CallId? {
        s.audioFocusCall?.let { c -> if (c.state != CallState.Incoming && c.media != MediaState.LocalHold) return c.id }
        val candidates = s.callList.filter { it.state != CallState.Incoming }
        if (candidates.size != 1) return null
        val c = candidates[0]
        if (c.state == CallState.Active && (c.media == MediaState.LocalHold || c.media == MediaState.Active)) return null
        return c.id
    }
}
