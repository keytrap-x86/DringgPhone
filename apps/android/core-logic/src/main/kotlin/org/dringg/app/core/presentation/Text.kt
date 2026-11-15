package org.dringg.app.core.presentation

import org.dringg.app.core.i18n.L10n
import kotlin.math.floor

/**
 * Untrusted remote strings (SIP display names and URIs) into text that is safe to show (port of presentation/text.rs,
 * NotificationText.swift, RemoteParty and DurationFormat). Works on Unicode code points, like the Rust/Swift versions.
 */
object Text {
    const val MAX_CHARACTERS = 64
    /** Upper bound on code points examined, so a pathological string cannot cost much. */
    private const val MAX_SCALARS = 256
    private const val MAX_COMBINING_MARKS = 2
    val UNKNOWN_CALLER: String get() = L10n.s.unknownCaller

    private fun isFormat(c: Int): Boolean = c == 0x00AD || c in 0x0600..0x0605 || c == 0x061C || c == 0x06DD || c == 0x070F ||
        c in 0x0890..0x0891 || c == 0x08E2 || c == 0x180E || c in 0x200B..0x200F || c in 0x202A..0x202E ||
        c in 0x2060..0x2064 || c in 0x2066..0x206F || c == 0xFEFF || c in 0xFFF9..0xFFFB || c == 0x110BD ||
        c == 0x110CD || c in 0x13430..0x1343F || c in 0x1BCA0..0x1BCA3 || c in 0x1D173..0x1D17A || c == 0xE0001 ||
        c in 0xE0020..0xE007F || Character.getType(c) == Character.FORMAT.toInt()

    private fun isLineOrParagraphSeparator(c: Int) = c == 0x2028 || c == 0x2029

    private fun isPrivateOrNoncharacter(c: Int): Boolean =
        c in 0xE000..0xF8FF || c in 0xF0000..0xFFFFD || c in 0x100000..0x10FFFD || c in 0xFDD0..0xFDEF || (c and 0xFFFE) == 0xFFFE

    private fun isCombiningMark(c: Int): Boolean = c in 0x0300..0x036F || c in 0x0483..0x0489 || c in 0x0591..0x05BD ||
        c == 0x05BF || c in 0x05C1..0x05C2 || c in 0x05C4..0x05C5 || c == 0x05C7 || c in 0x0610..0x061A ||
        c in 0x064B..0x065F || c == 0x0670 || c in 0x06D6..0x06DC || c in 0x06DF..0x06E4 || c in 0x06E7..0x06E8 ||
        c in 0x06EA..0x06ED || c == 0x0E31 || c in 0x0E34..0x0E3A || c in 0x0E47..0x0E4E || c in 0x1AB0..0x1AFF ||
        c in 0x1DC0..0x1DFF || c in 0x20D0..0x20FF || c in 0x3099..0x309A || c in 0xFE00..0xFE0F || c in 0xFE20..0xFE2F

    /** Never reaches the screen: format, line/paragraph separators, private use, noncharacters. */
    private fun isDroppedInvisible(c: Int) = isFormat(c) || isLineOrParagraphSeparator(c) || isPrivateOrNoncharacter(c)

    private fun isControl(c: Int) = Character.getType(c) == Character.CONTROL.toInt()

    /** Unicode White_Space minus the controls (handled first) and the separators (dropped). */
    private fun isWhitespace(c: Int) = Character.isSpaceChar(c) || Character.isWhitespace(c)

    private fun codePoints(s: String, limit: Int): IntArray {
        val out = ArrayList<Int>()
        var i = 0
        while (i < s.length && out.size < limit) {
            val cp = s.codePointAt(i)
            out += cp
            i += Character.charCount(cp)
        }
        return out.toIntArray()
    }

    private fun String.codePointLength() = codePointCount(0, length)

    private fun String.takeCodePoints(n: Int): String {
        if (codePointLength() <= n) return this
        return substring(0, offsetByCodePoints(0, n))
    }

