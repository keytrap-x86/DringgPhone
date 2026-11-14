package org.dringg.app.core.presentation

import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.platform.InterfaceKind
import org.dringg.app.core.state.AppState

/**
 * Settings > About > Diagnostics: the pure parts (port of the iOS app's Diagnostics.swift): a bounded in-memory ring of
 * engine log lines and the report text shown on screen and shared/copied. No addresses, SSIDs or interface names from
 * the app itself; the core's log lines DO contain server and local IP addresses, which the screen says.
 */
enum class LogSeverity(val tag: String) { Error("ERROR"), Warn("WARN"), Info("INFO"), Debug("DEBUG"), Trace("TRACE"), Other("LOG") }

data class LogLine(val time: Timestamp, val level: LogSeverity, val message: String)

/**
 * Bounded in-memory ring of the latest engine log lines. Filled from the binding's log handler (the shim's log thread);
 * one lock and one array write per line, never touches the disk, never calls back into the engine.
 */
class LogRingBuffer(capacity: Int = 1000) {
    val capacity: Int = capacity.coerceAtLeast(1)
    private val lock = Any()
    private val storage = ArrayList<LogLine>(this.capacity)
    private var head = 0
    private var total = 0L

    fun append(level: LogSeverity, message: String, time: Timestamp) {
        // One line per entry: control characters (newlines, tabs, ESC) become spaces.
        val clean = buildString(message.length) { for (c in message) append(if (Character.isISOControl(c)) ' ' else c) }
        val line = LogLine(time, level, clean)
        synchronized(lock) {
            if (storage.size < capacity) storage += line else {
                storage[head] = line
                head = (head + 1) % capacity
            }
            total++
        }
    }

    /** Oldest first. */
    fun lines(): List<LogLine> = synchronized(lock) {
        if (storage.size < capacity || head == 0) storage.toList() else storage.subList(head, storage.size) + storage.subList(0, head)
    }

    /** Lines ever appended (to detect changes cheaply). */
    val totalAppended: Long get() = synchronized(lock) { total }

    fun clear() = synchronized(lock) { storage.clear(); head = 0 }
}

/** The engine log level chosen in Diagnostics. The core takes it at engine creation: a choice applies from the next launch. */
enum class DiagnosticsLogLevel(val title: String) {
    Info("Info"), Debug("Debug"), Trace("Trace");

    companion object {
        const val KEY = "diagnosticsLogLevel"
        fun fromStored(s: String?): DiagnosticsLogLevel = entries.find { it.name.equals(s, ignoreCase = true) } ?: Info

        /** The level for THIS launch from the stored choice, and what to store back: Trace is used for ONE launch only. */
        fun forLaunch(stored: DiagnosticsLogLevel): Pair<DiagnosticsLogLevel, DiagnosticsLogLevel> =
            stored to (if (stored == Trace) Info else stored)
    }
}

/** What the report says about the network: no addresses, SSIDs, interface or carrier names. */
data class NetworkSummary(
    val connected: Boolean,
    val validated: Boolean,
    val interfaces: List<InterfaceKind>,
    val ipv4: Boolean,
    val ipv6: Boolean,
    val metered: Boolean,
    val dnsServerCount: Int,
) {
    val text: String
        get() {
            fun yn(b: Boolean) = if (b) "yes" else "no"
            val kinds = if (interfaces.isEmpty()) "none" else interfaces.joinToString(", ") { it.label }
            return "Network: ${if (connected) "connected" else "not connected"}; validated: ${yn(validated)}; " +
                "interfaces: $kinds; IPv4: ${yn(ipv4)}; IPv6: ${yn(ipv6)}; metered: ${yn(metered)}; DNS servers: $dnsServerCount"
        }
}

/**
 * What the report says about TLS trust: whether the engine has TLS, how many certificate authorities the bundle holds
 * and whether the bundle file exists. Never the certificates themselves, never the path's contents.
 */
data class TlsTrustSummary(
    val enabled: Boolean,
    val caCount: Int,
    val bundlePresent: Boolean,
    val source: String,
    /** Why TLS is off (sanitised), null when it is on. */
    val reason: String? = null,
) {
    val text: String
        get() {
            val state = if (enabled) "on (certificates verified)" else "off"
            val why = if (!enabled && !reason.isNullOrBlank()) "; reason: ${Text.sanitize(reason, 160)}" else ""
            return "TLS: $state; trust: $source; certificate authorities: $caCount; bundle file: ${if (bundlePresent) "present" else "missing"}$why"
        }
}

object DiagnosticsReport {
    data class AccountLine(
        val title: String,
        val transport: String,
        val srtp: String,
        val enabled: Boolean,
        val registration: String,
        val sipStatus: Int,
        val reason: String,
        val note: String?,
    )

    fun accounts(s: AppState): List<AccountLine> = s.profiles.map { p ->
        val r = s.registrationOf(p)
        val reg = when (val st = r?.registration) {
            RegistrationState.Registered -> "registered"
            RegistrationState.InProgress -> "registering"
            RegistrationState.Failed -> "failed"
            RegistrationState.Unregistered, null -> "not registered"
            is RegistrationState.Unknown -> "unknown(${st.value})"
        }
        val note = if (p.passwordRequired) "password required" else p.engineError?.let { "engine: " + Text.sanitize(it, 120) }
        AccountLine(
            title = Text.sanitize(p.settings.title, 120),
            transport = p.settings.transport.label,
            srtp = p.settings.srtp.label.lowercase(),
            enabled = p.settings.enabled,
            registration = reg,
            sipStatus = r?.lastSipStatus ?: 0,
            reason = Text.sanitize(r?.lastReason ?: "", 120),
            note = note,
        )
    }

    fun accountText(a: AccountLine): String {
        val sb = StringBuilder("${a.title} [${a.transport}, SRTP ${a.srtp}${if (a.enabled) "" else ", turned off"}]: ${a.registration}")
        if (a.sipStatus > 0) sb.append(" ${a.sipStatus}")
        if (a.reason.isNotEmpty()) sb.append(" ${a.reason}")
        a.note?.let { sb.append(" ($it)") }
        return sb.toString()
    }

    /** "HH:mm:ss.SSS" in local time (offset in minutes), locale independent. */
    fun timeOfDay(t: Timestamp, utcOffsetMinutes: Int): String {
        val ms = Math.floorMod(t.millis + utcOffsetMinutes * 60_000L, 86_400_000L)
        return "%02d:%02d:%02d.%03d".format(ms / 3_600_000, (ms / 60_000) % 60, (ms / 1000) % 60, ms % 1000)
    }

    fun logText(lines: List<LogLine>, utcOffsetMinutes: Int): String =
        lines.joinToString("\n") { "${timeOfDay(it.time, utcOffsetMinutes)} ${it.level.tag} ${it.message}" }

    /** The whole report: header, network, accounts, then the log. */
    fun make(
        app: String,
        system: String,
        engine: String,
        logLevel: String,
        network: NetworkSummary?,
        accounts: List<AccountLine>,
        log: List<LogLine>,
        utcOffsetMinutes: Int,
        tls: TlsTrustSummary? = null,
    ): String {
        val t = mutableListOf(
            "Dringg Phone diagnostics", "App: $app", "System: $system", "Engine: $engine", "Log level this launch: $logLevel",
            network?.text ?: "Network: unknown",
        )
        tls?.let { t += it.text }
        t += "Accounts:"
        t += if (accounts.isEmpty()) listOf("  none") else accounts.map { "  " + accountText(it) }
        t += "Engine log (last ${log.size} lines):"
        t += logText(log, utcOffsetMinutes)
        return t.joinToString("\n")
    }
}
