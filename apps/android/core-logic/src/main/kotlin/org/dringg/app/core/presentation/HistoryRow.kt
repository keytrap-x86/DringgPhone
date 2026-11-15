package org.dringg.app.core.presentation

import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.HistoryEntry
import org.dringg.app.core.domain.Timestamp

/**
 * One call-history row as the History screen shows it (port of history_row.rs / HistoryRowPresentation.swift).
 *
 * The labels use only what the entry says. The core INFERS "missed" vs "declined" from the end status, so an incoming
 * call that was not answered and not missed is labelled "Not answered", never "declined by you". Every remote-controlled
 * string goes through [Text.sanitize].
 */
enum class HistoryKind { Outgoing, Incoming, Missed, NotAnswered }

/** What "Today"/"Yesterday" and clock times are relative to: injected, never read from the system. */
data class TimeContext(val now: Timestamp, val utcOffsetMinutes: Int)

data class HistoryRowPresentation(
    val id: Long,
    val kind: HistoryKind,
    /** "Missed", "Not answered", "Outgoing" or "Incoming". */
    val label: String,
    val icon: Icon,
    /** Missed incoming calls use the error colour (and the word "Missed": never colour alone). */
    val isMissed: Boolean,
    /** Sanitised display name, else the user part of the URI, else "Unknown caller". */
    val title: String,
    /** Sanitised "user@host" when it differs from the title. */
    val subtitle: String?,
    /** Sanitised "user@domain" of our account at call time. */
    val accountLabel: String?,
    val timeText: String,
    /** Talk time of an answered call ("00:12"). */
    val durationText: String?,
    /** Only for an outgoing call that did not connect: what the core recorded, e.g. "Not connected (486 Busy Here)". */
    val note: String?,
    val srtp: Boolean,
    /** Sanitised "user@host" for "Copy number or address"; null when there is nothing usable. */
    val copyText: String?,
    /** The entry has an address to call. */
    val canCallBack: Boolean,
    val accessibilityLabel: String,
) {
    companion object {
        const val COPY_LIMIT = 256

        fun make(e: HistoryEntry, ctx: TimeContext): HistoryRowPresentation {
            val kind = when {
                e.direction == CallDirection.Incoming && !e.answered && e.missed -> HistoryKind.Missed
                e.direction == CallDirection.Incoming && !e.answered -> HistoryKind.NotAnswered
                e.direction == CallDirection.Incoming -> HistoryKind.Incoming
                else -> HistoryKind.Outgoing
            }
            val (label, icon) = when (kind) {
                HistoryKind.Missed -> L10n.s.historyMissed to Icon.PhoneIncoming
                HistoryKind.NotAnswered -> L10n.s.historyNotAnswered to Icon.PhoneDown
                HistoryKind.Incoming -> L10n.s.historyIncoming to Icon.PhoneIncoming
                HistoryKind.Outgoing -> L10n.s.historyOutgoing to Icon.PhoneOutgoing
            }
            val display = Text.sanitize(e.remoteDisplay)
            val title = display.ifEmpty { Text.callerNameFromUri(e.remoteUri) }
            val address = Text.sanitize(Text.remotePartyName(e.remoteUri), COPY_LIMIT)
            val hasAddress = e.remoteUri.isNotBlank() && address.isNotEmpty() && address != L10n.s.unknownParty
            val subtitle = if (hasAddress && address != title) Text.sanitize(address) else null
            val account = Text.sanitize(e.accountLabel)

            val note = if (kind == HistoryKind.Outgoing && !e.answered) {
                val reason = Text.sanitize(e.endReason, 60)
                val detail = if (e.endSipStatus > 0) "${e.endSipStatus}${if (reason.isEmpty()) "" else " $reason"}" else reason
                if (detail.isEmpty()) L10n.s.notConnected else L10n.s.notConnectedWith(detail)
            } else {
                null
            }
            val duration = if (e.answered) Text.formatDuration(e.durationSecs) else null
            val time = timeText(e.startedAt ?: e.endedAt, ctx)

            val parts = mutableListOf(label, title)
            note?.let { parts += it }
            if (account.isNotEmpty()) parts += L10n.s.historyAccountA11y(account)
            parts += time
            duration?.let { parts += L10n.s.historyDurationA11y(it) }
            if (e.srtp) parts += L10n.s.historyEncrypted

            return HistoryRowPresentation(
                id = e.id,
                kind = kind,
                label = label,
                icon = icon,
                isMissed = kind == HistoryKind.Missed,
                title = title,
                subtitle = subtitle,
                accountLabel = account.ifEmpty { null },
                timeText = time,
                durationText = duration,
                note = note,
                srtp = e.srtp,
                copyText = if (hasAddress) address else null,
                canCallBack = hasAddress,
                accessibilityLabel = parts.joinToString(", "),
            )
        }

        /** Days since 1970-01-01 to (year, month, day), proleptic Gregorian (Howard Hinnant's algorithm). */
        private fun civilFromDays(z0: Long): Triple<Long, Int, Int> {
            val z = z0 + 719_468
            val era = Math.floorDiv(z, 146_097L)
            val doe = Math.floorMod(z, 146_097L)
            val yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365
            val y = yoe + era * 400
            val doy = doe - (365 * yoe + yoe / 4 - yoe / 100)
            val mp = (5 * doy + 2) / 153
            val d = (doy - (153 * mp + 2) / 5 + 1).toInt()
            val m = (if (mp < 10) mp + 3 else mp - 9).toInt()
            return Triple(if (m <= 2) y + 1 else y, m, d)
        }

        /**
         * "Today at 14:32", "Yesterday at 14:32", otherwise "2020-09-13 14:32" in English (24-hour, local time; the wording and the
         * date order follow the app language, not the JVM default locale).
         * null is "Unknown time".
         */
        fun timeText(t: Timestamp?, ctx: TimeContext): String {
            t ?: return L10n.s.unknownTime
            val off = ctx.utcOffsetMinutes.toLong() * 60
            val local = Math.floorDiv(t.millis, 1000L) + off
            val day = Math.floorDiv(local, 86_400L)
            val sod = Math.floorMod(local, 86_400L)
            val today = Math.floorDiv(Math.floorDiv(ctx.now.millis, 1000L) + off, 86_400L)
            val hm = "%02d:%02d".format(sod / 3600, (sod % 3600) / 60)
            if (day == today) return L10n.s.todayAt(hm)
            if (day == today - 1) return L10n.s.yesterdayAt(hm)
            val (y, m, d) = civilFromDays(day)
            return L10n.s.dateTime(y, m, d, hm)
        }
    }
}
