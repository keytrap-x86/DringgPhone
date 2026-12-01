package org.dringg.app.core.presentation

import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.StoredSrtp
import org.dringg.app.core.domain.StoredTransport
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.handoff.ParkProblem
import org.dringg.app.core.handoff.ParkSettings
import org.dringg.app.core.handoff.Pickup
import org.dringg.app.core.handoff.PickupProblem

/**
 * Editable state and validation rules of the add/edit account form (port of account_form.rs / AccountForm.swift). An
 * immutable value: the UI copies it on every edit. The core remains the authority on field syntax; only rules the UI
 * must enforce truthfully live here, plus the core's field limits (fixed-size C buffers).
 */
enum class Field { DisplayName, Username, Domain, AuthUsername, OutboundProxy, Transport, Srtp, Expiry, ParkTemplate, ParkSlots, PickupCode }

data class Problem(val field: Field, val message: String)

/** Core limits (`dg_saved_account` buffers hold at most capacity - 1 bytes) and the registration expiry maximum. */
object Limits {
    const val DISPLAY_NAME_BYTES = 127
    const val USERNAME_BYTES = 127
    const val AUTH_USERNAME_BYTES = 127
    const val DOMAIN_BYTES = 255
    const val OUTBOUND_PROXY_BYTES = 255
    const val MAX_EXPIRY_SECONDS = 86_400
}

