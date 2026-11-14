package org.dringg.app.core.presentation

import org.dringg.app.core.design.Colors
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.AudioStatus
import org.dringg.app.core.state.EngineStatus

/**
 * Compositions the screens show around the call views (port of app_status.rs and audio_notice.rs): engine status line,
 * registration state of every saved account (pill + notice + initials), the incoming-call banner, the "Calls (n)" title,
 * the duration ticker predicate and the audio notice. Pure functions over [AppState].
 */
object AppStatus {
    fun engineStatus(e: EngineStatus): StatePresentation = when (e) {
        EngineStatus.Starting -> StatePresentation(Colors.STATE_WARN, StateIcon.Spinner, "Engine starting\u2026")
        EngineStatus.Running -> StatePresentation(Colors.STATE_OK, StateIcon.Static(Icon.CheckCircleFilled), "Engine ready")
        is EngineStatus.Failed ->
            StatePresentation(Colors.STATE_ERROR, StateIcon.Static(Icon.WarningFilled), "Engine failed", Text.sanitize(e.error.detail, 300))
        EngineStatus.Stopped -> StatePresentation(Colors.STATE_ENDED, StateIcon.Static(Icon.PhoneDownFilled), "Engine stopped")
    }

    /** Registration state of every saved account, in list order. Accounts the engine does not know show why. */
    fun accountStatuses(s: AppState): List<AccountStatus> = s.profiles.map { p ->
        val title = Text.sanitize(p.settings.title, 120)
        val reg = s.registrationOf(p)
        val (pill, notice) = when {
            p.passwordRequired -> StatePresentation(
                Colors.STATE_ERROR, StateIcon.Static(Icon.WarningFilled), "Password required", "Edit the account and enter its password.",
            ) to null
            p.engineError != null -> StatePresentation(
                Colors.STATE_ERROR, StateIcon.Static(Icon.WarningFilled), "Not available", Text.sanitize(p.engineError, 200),
            ) to null
            reg != null -> registrationPresentation(reg.registration, reg.lastSipStatus, reg.lastReason, s.network) to
                RegistrationNotice.make(reg.registration, reg.lastSipStatus, reg.lastReason, s.network)
            else -> registrationPresentation(RegistrationState.Unregistered, 0, "", s.network) to null
        }
        AccountStatus(p.id, title, Text.initials(title), p.settings.enabled, pill, notice)
    }

    /** "Calls" or "Calls (2)" while calls are live. */
    fun callsTabTitle(s: AppState): String = when (val n = s.liveCalls.size) { 0 -> "Calls"; else -> "Calls ($n)" }

    fun incomingBanner(s: AppState): IncomingBanner? {
        val c = s.liveCalls.find { it.state == CallState.Incoming } ?: return null
        val caller = Text.callerNameFromUri(c.remoteUri)
        return IncomingBanner(
            call = c.id,
            caller = caller,
            initials = Text.initials(caller),
            uri = Text.sanitize(c.remoteUri, 200),
            account = accountTitleIn(s, c)?.let { Text.sanitize(it, 120) },
            announcement = "Incoming call from $caller",
        )
    }

    /** Duration text of a call (`mm:ss` / `h:mm:ss`) at `now`, null before it connected. */
    fun callDurationText(c: CallInfo, now: Timestamp): String? = c.durationSecs(now)?.let { Text.formatDuration(it) }

    /** Whether the 1 s duration ticker must run: some live call shows a running duration. */
    fun needsDurationTicker(s: AppState): Boolean =
        s.liveCalls.any { (it.state == CallState.Connecting || it.state == CallState.Active) && it.startTime != null }
}

/** One saved account in the account header and in Settings > Accounts. */
data class AccountStatus(
    val profile: Uuid,
    val title: String,
    /** Up to two letters for the initials badge. */
    val initials: String,
    val enabled: Boolean,
    val pill: StatePresentation,
    /** The secondary notice with its actions (offline, rejected, will retry). */
    val notice: RegistrationNotice?,
)

/** The incoming-call banner (spec 7): the first ringing incoming call. */
data class IncomingBanner(
    val call: CallId,
    val caller: String,
    val initials: String,
    val uri: String,
    val account: String?,
    /** Accessible name / announcement text. */
    val announcement: String,
)

/** Name of the account a call belongs to (the saved profile's title, else the engine account's). */
fun accountTitleIn(state: AppState, call: CallInfo): String? {
    val aid = call.account ?: return null
    return state.profiles.find { it.engineId == aid }?.settings?.title ?: state.accounts[aid]?.config?.title
}

enum class AudioNoticeKind {
    /** Neutral progress. */
    Connecting,
    /** Error colour, with the reason. */
    Failed,
}

/**
 * The notice about the sound device. The device is only relevant while a call is live, so no notice is shown without one.
 * A failure never ends a call: the notice says the call goes on without sound.
 */
data class AudioNotice(val kind: AudioNoticeKind, val text: String, val detail: String? = null) {
    companion object {
        const val CONNECTING_TEXT = "Connecting audio\u2026"
        const val FAILED_DETAIL =
            "The call continues, but you cannot hear or be heard until the audio device works. Check the microphone " +
                "permission in Settings, or place the next call again."

        fun make(s: AppState): AudioNotice? {
            if (s.liveCalls.isEmpty()) return null
            return when (val a = s.audio) {
                AudioStatus.Idle, AudioStatus.Open -> null
                AudioStatus.Opening, AudioStatus.WaitingForSession -> AudioNotice(AudioNoticeKind.Connecting, CONNECTING_TEXT)
                is AudioStatus.Failed -> {
                    val r = Text.sanitize(a.reason, 120)
                    AudioNotice(
                        AudioNoticeKind.Failed,
                        if (r.isEmpty()) "Audio could not be started" else "Audio could not be started: $r",
                        FAILED_DETAIL,
                    )
                }
            }
        }
    }
}

/** The user's theme choice. Stored as the name; anything unknown reads as System. */
enum class AppearanceMode(val title: String) {
    System("System"), Light("Light"), Dark("Dark");

    companion object {
        fun fromStored(s: String?): AppearanceMode = entries.find { it.name.equals(s, ignoreCase = true) } ?: System
    }
}
