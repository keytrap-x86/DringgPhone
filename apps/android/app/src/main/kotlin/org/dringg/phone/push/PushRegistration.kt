package org.dringg.phone.push

import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.Transport

/** Transient RFC 8599 fields handed to the native binding, never to application state or diagnostics. */
class PushRegistration(val provider: String, val param: String, val prid: String) {
    init {
        require(provider.matches(Regex("[A-Za-z0-9-]{1,32}"))) { "Invalid push provider" }
        require(param.matches(Regex("[A-Za-z0-9._-]{1,255}"))) { "Invalid push application identifier" }
        require(validToken(prid)) { "Invalid push registration token" }
    }

    override fun toString(): String = "PushRegistration(<redacted>)"

    companion object {
        fun validToken(token: String): Boolean = token.matches(Regex("[A-Za-z0-9._:~\\-]{1,512}"))
    }
}

/** A device token must only reach the explicitly configured TLS gateway, never an arbitrary SIP provider. */
object PushRegistrationPolicy {
    fun isGateway(config: AccountConfiguration, gatewayDomain: String): Boolean =
        config.transport == Transport.Tls && gatewayDomain.isNotBlank() &&
            config.domain.trim().equals(gatewayDomain.trim(), ignoreCase = true)
}