    /**
     * Removes what could mislead or disrupt a layout: control characters, bidirectional overrides, zero-width and other
     * format characters, line/paragraph separators, private-use code points, runaway combining marks and unbounded
     * length. Tab/CR/LF read as one space; runs of spaces collapse.
     */
    fun sanitize(raw: String, maxCharacters: Int = MAX_CHARACTERS): String {
        val out = StringBuilder()
        var marks = 0
        var lastWasSpace = true // swallows leading whitespace
        for (c in codePoints(raw, MAX_SCALARS)) {
            when {
                isControl(c) -> if ((c == '\t'.code || c == '\n'.code || c == '\r'.code) && !lastWasSpace) {
                    out.append(' ')
                    lastWasSpace = true
                }
                isDroppedInvisible(c) -> Unit
                isWhitespace(c) -> if (!lastWasSpace) {
                    out.append(' ')
                    lastWasSpace = true
                }
                isCombiningMark(c) -> {
                    marks++
                    if (marks <= MAX_COMBINING_MARKS) out.appendCodePoint(c)
                }
                else -> {
                    marks = 0
                    lastWasSpace = false
                    out.appendCodePoint(c)
                }
            }
        }
        var text = out.toString().trim(' ')
        if (text.codePointLength() > maxCharacters) {
            text = text.takeCodePoints(maxCharacters).trim(' ') + "\u2026"
        }
        return text
    }

    /** Removes only the characters that must never reach the parser or the screen, before URI parsing. */
    private fun sanitizeKeepingStructure(raw: String): String {
        val sb = StringBuilder()
        for (c in codePoints(raw, 1024)) {
            val m = if (c == '\t'.code || c == '\n'.code || c == '\r'.code) ' '.code else c
            if (!isControl(m) && !isDroppedInvisible(m)) sb.appendCodePoint(m)
        }
        return sb.toString()
    }

    /** Caller name for a title: the display name or user part of the remote URI, sanitised. */
    fun callerNameFromUri(uri: String): String {
        val pre = sanitizeKeepingStructure(uri)
        if (pre.isBlank()) return UNKNOWN_CALLER
        val s = sanitize(remotePartyName(pre))
        return s.ifEmpty { UNKNOWN_CALLER }
    }

    /** How a remote URI is shown: the display name if there is one, else user@host without the scheme/parameters. */
    fun remotePartyName(uri: String): String {
        val t = uri.trim()
        if (t.isEmpty()) return L10n.s.unknownParty
        val lt = t.indexOf('<')
        if (lt > 0) {
            val n = t.substring(0, lt).trim(' ', '"', '\t')
            if (n.isNotEmpty()) return n
        }
        var core = t
        val gt = t.indexOf('>')
        if (lt >= 0 && gt >= 0 && lt < gt) core = t.substring(lt + 1, gt)
        for (scheme in listOf("sips:", "sip:", "tel:")) {
            if (core.length >= scheme.length && core.substring(0, scheme.length).equals(scheme, ignoreCase = true)) {
                core = core.substring(scheme.length)
            }
        }
        val semi = core.indexOf(';')
        if (semi >= 0) core = core.substring(0, semi)
        return core.ifEmpty { L10n.s.unknownParty }
    }

    /** mm:ss, or h:mm:ss from one hour. Whole seconds, rounded down; negative (or NaN) clamps to zero. */
    fun formatDuration(t: Double): String {
        val total = if (t.isFinite() && t > 0.0) floor(t).toLong() else 0L
        val h = total / 3600
        val m = (total % 3600) / 60
        val s = total % 60
        return if (h > 0) "%d:%02d:%02d".format(h, m, s) else "%02d:%02d".format(m, s)
    }

    /**
     * Up to two initials for the badge next to a name ("Alice Smith" -> "AS", "600@pbx" -> "6", "" -> "?"). Uses the
     * first letters/digits of the first two words of the sanitised text; never shows a combining mark on its own.
     */
    fun initials(name: String): String {
        val clean = sanitize(name, 64)
        val local = clean.substringBefore('@')
        val words = local.split(' ', '.', '_', '-').filter { w -> w.any { it.isLetterOrDigit() } }
        val letters = words.take(2).mapNotNull { w ->
            val cps = codePoints(w, 64)
            cps.firstOrNull { Character.isLetterOrDigit(it) }?.let { String(Character.toChars(it)) }
        }
        val joined = (if (letters.size == 2 && words.size >= 2 && Character.isLetter(words[0].codePointAt(0))) letters else letters.take(1))
            .joinToString("").uppercase()
        return joined.ifEmpty { "?" }
    }
}
