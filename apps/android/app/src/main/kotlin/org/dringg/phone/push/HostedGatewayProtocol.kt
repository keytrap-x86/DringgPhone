package org.dringg.phone.push

import java.net.IDN
import java.net.Inet6Address
import java.net.InetAddress
import java.util.Locale
import org.dringg.app.core.domain.SrtpMode
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Uuid

enum class HostedGatewayProblem {
    Storage, Network, Unauthorized, Rejected, Conflict, Response, PasswordRequired, UnsupportedSettings,
    NotificationsRequired, PushRegistrationPending, SetupInProgress, DisableBeforeEdit, AccountDisabled, CallInProgress, Busy, Cleanup,
    DeviceNotReady, GatewayRouteRequired,
}

class HostedGatewayFailure(val problem: HostedGatewayProblem) : Exception("Hosted calling: ${problem.name}")

/** Transient native credentials. Deliberately not a data class and never included in UI state. */
class GatewayRoute(val username: String, val domain: String, val password: String, val desiredEnabled: Boolean = true, val remoteId: String? = null) {
    override fun toString(): String = "GatewayRoute(<redacted>)"
}

class HostedGatewaySession(val installationId: String, val tenantId: String, val bearer: String) {
    override fun toString(): String = "HostedGatewaySession(<redacted>)"
}

data class HostedRouteMetadata(
    val account: Uuid, val remoteId: String, val revision: Int, val username: String, val domain: String,
    val desiredEnabled: Boolean = true, val pendingAvailability: Boolean = false,
    val localAvailabilityOnly: Boolean = false,
)

enum class HostedProviderStatus { Pending, Registered, Failed, Disabled, Unknown }

/** Credential-free observation. Never use phone-to-gateway registration as upstream provider evidence. */
data class HostedAccountStatus(
    val remoteId: String, val revision: Int, val desiredEnabled: Boolean,
    val providerStatus: HostedProviderStatus, val observedAt: Long?, val configurationReady: Boolean,
)

enum class HostedDeviceKind { Desktop, Mobile }
data class HostedMasterDevice(val installationId: String, val name: String, val kind: HostedDeviceKind)
data class HostedRealtimeAccount(
    val accountId: String,
    val label: String,
    val master: HostedMasterDevice?,
    /** Negotiated explicit peer-withdrawal epoch. Absent on older servers. Never inferred from the global revision. */
    val directRegistrationEpoch: Long? = null,
    /** Negotiated upstream provider status for gateway accounts. Absent for direct accounts or older servers. */
    val providerStatus: HostedProviderStatus? = null,
    val observedAt: Long? = null,
)
data class HostedRealtimeDevice(val installationId: String, val name: String, val kind: HostedDeviceKind, val online: Boolean)
/** Safe, session-only routing observation. A failed or expired sync must discard this snapshot. */
data class HostedRealtimeSnapshot(
    val revision: Long, val leaseSeconds: Int, val accounts: List<HostedRealtimeAccount>, val devices: List<HostedRealtimeDevice>,
    /** This installation's handoff revision; null from a gateway without "Move to device" (no handoff request then). */
    val handoffRevision: Long? = null,
)

/** Sensitive, transient account claim. Never include the proof in UI state or diagnostics. */
class HostedPresenceClaim(val account: Uuid, val label: String, val proof: String) {
    override fun toString(): String = "HostedPresenceClaim(<redacted>)"
}

data class HostedPresenceAccount(val remoteId: String, val account: Uuid, val label: String, val gateway: Boolean)

enum class HostedPhoneConnection { Off, Connected, Connecting, Disconnecting, Failed }
enum class HostedProviderDisplay { PausePending, Disabled, Registered, Failed, Connecting, Unknown }

object HostedAccountPresentation {
    fun phone(desiredEnabled: Boolean, registration: org.dringg.app.core.domain.RegistrationState?, locallyEnabled: Boolean = desiredEnabled): HostedPhoneConnection = when {
        !desiredEnabled && locallyEnabled -> HostedPhoneConnection.Disconnecting
        !desiredEnabled -> HostedPhoneConnection.Off
        registration == org.dringg.app.core.domain.RegistrationState.Registered -> HostedPhoneConnection.Connected
        registration == org.dringg.app.core.domain.RegistrationState.Failed -> HostedPhoneConnection.Failed
        else -> HostedPhoneConnection.Connecting
    }
    fun provider(desiredEnabled: Boolean, pending: Boolean, status: HostedAccountStatus?): HostedProviderDisplay = when {
        !desiredEnabled && (pending || status == null || status.desiredEnabled || status.providerStatus != HostedProviderStatus.Disabled) -> HostedProviderDisplay.PausePending
        !desiredEnabled -> HostedProviderDisplay.Disabled
        pending || status == null -> HostedProviderDisplay.Unknown
        !status.desiredEnabled -> HostedProviderDisplay.Disabled
        status.providerStatus == HostedProviderStatus.Registered -> HostedProviderDisplay.Registered
        status.providerStatus == HostedProviderStatus.Failed -> HostedProviderDisplay.Failed
        status.providerStatus == HostedProviderStatus.Pending -> HostedProviderDisplay.Connecting
        else -> HostedProviderDisplay.Unknown
    }
}

