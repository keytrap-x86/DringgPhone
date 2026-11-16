package org.dringg.phone.push

import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.StoredSrtp
import org.dringg.app.core.domain.StoredTransport
import org.dringg.app.core.domain.Uuid
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.fail
import org.junit.Test

class HostedProviderParserTest {
    private val original = StoredAccount(Uuid.of(1), "alice", "sip.example.com:5061", authUsername = "auth@example.com",
        transport = StoredTransport.Tls, srtp = StoredSrtp.Mandatory,
        outboundProxy = "sip:proxy.example.com:5061;transport=tls;lr")

    @Test fun representsProviderAndProxyWithoutChangingOriginalSettings() {
        val upload = HostedProviderParser.from(original, "provider-fixture")
        assertEquals(HostedServer("sip.example.com", 5061, "tls"), upload.server)
        assertEquals(HostedServer("proxy.example.com", 5061, "tls"), upload.outboundProxy)
        assertEquals("sip.example.com", upload.domain)
        assertEquals("auth@example.com", upload.authUsername)
        assertEquals("mandatory", upload.srtp)
        assertEquals(300, upload.registrationExpiry)
        assertEquals("sip.example.com:5061", original.domain)
        assertFalse(upload.toString().contains("provider-fixture"))
    }

    @Test fun supportsBracketedIpv6AndSecureProxyScheme() {
        assertEquals(HostedServer("2001:4860:4860::8888", 5061, "tls"),
            HostedProviderParser.server("[2001:4860:4860::8888]:5061", "tls", false))
        assertEquals(HostedServer("proxy.example.com", 5061, "tls"),
            HostedProviderParser.server("sips:proxy.example.com;lr", "udp", true))
    }

    @Test fun rejectsUriInjectionAndUnrepresentableProxyParameters() {
        for (address in listOf("sip:user@provider.example", "provider.example/path", "provider.example?x=1", "provider.example:9999",
            "provider.example:abc", "provider.example ", "[:::]:5061", "999.999.999.999", "localhost")) {
            rejects { HostedProviderParser.server(address, "tls", false) }
        }
        for (proxy in listOf("sip:user@proxy.example", "sip:proxy.example;transport=tls;transport=tcp", "sip:proxy.example;ob",
            "sips:proxy.example;transport=udp", "sip:proxy.example;lr=1", "sip:proxy.example?header=value")) {
            rejects { HostedProviderParser.server(proxy, "tls", true) }
        }
    }

    @Test fun refusesSecurityAndExpiryChangesRatherThanSilentlyDowngrading() {
        rejects { HostedProviderParser.from(original.copy(transport = StoredTransport.Udp, srtpAllowInsecureSignaling = true), "fixture") }
        rejects { HostedProviderParser.from(original.copy(registrationExpirySeconds = 10), "fixture") }
        rejects { HostedProviderParser.from(original.copy(username = "alice@realm"), "fixture") }
        rejects { HostedProviderParser.from(original, "fixture\r\nheader") }
        rejects { HostedProviderParser.from(original, " fixture") }
        rejects { HostedProviderParser.from(original, "fixture ") }
        try { HostedProviderParser.from(original, ""); fail("missing credential accepted") }
        catch (error: HostedGatewayFailure) { assertEquals(HostedGatewayProblem.PasswordRequired, error.problem) }
    }

    private fun rejects(block: () -> Any?) {
        try { block(); fail("unsupported settings accepted") }
        catch (error: HostedGatewayFailure) { assertEquals(HostedGatewayProblem.UnsupportedSettings, error.problem) }
    }
}
