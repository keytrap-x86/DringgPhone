package org.dringg.phone.push

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class PushPayloadPolicyTest {
    private val token = "2b4b7ac5-7b95-4c2a-ab4e-68609eef8cc1"
    private val now = 1_800_000_000L
    private fun data(id: String = token, timestamp: String = now.toString()) = mapOf(
        "call_token" to id, "ts" to timestamp, "caller_name" to "private caller", "caller_number" to "sip:private@example.com",
    )

    @Test fun acceptsOnlyFreshHighPriorityGatewayDataAndRedactsPayload() {
        val policy = PushPayloadPolicy()
        assertNull(policy.accept(data(), now, false))
        val accepted = policy.accept(data(), now, true)!!
        assertEquals(token, accepted.callToken)
        assertEquals("PushWakePayload(<redacted>)", accepted.toString())
        assertFalse(accepted.toString().contains("private"))
    }

    @Test fun rejectsStaleFutureOverflowAndMalformedTimestamps() {
        for (timestamp in listOf("", "-1", "+1800000000", "1.8e9", "99999999999999999999", (now - 61).toString(), (now + 11).toString())) {
            assertNull(timestamp, PushPayloadPolicy().accept(data(timestamp = timestamp), now, true))
        }
        assertNotNull(PushPayloadPolicy().accept(data(timestamp = (now - 60).toString()), now, true))
        assertNotNull(PushPayloadPolicy().accept(data(timestamp = (now + 10).toString()), now, true))
        assertNull(PushPayloadPolicy().accept(data(), Long.MAX_VALUE, true))
    }

    @Test fun rejectsMissingExtraMalformedOrOversizedFields() {
        assertNull(PushPayloadPolicy().accept(data() - "ts", now, true))
        assertNull(PushPayloadPolicy().accept(data() + ("unexpected" to "value"), now, true))
        for (bad in listOf("1-1-1-1-1", "$token\n", ";token", "not-a-uuid")) {
            assertNull(PushPayloadPolicy().accept(data(id = bad), now, true))
        }
        assertNull(PushPayloadPolicy().accept(data() + ("caller_name" to "x".repeat(513)), now, true))
        assertNull(PushPayloadPolicy().accept(data() + ("caller_number" to "x".repeat(513)), now, true))
    }

    @Test fun suppressesCaseInsensitiveDuplicatesWithinBoundedReplayWindow() {
        val policy = PushPayloadPolicy(capacity = 2)
        assertNotNull(policy.accept(data(), now, true))
        assertNull(policy.accept(data(id = token.uppercase()), now + 1, true))
        assertNotNull(policy.accept(data(id = "11111111-1111-4111-8111-111111111111"), now + 1, true))
        assertNotNull(policy.accept(data(id = "22222222-2222-4222-8222-222222222222"), now + 2, true))
        // Capacity is bounded; an evicted token still has to pass freshness validation.
        assertNull(policy.accept(data(), now + 61, true))
        assertNotNull(policy.accept(data(timestamp = (now + 70).toString()), now + 70, true))
    }
}
