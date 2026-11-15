package org.dringg.app.core.presentation

import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.design.ColorToken
import org.dringg.app.core.design.Colors
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.domain.TransferPhase

/** Semantic icon names; the UI maps them to its icon set. */
enum class Icon {
    Phone, PhoneFilled, PhoneDown, PhoneDownFilled, PhoneIncoming, PhoneOutgoing, PhoneForwarded, CheckCircleFilled,
    WarningFilled, QuestionCircle, WifiOff, WifiWarning, Pause, MicOff, SpeakerOff, Lock,
}

sealed class StateIcon {
    data class Static(val icon: Icon) : StateIcon()
    data object Spinner : StateIcon()
    /** The icon with the ring pulse (static under reduced motion). */
    data class Ringing(val icon: Icon) : StateIcon()
}

/** How a state is shown: colour + icon + text, never colour alone (spec 1.3, 5.2). */
data class StatePresentation(
    val color: ColorToken,
    val icon: StateIcon,
    val text: String,
    /** Long-press / tooltip text. */
    val detail: String? = null,
)

/** Inputs for the call-state table of spec section 8. */
data class CallPresentationInput(
    val state: CallState,
    val media: MediaState = MediaState.Inactive,
    val direction: CallDirection = CallDirection.Outgoing,
    val muted: Boolean = false,
    val sipStatus: Int = 0,
    val reason: String = "",
    /** True once the call reached ACTIVE (distinguishes "Missed call" from a normal end). */
    val wasConnected: Boolean = false,
    /** Our blind transfer succeeded: the call ended because it was handed over. */
    val transferred: Boolean = false,
)

fun CallInfo.presentationInput() = CallPresentationInput(
    state = state,
    media = media,
    direction = direction,
    muted = muteRequested,
    sipStatus = sipStatus,
    reason = reason,
    wasConnected = wasConnected,
    transferred = transfer?.phase == TransferPhase.Succeeded,
)

/** The call-state table of spec section 8 (port of state_view.rs / StatePresentation.swift). */
fun callPresentation(i: CallPresentationInput): StatePresentation {
    fun sp(c: ColorToken, icon: StateIcon, t: String, d: String? = null) = StatePresentation(c, icon, t, d)
    return when (i.state) {
        CallState.Idle -> sp(Colors.STATE_ENDED, StateIcon.Static(Icon.Phone), L10n.s.stateIdle)
        CallState.Dialing -> sp(Colors.STATE_WARN, StateIcon.Spinner, L10n.s.calling)
        CallState.Ringing -> sp(Colors.STATE_WARN, StateIcon.Ringing(Icon.PhoneFilled), L10n.s.stateRinging)
        CallState.Incoming -> sp(Colors.STATE_INCOMING, StateIcon.Ringing(Icon.PhoneIncoming), L10n.s.stateIncoming)
        CallState.Connecting -> sp(Colors.STATE_WARN, StateIcon.Spinner, L10n.s.stateConnecting)
        CallState.Active -> when {
            i.media == MediaState.LocalHold -> sp(Colors.STATE_WARN, StateIcon.Static(Icon.Pause), L10n.s.stateOnHold)
            i.media == MediaState.RemoteHold -> sp(Colors.STATE_WARN, StateIcon.Static(Icon.Pause), L10n.s.stateHeldByRemote)
            i.media == MediaState.Error -> {
                val r = Text.sanitize(i.reason, 120)
                sp(Colors.STATE_ERROR, StateIcon.Static(Icon.WarningFilled), L10n.s.stateNoAudio, r.ifEmpty { null })
            }
            i.muted -> sp(Colors.STATE_WARN, StateIcon.Static(Icon.MicOff), L10n.s.stateMuted)
            else -> sp(Colors.STATE_OK, StateIcon.Static(Icon.PhoneFilled), L10n.s.stateConnected)
        }
        CallState.Ended -> when {
            i.transferred -> sp(Colors.STATE_ENDED, StateIcon.Static(Icon.PhoneForwarded), L10n.s.stateTransferred)
            !i.wasConnected && i.direction == CallDirection.Incoming ->
                sp(Colors.STATE_ERROR, StateIcon.Static(Icon.PhoneIncoming), L10n.s.stateMissed)
            CallEndReason.isConnectionLost(i.sipStatus, i.reason) ->
                sp(Colors.STATE_ERROR, StateIcon.Static(Icon.WifiWarning), L10n.s.stateConnectionLost)
            i.sipStatus == 486 -> sp(Colors.STATE_ENDED, StateIcon.Static(Icon.PhoneDownFilled), L10n.s.stateBusy)
            i.sipStatus == 600 || i.sipStatus == 603 -> sp(Colors.STATE_ENDED, StateIcon.Static(Icon.PhoneDownFilled), L10n.s.stateDeclined)
            // request terminated: the caller cancelled, a normal end
            i.sipStatus == 487 -> sp(Colors.STATE_ENDED, StateIcon.Static(Icon.PhoneDownFilled), L10n.s.stateEnded)
            i.sipStatus >= 400 -> {
                val reason = Text.sanitize(i.reason, 80) // remote text: untrusted
                sp(Colors.STATE_ERROR, StateIcon.Static(Icon.WarningFilled), L10n.s.stateFailedWith(i.sipStatus, reason))
            }
            else -> sp(Colors.STATE_ENDED, StateIcon.Static(Icon.PhoneDownFilled), L10n.s.stateEnded)
        }
        is CallState.Unknown -> sp(Colors.STATE_ENDED, StateIcon.Static(Icon.QuestionCircle), L10n.s.unknown)
    }
}