class HostedCreatedAccount(val remoteId: String, val revision: Int, val route: GatewayRoute, val localAvailabilityOnly: Boolean = false) {
    override fun toString(): String = "HostedCreatedAccount(<redacted>)"
}

data class HostedServer(val host: String, val port: Int, val transport: String)

/** Explicit upload only: contains the original provider credential and must not be retained in state. */
class HostedProviderUpload(
    val server: HostedServer, val username: String, val password: String, val authUsername: String?,
    val domain: String, val outboundProxy: HostedServer?, val srtp: String, val registrationExpiry: Int,
) {
    override fun toString(): String = "HostedProviderUpload(<redacted>)"
}

/** Understand supported SIP server/proxy syntax; refuse fields the gateway cannot faithfully reproduce. */
object HostedProviderParser {
    fun from(settings: StoredAccount, password: String): HostedProviderUpload {
        val config = settings.configuration()
        val transport = when (config.transport.raw) { 0 -> "udp"; 1 -> "tcp"; 2 -> "tls"; else -> unsupported() }
        val server = server(settings.domain, transport, allowUri = false)
        val proxy = settings.outboundProxy?.takeIf { it.isNotBlank() }?.let { server(it, transport, allowUri = true) }
        if (!Regex("[A-Za-z0-9_.+%\\-]{1,128}").matches(settings.username) ||
            Regex("%(?![0-9a-fA-F]{2})").containsMatchIn(settings.username)) unsupported()
        val auth = settings.authUsername?.takeIf { it.isNotEmpty() }
        if (auth != null && !Regex("[A-Za-z0-9_.+%@~\\-]{1,128}").matches(auth)) unsupported()
        if (password.isEmpty()) throw HostedGatewayFailure(HostedGatewayProblem.PasswordRequired)
        if (password.encodeToByteArray().size > 512 || password.any { it.code < 32 || it.code == 127 } ||
            password.startsWith(' ') || password.endsWith(' ')) unsupported()
        val srtp = when (config.srtp) {
            SrtpMode.Disabled -> "no"; SrtpMode.Optional -> "optional"; SrtpMode.Mandatory -> "mandatory"; else -> unsupported()
        }
        if (srtp != "no" && transport != "tls") unsupported()
        val expiry = settings.registrationExpirySeconds.takeUnless { it == 0 } ?: 300
        if (expiry !in 60..3600) unsupported()
        return HostedProviderUpload(server, settings.username, password, auth, server.host, proxy, srtp, expiry)
    }

    fun server(raw: String, defaultTransport: String, allowUri: Boolean): HostedServer {
        if (defaultTransport !in setOf("udp", "tcp", "tls")) unsupported()
        if (raw != raw.trim() || raw.isEmpty() || raw.length > 1024 || raw.any { it.code < 33 || it.code == 127 }) unsupported()
        var address = raw
        var transport = defaultTransport
        var secureScheme = false
        if (address.startsWith("sips:", ignoreCase = true)) {
            if (!allowUri) unsupported()
            secureScheme = true
            transport = "tls"
            address = address.substring(5)
        } else if (address.startsWith("sip:", ignoreCase = true)) {
            if (!allowUri) unsupported()
            address = address.substring(4)
        }
        val parts = address.split(';')
        address = parts.first()
        if (!allowUri && parts.size != 1) unsupported()
        val used = mutableSetOf<String>()
        for (parameter in parts.drop(1)) {
            val key = parameter.substringBefore('=').lowercase(Locale.ROOT)
            if (!used.add(key)) unsupported()
            when {
                parameter.equals("lr", ignoreCase = true) -> Unit
                key == "transport" && parameter.contains('=') -> {
                    transport = parameter.substringAfter('=').lowercase(Locale.ROOT)
                    if (transport !in setOf("udp", "tcp", "tls") || secureScheme && transport != "tls") unsupported()
                }
                else -> unsupported()
            }
        }
        val host: String
        val portText: String?
        if (address.startsWith('[')) {
            val end = address.indexOf(']')
            if (end <= 1) unsupported()
            host = address.substring(1, end).lowercase(Locale.ROOT)
            if (!host.contains(':') || !host.matches(Regex("[0-9a-f:]+"))) unsupported()
            if (try { InetAddress.getByName(host) !is Inet6Address } catch (_: Exception) { true }) unsupported()
            val suffix = address.substring(end + 1)
            if (suffix.isNotEmpty() && !suffix.startsWith(':')) unsupported()
            portText = suffix.takeIf { it.isNotEmpty() }?.substring(1)
        } else {
            if (address.count { it == ':' } > 1) unsupported()
            val rawHost = address.substringBefore(':')
            host = try { IDN.toASCII(rawHost, IDN.USE_STD3_ASCII_RULES).lowercase(Locale.ROOT).removeSuffix(".") }
                catch (_: IllegalArgumentException) { unsupported() }
            if (host.length !in 1..253 || !host.contains('.') || host.split('.').any {
                    !it.matches(Regex("[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?"))
                }) unsupported()
            if (host.matches(Regex("[0-9.]+")) && (host.split('.').size != 4 || host.split('.').any {
                    (it.toIntOrNull() ?: -1) !in 0..255 || it.length > 1 && it.startsWith('0')
                })) unsupported()
            portText = address.takeIf { it.contains(':') }?.substringAfter(':')
        }
        val port = if (portText == null) { if (transport == "tls") 5061 else 5060 }
            else portText.takeIf { it.isNotEmpty() && it.all(Char::isDigit) }?.toIntOrNull() ?: unsupported()
        if (port !in setOf(5060, 5061)) unsupported()
        return HostedServer(host, port, transport)
    }

