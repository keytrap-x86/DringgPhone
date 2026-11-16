package org.dringg.phone.push

import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.Transport
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PushRegistrationTest {
    @Test fun neverAdvertisesTokenToPlaintextOrAnotherProvider() {
        val config = AccountConfiguration("user", "push.example:5061", transport = Transport.Tls)
        assertTrue(PushRegistrationPolicy.isGateway(config, "PUSH.EXAMPLE:5061"))
        assertFalse(PushRegistrationPolicy.isGateway(config, ""))
        assertFalse(PushRegistrationPolicy.isGateway(config, "provider.example"))
        assertFalse(PushRegistrationPolicy.isGateway(config.copy(transport = Transport.Tcp), "push.example:5061"))
        assertFalse(PushRegistrationPolicy.isGateway(config.copy(transport = Transport.Udp), "push.example:5061"))
    }

    @Test fun registrationTokenNeverAppearsInDiagnosticTextAndRejectsHeaderInjection() {
        val registration = PushRegistration("fcm", "123456789", "private:opaque-token_123")
        assertFalse(registration.toString().contains("private"))
        for (token in listOf("", "a".repeat(513), "token;pn-param=evil", "token\r\nHeader:value", "token?param=evil")) {
            assertFalse(PushRegistration.validToken(token))
        }
        assertTrue(PushRegistration.validToken("A._:~-9"))
    }
}
