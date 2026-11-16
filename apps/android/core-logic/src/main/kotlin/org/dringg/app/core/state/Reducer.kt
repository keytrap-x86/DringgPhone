package org.dringg.app.core.state

import org.dringg.app.core.domain.AudioState
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.TransferPhase
import org.dringg.app.core.domain.TransferProgress

/**
 * Pure event reducer (port of dringg-app-core/src/reducer.rs and DringgAppCore's Reducer.swift). No clocks (`now` is
 * injected), no engine, no I/O.
 *
 * Tolerances (tested):
 * - events for ids not yet known create the entry (events may precede `addAccount`/`makeCall` returning);
 * - duplicate events are idempotent;
 * - once a call is ENDED, further events for it are ignored;
 * - unknown enum values are stored as-is; an unknown direction or empty URI never overwrites a known value;
 * - DTMF and unknown event types do not change state;
 * - transfer events are folded per call (forward-only); when the call ends before a final transfer state the outcome
 *   becomes OutcomeUnknown (never "failed");
 * - the audio focus is derived here; AudioDevicesChanged / HistoryChanged bump revisions;
 * - AudioStateChanged is folded into `AppState.audio`.
 *
 * Returns the same instance when the event changes nothing.
 */
fun reduce(state: AppState, event: Event, now: Timestamp): AppState = when (event) {
    is Event.Registration -> {
        if (event.account in state.removedAccounts) {
            state
        } else {
            val a = (state.accounts[event.account] ?: AccountState(event.account))
                .copy(registration = event.state, lastSipStatus = event.sipStatus, lastReason = event.reason)
            state.copy(accounts = (state.accounts + (event.account to a)).toSortedMap()).orSame(state)
        }
    }

    is Event.CallStateChanged -> reduceCallState(state, event, now)

    is Event.CallMedia -> {
        if (state.calls[event.call]?.isEnded == true) {
            state
        } else {
            val (base, s0) = callOrNew(state, event.call)
            val prior = base.media
            val holdRequested = when (event.state) {
                MediaState.LocalHold -> true
                MediaState.Active -> false
                else -> base.holdRequested
            }
            val c = base.copy(
                media = event.state,
                srtpActive = event.srtpActive,
                codec = event.codec.ifEmpty { base.codec },
                holdRequested = holdRequested,
            )
            // Audio focus (core policy): media becoming ACTIVE from nothing or from local hold = answered, resumed or a
            // dialled call whose media started. A remote resume or a repeated ACTIVE does not move it. Another call that
            // stays ACTIVE (its automatic hold was refused) simply stops being the focused one.
            val focus = if (event.state == MediaState.Active && (prior == MediaState.Inactive || prior == MediaState.LocalHold)) {
                event.call
            } else {
                s0.audioFocus
            }
            s0.copy(calls = s0.calls + (event.call to c), audioFocus = focus).orSame(state)
        }
    }

    Event.AudioDevicesChanged -> state.copy(audioDevicesRevision = state.audioDevicesRevision + 1)

    is Event.CallTransfer -> {
        // States only move forward (ACCEPTED may be skipped, PROGRESS repeats); SUCCEEDED is final; FAILED is final until
        // the user starts a new transfer (REQUESTED). Nothing counts after the call ended.
        val phase = TransferPhase.fromState(event.state)
        if (phase == null || state.calls[event.call]?.isEnded == true) {
            state
        } else {
            val (c, s0) = callOrNew(state, event.call)
            val cur = c.transfer
            val ok = cur == null || when (cur.phase) {
                TransferPhase.Succeeded, TransferPhase.OutcomeUnknown -> false
                TransferPhase.Failed -> phase == TransferPhase.Requested
                else -> phase >= cur.phase
            }
            if (!ok) {
                state
            } else {
                val nc = c.copy(transfer = TransferProgress(phase, event.sipStatus, event.reason))
                s0.copy(calls = s0.calls + (event.call to nc)).orSame(state)
            }
        }
    }

    Event.HistoryChanged -> state.copy(historyRevision = state.historyRevision + 1)

    is Event.AudioStateChanged -> {
        // opening -> "Connecting audio...", failed -> message with reason, open/closed clear the notice.
        val audio = when (event.state) {
            AudioState.Opening -> AudioStatus.Opening
            AudioState.Open -> AudioStatus.Open
            AudioState.Failed -> AudioStatus.Failed(event.reason)
            AudioState.Closed -> AudioStatus.Idle
            AudioState.WaitingForSession -> AudioStatus.WaitingForSession
            AudioState.NotAnAudioState, is AudioState.Unknown -> null
        }
        if (audio == null) state else state.copy(audio = audio).orSame(state)
    }

    // Presence is routed to its transient subscription owner by Store.observeEvents, never persisted in call state.
    is Event.PresenceChanged, is Event.Dtmf, is Event.Unknown -> state
}

private fun reduceCallState(state: AppState, e: Event.CallStateChanged, now: Timestamp): AppState {
    if (state.calls[e.call]?.isEnded == true) return state
    val (base, s0) = callOrNew(state, e.call)
    val prior = base.state
    var c = base.copy(
        account = e.account,
        state = e.state,
        direction = if (e.direction is CallDirection.Unknown) base.direction else e.direction,
        remoteUri = e.remoteUri.ifEmpty { base.remoteUri },
        sipStatus = e.sipStatus,
        reason = e.reason,
    )
    if (e.state == CallState.Active && c.startTime == null) c = c.copy(startTime = now)
    var focus = s0.audioFocus
    if (e.state == CallState.Ended) {
        c = c.copy(endTime = now)
        if (focus == e.call) focus = null
        // The core reports no transfer event after ENDED. A transfer that was requested or accepted but never reached a
        // final state has an UNKNOWN outcome (RFC 3515): the transferee proceeds on its own.
        val t = c.transfer
        if (t != null && t.isInProgress) c = c.copy(transfer = t.copy(phase = TransferPhase.OutcomeUnknown, messageDismissed = false))
    }
    val missed = e.state == CallState.Ended &&
        prior == CallState.Incoming &&
        c.direction == CallDirection.Incoming &&
        !c.userHandled &&
        c.startTime == null &&
        s0.missedCalls.none { it.id == e.call }
    var missedCalls = s0.missedCalls
    if (missed) {
        missedCalls = missedCalls + MissedCall(e.call, c.account, c.remoteUri, now)
        if (missedCalls.size > AppState.MISSED_CALL_LIMIT) missedCalls = missedCalls.takeLast(AppState.MISSED_CALL_LIMIT)
    }
    return s0.copy(calls = s0.calls + (e.call to c), audioFocus = focus, missedCalls = missedCalls).orSame(state)
}

/** The existing call, or a new entry (which takes the next creation sequence number). */
private fun callOrNew(s: AppState, id: CallId): Pair<CallInfo, AppState> {
    s.calls[id]?.let { return it to s }
    return CallInfo(id = id, sequence = s.nextSequence) to s.copy(nextSequence = s.nextSequence + 1)
}

/** Keeps the old instance when the new value is equal (a duplicate event changed nothing). */
private fun AppState.orSame(old: AppState): AppState = if (this == old) old else this