    private fun unsupported(): Nothing = throw HostedGatewayFailure(HostedGatewayProblem.UnsupportedSettings)
}

interface HostedGatewayApi {
    /** Best effort cancellation of a held observation only; never cancels an explicit mutation/renewal. */
    fun pendingRealtimeWaitCancellation(): (() -> Unit)? = null
    fun existingAccountRoute(session: HostedGatewaySession, remoteId: String): HostedCreatedAccount =
        throw HostedGatewayFailure(HostedGatewayProblem.Response)
    fun setMasterPreference(session: HostedGatewaySession, remoteId: String, receiveHere: Boolean): HostedRealtimeSnapshot =
        throw HostedGatewayFailure(HostedGatewayProblem.Response)
    fun realtimeSync(session: HostedGatewaySession, name: String, readyAccounts: Set<String>, afterRevision: Long?, enabledAccounts: Set<String> = readyAccounts, gatewayReadyAccounts: Set<String> = emptySet()): HostedRealtimeSnapshot =
        throw HostedGatewayFailure(HostedGatewayProblem.Response)
    fun replacePresenceAccounts(session: HostedGatewaySession, accounts: List<HostedPresenceClaim>): List<HostedPresenceAccount> =
        throw HostedGatewayFailure(HostedGatewayProblem.Response)
    fun createAccount(session: HostedGatewaySession, id: Uuid, label: String, provider: HostedProviderUpload): HostedCreatedAccount
    fun setAccountEnabled(session: HostedGatewaySession, remoteId: String, enabled: Boolean): HostedAccountStatus
    fun accountStatus(session: HostedGatewaySession, remoteId: String): HostedAccountStatus
    fun deleteAccount(session: HostedGatewaySession, remoteId: String)
    fun registerToken(session: HostedGatewaySession, token: String)
    fun deleteToken(session: HostedGatewaySession)
    fun revokeInstallation(session: HostedGatewaySession)

    // "Move to device" (/v1/handoff/ endpoints). Strict parsing in core-logic HandoffWire; failures never throw: they are null
    // (peers, list) or HandoffStatus.Unreachable. The defaults keep test doubles and older adapters compiling.
    fun handoffPeers(session: HostedGatewaySession, accountId: String): org.dringg.app.core.handoff.HandoffFetch<List<org.dringg.app.core.handoff.HandoffPeer>> =
        org.dringg.app.core.handoff.HandoffFetch.failed()
    fun handoffList(session: HostedGatewaySession): org.dringg.app.core.handoff.HandoffFetch<List<org.dringg.app.core.handoff.HandoffRecord>> =
        org.dringg.app.core.handoff.HandoffFetch.failed()
    fun handoffOffer(session: HostedGatewaySession, offer: org.dringg.app.core.handoff.HandoffOffer): org.dringg.app.core.handoff.HandoffReply =
        org.dringg.app.core.handoff.HandoffReply(org.dringg.app.core.handoff.HandoffStatus.Unreachable)
    fun handoffAct(session: HostedGatewaySession, action: org.dringg.app.core.handoff.HandoffAction, handoffId: String): org.dringg.app.core.handoff.HandoffReply =
        org.dringg.app.core.handoff.HandoffReply(org.dringg.app.core.handoff.HandoffStatus.Unreachable)
}

interface HostedGatewayStorage {
    /** Remove an obsolete encrypted setup capability; existing sessions and routes stay intact. */
    fun removeDeprecatedDeviceSetup() {}
    fun session(): HostedGatewaySession?
    fun saveSession(session: HostedGatewaySession)
    fun routes(): Map<Uuid, HostedRouteMetadata>
    fun saveRoute(account: Uuid, created: HostedCreatedAccount)
    fun route(account: Uuid): GatewayRoute?
    fun saveAvailability(account: Uuid, enabled: Boolean, pending: Boolean, revision: Int? = null)
    fun pendingTokenRemoval(): Boolean
    fun setPendingTokenRemoval(pending: Boolean)
    fun removeRoute(account: Uuid)
    fun clearRoutes()
    fun removeSession()
}
