package org.dringg.app.core.presentation

import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.design.Colors
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.platform.NetworkStatus

/**
 * Registration pill and the secondary notice under it (port of presentation/registration.rs, StatePresentation.swift and
 * RegistrationNotice.swift). Core retry policy (dringg.h, `dg_reg_state`): 401, 407 and 403 are never retried
 * automatically; everything else is.
 */
internal fun sipTechnicalDetail(sipStatus: Int, reason: String, maxChars: Int): String? {
    val r = Text.sanitize(reason.trim(), maxChars) // remote text: untrusted
    return when {
        sipStatus > 0 -> "SIP $sipStatus${if (r.isEmpty()) "" else " $r"}"
        r.isNotEmpty() -> r
        else -> null
    }
}

internal fun sipErrorMessage(sipStatus: Int, forCall: Boolean): String = when (sipStatus) {
    401, 403, 407 -> L10n.s.sipErrorSignInFailed
    404, 410 -> L10n.s.sipErrorNumberUnreachable
    408, 504 -> L10n.s.sipErrorTimedOut
    480 -> L10n.s.sipErrorTemporarilyUnavailable
    500, 502, 503 -> L10n.s.sipErrorProviderUnavailable
    else -> if (forCall) L10n.s.sipErrorCallFailed else L10n.s.sipErrorConnectionFailed
}

fun registrationPresentation(state: RegistrationState, sipStatus: Int, reason: String, network: NetworkStatus): StatePresentation {
    // No usable network: a bare "Failed" or a stale "Registered" would mislead. Unregistered (user turned it off) stays.
    if (network == NetworkStatus.Offline && state != RegistrationState.Unregistered) {
        return StatePresentation(Colors.STATE_WARN, StateIcon.Static(Icon.WifiOff), L10n.s.noNetwork, L10n.s.noNetworkDetail)
    }
    val tech = sipTechnicalDetail(sipStatus, reason, 120)
    return when (state) {
        RegistrationState.Registered -> StatePresentation(Colors.STATE_OK, StateIcon.Static(Icon.CheckCircleFilled), L10n.s.registered, null, tech)
        RegistrationState.InProgress -> StatePresentation(Colors.STATE_WARN, StateIcon.Spinner, L10n.s.registering, null, tech)
        RegistrationState.Failed -> StatePresentation(
            Colors.STATE_ERROR,
            StateIcon.Static(Icon.WarningFilled),
            if (sipStatus >= 400) sipErrorMessage(sipStatus, forCall = false) else L10n.s.registrationFailed,
            null,
            tech,
        )
        RegistrationState.Unregistered -> StatePresentation(Colors.STATE_ENDED, StateIcon.Static(Icon.PhoneDownFilled), L10n.s.notRegistered, null, tech)
        is RegistrationState.Unknown -> StatePresentation(Colors.STATE_ENDED, StateIcon.Static(Icon.QuestionCircle), L10n.s.unknown, null, tech)
    }
}

/** Why a call ended with the core's media-liveness guard: after a network change the call got no audio for 15 s. */
object CallEndReason {
    /** The reason text the core uses (`kMediaLostReason` in core/src/engine.cpp), with SIP status 408. */
    const val MEDIA_LOST_REASON = "no media after network change"

    fun isConnectionLost(sipStatus: Int, reason: String): Boolean =
        sipStatus == 408 && reason.trim().lowercase() == MEDIA_LOST_REASON
}

enum class NoticeAction {
    /** Open Settings > Accounts on this account. */
    Edit,
    /** `setRegistered(true)`. */
    TryAgain,
    /** Request ACCESS_LOCAL_NETWORK runtime permission (Android 17+). */
    AllowLocalNetwork,
    /** Open Android app settings when permission cannot be requested in-app. */
    OpenSettings,
}

enum class NoticeKind { Offline, Rejected, LocalNetworkDenied, WillRetry }

data class RegistrationNotice(
    val kind: NoticeKind,
    val text: String,
    val actions: List<NoticeAction> = emptyList(),
    val technicalDetail: String? = null,
) {
    companion object {
        val OFFLINE_TEXT: String get() = L10n.s.noticeOffline
        val REJECTED_TEXT: String get() = L10n.s.noticeRejected
        val LOCAL_NETWORK_DENIED_TEXT: String get() = L10n.s.noticeLocalNetworkDenied

        /**
         * The core's reason when nothing at all came back from the server (dringg.h, CORE-041: "no answer from the server
         * (nothing received over IPv4|IPv6; 408 ...)"). Typical causes are a VPN or a firewall, so the notice says so.
         */
        const val NO_ANSWER_REASON_PREFIX = "no answer from the server"
        val NO_ANSWER_TEXT: String get() = L10n.s.noticeNoAnswer

        fun isAuthRejection(sipStatus: Int) = sipStatus == 401 || sipStatus == 403 || sipStatus == 407

        fun isNoAnswer(reason: String) = reason.trim().lowercase().startsWith(NO_ANSWER_REASON_PREFIX)

        /**
         * null when there is nothing to add. The offline state takes precedence over any failure text; an account the user
         * switched off (Unregistered) never gets a notice. `reason` is remote text: sanitised here.
         */
        fun make(
            state: RegistrationState,
            sipStatus: Int,
            reason: String,
            network: NetworkStatus,
            localNetworkBlocked: Boolean = false,
            canRequestLocalNetwork: Boolean = true,
        ): RegistrationNotice? {
            if (network == NetworkStatus.Offline) {
                return if (state != RegistrationState.Unregistered) RegistrationNotice(NoticeKind.Offline, OFFLINE_TEXT) else null
            }
            if (state != RegistrationState.Failed) return null
            val tech = sipTechnicalDetail(sipStatus, reason, 80)
            if (isAuthRejection(sipStatus)) {
                return RegistrationNotice(NoticeKind.Rejected, REJECTED_TEXT, listOf(NoticeAction.Edit, NoticeAction.TryAgain), tech)
            }
            if (localNetworkBlocked) {
                val action = if (canRequestLocalNetwork) NoticeAction.AllowLocalNetwork else NoticeAction.OpenSettings
                return RegistrationNotice(NoticeKind.LocalNetworkDenied, LOCAL_NETWORK_DENIED_TEXT, listOf(action))
            }
            // The core retries this failure itself; the text names the likely cause instead of the raw reason.
            if (isNoAnswer(reason)) return RegistrationNotice(NoticeKind.WillRetry, NO_ANSWER_TEXT, technicalDetail = tech)
            val what = if (sipStatus >= 400) sipErrorMessage(sipStatus, forCall = false) else L10n.s.couldNotReachServer
            return RegistrationNotice(NoticeKind.WillRetry, L10n.s.noticeWillRetry(what), technicalDetail = tech)
        }
    }
}
