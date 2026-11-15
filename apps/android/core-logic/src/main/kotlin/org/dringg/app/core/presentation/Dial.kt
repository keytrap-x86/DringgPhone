package org.dringg.app.core.presentation

import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.MediaState
import org.dringg.app.core.engine.MAX_CALLS
import org.dringg.app.core.state.EngineStatus

/** Pure input handling for the dial field and pad (port of presentation/dial.rs and DialInput.swift). */
object Dial {
    /** The 12 keys in spec order with their letters (ITU E.161). */
    val KEYS: List<Pair<Char, String>> = listOf(
        '1' to "", '2' to "ABC", '3' to "DEF", '4' to "GHI", '5' to "JKL", '6' to "MNO",
        '7' to "PQRS", '8' to "TUV", '9' to "WXYZ", '*' to "", '0' to "+", '#' to "",
    )

    /** DTMF-capable characters. */
    fun isDtmfCharacter(c: Char): Boolean = c in '0'..'9' || c == '*' || c == '#'

    /** Accessible name: digit plus letters ("2, A B C"). */
    fun accessibilityLabel(digit: Char, letters: String): String {
        val name = when (digit) { '*' -> L10n.s.keyStar; '#' -> L10n.s.keyPound; else -> digit.toString() }
        return if (letters.isEmpty() || digit == '0') name else "$name, ${letters.toList().joinToString(" ")}"
    }

    /** The destination handed to the core: whitespace trimmed, nothing else changed (the core validates). */
    fun destination(text: String): String = text.trim()

    /**
     * Sanitises PASTED text: removes control characters (CR/LF/tab), trims, and strips visual separators from
     * telephone-style numbers ("(555) 123-4567" -> "5551234567"). SIP URIs and anything else are kept as typed.
     */
    fun sanitisePaste(s: String): String {
        val noControls = s.filter { !Character.isISOControl(it) }
        val t = noControls.trim()
        val looksLikeNumber = t.isNotEmpty() &&
            t.all { it in '0'..'9' || it in "+*#-(). \u00A0" } &&
            t.any { it.isDigit() }
        if (!looksLikeNumber) return t
        return t.filter { it in '0'..'9' || it == '+' || it == '*' || it == '#' }
    }

    /** A text change that inserts several characters at once is a paste (typing adds one at a time). */
    fun sanitiseChange(old: String, new: String): String =
        if (new.codePointCount(0, new.length) > old.codePointCount(0, old.length) + 1) sanitisePaste(new) else new

    /**
     * The call that pad keys should send DTMF to, if any: the audio-focus call, connected, media ACTIVE (the core refuses
     * tones otherwise), not on hold. Callers pass `AppState.audioFocusCall`, never another call.
     */
    fun dtmfTarget(focused: CallInfo?): CallId? {
        val c = focused ?: return null
        return if (c.state == CallState.Active && c.media == MediaState.Active && !c.isLocallyHeld) c.id else null
    }

    /** Why the Call button is disabled, null when a call can be placed. */
    fun callDisabledReason(
        engine: EngineStatus,
        hasAccounts: Boolean,
        hasRegistered: Boolean,
        text: String,
        placing: Boolean,
        liveCalls: Int,
    ): String? {
        when (engine) {
            EngineStatus.Starting -> return L10n.s.engineStartingReason
            is EngineStatus.Failed -> return L10n.s.engineFailedReason
            EngineStatus.Stopped -> return L10n.s.engineStoppedReason
            EngineStatus.Running -> Unit
        }
        if (!hasAccounts) return L10n.s.addAccountFirst
        if (!hasRegistered) return L10n.s.noAccountRegistered
        if (liveCalls >= MAX_CALLS) return L10n.s.maxCallsReached(MAX_CALLS)
        if (destination(text).isEmpty()) return L10n.s.enterNumberOrAddress
        if (placing) return L10n.s.calling
        return null
    }
}
