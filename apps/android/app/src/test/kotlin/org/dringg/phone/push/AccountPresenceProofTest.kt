package org.dringg.phone.push

import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.StoredTransport
import org.dringg.app.core.domain.Uuid
import org.junit.Assert.*
import org.junit.Test

class AccountPresenceProofTest {
    private val account = StoredAccount(Uuid.of(1), "Alice", "sip.example.com")

    @Test fun proofMatchesTheSharedUtf8LengthPrefixedProtocolVector() {
        assertEquals("4b717a03faac0a89b3d5a4a828af8082818949ce08e0f0a9aa24ef36a798126d", AccountPresenceProof.derive(account, "sëcret"))
    }

    @Test fun hostCasePortTransportAndDisplayDoNotSplitTheSameSipAccount() {
        val base = AccountPresenceProof.derive(account, "secret")
        assertEquals(base, AccountPresenceProof.derive(account.copy(domain = "SIP.EXAMPLE.COM.:5061", transport = StoredTransport.Tls, displayName = "Office"), "secret"))
        assertEquals(base, AccountPresenceProof.derive(account.copy(domain = "sips:sip.example.com:5090;transport=tls", authUsername = "Alice"), "secret"))
        assertEquals("xn--bcher-kva.example", AccountPresenceProof.canonicalHost("BÜCHER.example.:5060"))
        assertEquals("2001:db8::1", AccountPresenceProof.canonicalHost("[2001:DB8::1]:5061"))
    }

    @Test fun exactCredentialBytesAreSignificantAndSecretsNeverAppearInClaimDescription() {
        val base = AccountPresenceProof.derive(account, "secret")
        assertNotEquals(base, AccountPresenceProof.derive(account.copy(username = "alice"), "secret"))
        assertNotEquals(base, AccountPresenceProof.derive(account.copy(authUsername = "AuthAlice"), "secret"))
        assertNotEquals(base, AccountPresenceProof.derive(account, " secret"))
        val claim = HostedPresenceClaim(account.id, "Office", base)
        assertFalse(claim.toString().contains(base))
    }

    @Test fun expandedIpv6AndIdna2003MatchSharedBackendAndDesktopVectors() {
        val vectors = listOf(
            "[2001:0DB8:0:0:0:0:0:1]:5061" to "f01ab41f3e00d29663b3b8e4ccad14e6f04ad29aedeb363acbbf52cd5d54b63d",
            "faß.de" to "e4bf02dd659fc1736320506b9b47745230ee2546e62d48ec995942592749ebc3",
            "ς.gr" to "52043e92de6b3c6f09b81f334b7e8d68a9ff8913c695358b34db9cd51aad70c2",
            "a\u200Db.com" to "74c44e2fe87d16b592b9a145020348724243912b995ce460510758c4e04c22fd",
        )
        for ((domain, expected) in vectors) assertEquals(expected, AccountPresenceProof.derive(account.copy(domain = domain), "sëcret"))
        assertEquals("2001:db8::1", AccountPresenceProof.canonicalHost("[2001:0DB8:0:0:0:0:0:1]:5061"))
        assertEquals("::ffff:c000:280", AccountPresenceProof.canonicalHost("[::ffff:192.0.2.128]"))
        assertEquals("1::2:0:0:3:4", AccountPresenceProof.canonicalHost("1:0:0:2:0:0:3:4"))
    }

    @Test(expected = IllegalArgumentException::class) fun passwordlessAccountsNeverClaimAnUnauthenticatedGroup() {
        AccountPresenceProof.derive(account, "")
    }
}
