package org.dringg.app.core

import org.dringg.app.core.links.DialLink
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class DialLinkTest {
    @Test fun parsesValidTelLinksAndStripsVisualSeparatorsAndParams() {
        assertEquals("+33123456789", DialLink.parse("tel:+33-1-23-45-67-89"))
        assertEquals("+15551234567", DialLink.parse("TEL:%2B1%20(555)%20123-4567"))
        assertEquals("1001", DialLink.parse("tel:1001;phone-context=+1"))
        assertEquals("*67#123", DialLink.parse("tel:*67#123"))
    }

    @Test fun parsesValidSipAndSipsLinksAndStripsPasswordsHeadersAndParams() {
        assertEquals("sip:alice@pbx.example", DialLink.parse("sip:alice@pbx.example"))
        assertEquals("sips:bob@pbx.example:5061", DialLink.parse("SIPS:bob@pbx.example:5061"))
        assertEquals("sip:alice@pbx.example", DialLink.parse("sip:alice:s3cr3t@pbx.example;transport=tls?Subject=Hi"))
        assertEquals("sip:1002@pbx.example", DialLink.parse("sip:1002@pbx.example?X-Injected=1"))
        assertEquals("sip:pbx.example", DialLink.parse("sip:pbx.example;lr"))
    }

    @Test fun rejectsHostileMalformedAndUnsupportedLinks() {
        assertNull(DialLink.parse(null))
        assertNull(DialLink.parse(""))
        assertNull(DialLink.parse("   "))
        assertNull(DialLink.parse("https://example.com"))
        assertNull(DialLink.parse("javascript:alert(1)"))
        assertNull(DialLink.parse("tel:"))
        assertNull(DialLink.parse("tel:abc"))
        assertNull(DialLink.parse("tel:+123\r\n456"))
        assertNull(DialLink.parse("tel:+123%0d%0a456"))
        assertNull(DialLink.parse("tel:+123%2"))
        assertNull(DialLink.parse("tel:+123%ZZ"))
        assertNull(DialLink.parse("sip:alice@pbx.example\nINVITE"))
        assertNull(DialLink.parse("sip:alíce@pbx.example"))
        assertNull(DialLink.parse("sip:@pbx.example"))
        assertNull(DialLink.parse("sip:alice@"))
        assertNull(DialLink.parse("tel:" + "1".repeat(257)))
        assertNull(DialLink.parse("sip:" + "a".repeat(250) + "@pbx.example"))
    }
}