data class AccountForm(
    val displayName: String = "",
    val username: String = "",
    val domain: String = "",
    val authUsername: String = "",
    val outboundProxy: String = "",
    val transport: StoredTransport = StoredTransport.Udp,
    val srtp: StoredSrtp = StoredSrtp.Disabled,
    val expiry: String = "",
    val allowInsecureSrtp: Boolean = false,
    val enabled: Boolean = true,
    /** Typed password (form input only, never in AppState). Empty on edit means "keep the saved one". Never pre-filled. */
    val password: String = "",
    val editingId: Uuid? = null,
    val hadPassword: Boolean = false,
    val tlsAvailable: Boolean = false,
    /** Why TLS cannot be selected (the engine's or app's reason), when [tlsAvailable] is false. */
    val tlsUnavailableReason: String? = null,
    /** "Move to device": the park transfer template ("8{slot}") and the slot range ("701-720"); both empty = off. */
    val parkTemplate: String = "",
    val parkSlots: String = "",
    /** The call pickup code ("**"); empty = off. */
    val pickupCode: String = "",
) {
    /** The password never appears in logs or crash reports. */
    override fun toString(): String =
        "AccountForm(username=$username, domain=$domain, transport=$transport, srtp=$srtp, " +
            "password=${if (password.isEmpty()) "<empty>" else "<redacted>"})"

    /** Shown when TLS cannot be selected. Verification is never switched off as a workaround. */
    val tlsUnavailableExplanation: String
        get() {
            val why = tlsUnavailableReason?.trim()?.takeIf { it.isNotEmpty() }?.let { Text.sanitize(it, 200) }
                ?.takeIf { it.isNotEmpty() } ?: L10n.s.tlsEngineCouldNotEnable
            return L10n.s.tlsUnavailable(why)
        }

    fun isTransportSelectable(t: StoredTransport) = t != StoredTransport.Tls || tlsAvailable

    /**
     * SRTP optional/mandatory without TLS needs the explicit opt-in (the core refuses it otherwise). On a TLS account the
     * SDES keys travel inside the encrypted signalling, so no opt-in exists or is shown.
     */
    val srtpNeedsInsecureOptIn: Boolean get() = srtp != StoredSrtp.Disabled && transport != StoredTransport.Tls

    val passwordPlaceholder: String
        get() = if (hadPassword) L10n.s.passwordKeepSaved else L10n.s.passwordOptional

    /** null = invalid. Blank = 0 (core default). */
    private val parsedExpiry: Int?
        get() {
            val t = expiry.trim()
            if (t.isEmpty()) return 0
            if (!t.all { it in '0'..'9' } || t.length > 9) return null
            return t.toInt().takeIf { it <= Limits.MAX_EXPIRY_SECONDS }
        }

    val problems: List<Problem>
        get() {
            val p = mutableListOf<Problem>()
            if (username.isBlank()) p += Problem(Field.Username, L10n.s.enterUserName)
            if (domain.isBlank()) p += Problem(Field.Domain, L10n.s.enterServer)
            fun tooLong(s: String, max: Int) = s.trim().encodeToByteArray().size > max
            fun badChars(s: String) = s.any { Character.isISOControl(it) && it != '\t' }
            for ((field, s, max) in listOf(
                Triple(Field.DisplayName, displayName, Limits.DISPLAY_NAME_BYTES),
                Triple(Field.Username, username, Limits.USERNAME_BYTES),
                Triple(Field.AuthUsername, authUsername, Limits.AUTH_USERNAME_BYTES),
                Triple(Field.Domain, domain, Limits.DOMAIN_BYTES),
                Triple(Field.OutboundProxy, outboundProxy, Limits.OUTBOUND_PROXY_BYTES),
            )) {
                if (tooLong(s, max)) p += Problem(field, L10n.s.fieldTooLong(field, max))
                else if (badChars(s)) p += Problem(field, L10n.s.fieldControlCharacters(field))
            }
            if (transport == StoredTransport.Tls && !tlsAvailable) p += Problem(Field.Transport, tlsUnavailableExplanation)
            if (srtpNeedsInsecureOptIn && !allowInsecureSrtp) {
                p += Problem(Field.Srtp, L10n.s.srtpNeedsOptIn)
            }
            if (parsedExpiry == null) {
                p += Problem(Field.Expiry, L10n.s.expiryInvalid(Limits.MAX_EXPIRY_SECONDS))
            }
            when (park.check().second) {
                ParkProblem.TemplateMissing -> p += Problem(Field.ParkTemplate, L10n.s.moveSettingsCodeMissing)
                ParkProblem.SlotsMissing -> p += Problem(Field.ParkSlots, L10n.s.moveSettingsSlotsMissing)
                ParkProblem.TemplateInvalid -> p += Problem(Field.ParkTemplate, L10n.s.moveSettingsCodeInvalid)
                ParkProblem.SlotsInvalid -> p += Problem(Field.ParkSlots, L10n.s.moveSettingsSlotsInvalid)
                ParkProblem.Ok, ParkProblem.NotConfigured -> Unit
            }
            if (Pickup.checkCode(pickupCode).second == PickupProblem.Invalid) p += Problem(Field.PickupCode, L10n.s.pickupSettingsInvalid)
            return p
        }

    fun problem(f: Field): String? = problems.firstOrNull { it.field == f }?.message

    /** The "Move to device" settings as typed (validated by [problems]). */
    val park: ParkSettings get() = ParkSettings(parkTemplate, parkSlots)
    val canSave: Boolean get() = problems.isEmpty()
    /** The first reason Save is disabled, for a hint next to the button. */
    val saveBlockedReason: String? get() = problems.firstOrNull()?.message

    /**
     * Settings to persist / hand to the core. Strings are trimmed; the core validates the rest. `newId` is used when this
     * form does not edit an existing account.
     */
    fun settings(newId: Uuid): StoredAccount {
        fun nz(s: String) = s.trim().ifEmpty { null }
        return StoredAccount(
            id = editingId ?: newId,
            username = username.trim(),
            domain = domain.trim(),
            displayName = nz(displayName),
            authUsername = nz(authUsername),
            outboundProxy = nz(outboundProxy),
            transport = transport,
            srtp = srtp,
            registrationExpirySeconds = parsedExpiry ?: 0,
            // Only meaningful (and only stored) when SRTP is on without TLS.
            srtpAllowInsecureSignaling = srtpNeedsInsecureOptIn && allowInsecureSrtp,
            enabled = enabled,
            hasPassword = hadPassword || password.isNotEmpty(),
            sortOrder = 0,
        )
    }

    companion object {
        val INSECURE_SRTP_WARNING: String get() = L10n.s.insecureSrtpWarning

        fun new(tlsAvailable: Boolean, tlsUnavailableReason: String?) =
            AccountForm(tlsAvailable = tlsAvailable, tlsUnavailableReason = tlsUnavailableReason)

        fun editing(a: StoredAccount, tlsAvailable: Boolean, tlsUnavailableReason: String?, park: ParkSettings = ParkSettings(),
            pickupCode: String = "") = AccountForm(
            displayName = a.displayName ?: "",
            username = a.username,
            domain = a.domain,
            authUsername = a.authUsername ?: "",
            outboundProxy = a.outboundProxy ?: "",
            transport = a.transport,
            srtp = a.srtp,
            expiry = if (a.registrationExpirySeconds == 0) "" else a.registrationExpirySeconds.toString(),
            allowInsecureSrtp = a.srtpAllowInsecureSignaling,
            enabled = a.enabled,
            password = "",
            editingId = a.id,
            hadPassword = a.hasPassword,
            tlsAvailable = tlsAvailable,
            tlsUnavailableReason = tlsUnavailableReason,
            parkTemplate = park.template,
            parkSlots = park.slots,
            pickupCode = pickupCode,
        )
    }
}

/** How the SIP signalling of an account is protected. Says nothing about the media (see the SRTP lock on a call). */
data class SignallingSecurity(val isEncrypted: Boolean, val text: String, val detail: String) {
    companion object {
        fun make(t: StoredTransport) = when (t) {
            StoredTransport.Tls -> SignallingSecurity(true, L10n.s.signallingTls, L10n.s.signallingTlsDetail)
            StoredTransport.Udp, StoredTransport.Tcp -> SignallingSecurity(false, L10n.s.signallingPlain, L10n.s.signallingPlainDetail)
        }
    }
}
