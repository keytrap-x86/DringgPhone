package org.dringg.phone.push

import org.junit.Assert.*
import org.junit.Test

class RealtimeLeasePolicyTest {
    @Test fun replyAgeNeverExtendsTheRequestStartDeadline() {
        val deadline = RealtimeLeasePolicy.deadline(1_000, 2_300, 3)!!
        assertEquals(4_000L, deadline)
        assertTrue(RealtimeLeasePolicy.isFresh(3_999, 2_300, deadline))
        assertFalse(RealtimeLeasePolicy.isFresh(4_000, 2_300, deadline))
    }

    @Test fun aReplyAtOrBeyondThreeSecondsCannotRestoreExpiredAuthority() {
        assertNull(RealtimeLeasePolicy.deadline(5_000, 8_000, 3))
        assertNull(RealtimeLeasePolicy.deadline(5_000, 8_001, 3))
        assertEquals(2_000L, RealtimeLeasePolicy.deadline(1_000, 1_500, 1))
        assertNull(RealtimeLeasePolicy.deadline(1_000, 2_000, 1))
    }

    @Test fun invalidLeasesAndBackwardRequestSamplesAreRejected() {
        for (lease in listOf(-1, 0, 61)) assertNull(RealtimeLeasePolicy.deadline(1_000, 1_100, lease))
        assertEquals(4_000L, RealtimeLeasePolicy.deadline(1_000, 1_100, 15))
        assertNull(RealtimeLeasePolicy.deadline(-1, 0, 3))
        assertNull(RealtimeLeasePolicy.deadline(1_100, 1_000, 3))
        assertFalse(RealtimeLeasePolicy.isFresh(2_299, 2_300, 4_000))
        assertFalse(RealtimeLeasePolicy.isFresh(2_500, 2_300, 10_000))
    }

    @Test fun oneSecondHeldHeartbeatsWithHealthyJitterDoNotFlapAuthority() {
        var started = 0L
        var received = 1_300L
        var deadline = RealtimeLeasePolicy.deadline(started, received, 3)!!
        for (latency in listOf(1_400L, 1_100L, 1_250L, 1_400L, 1_350L, 1_200L)) {
            started = received + 50
            val nextReceipt = started + latency
            assertTrue("Previous lease must bridge healthy renewal jitter", RealtimeLeasePolicy.isFresh(nextReceipt - 1, received, deadline))
            deadline = RealtimeLeasePolicy.deadline(started, nextReceipt, 3)!!
            received = nextReceipt
            assertTrue(RealtimeLeasePolicy.isFresh(received, received, deadline))
        }
    }

    @Test fun resumingAfterSleepOrLostConnectivityFailsOpenAtTheOriginalDeadline() {
        val deadline = RealtimeLeasePolicy.deadline(10_000, 11_000, 3)!!
        assertFalse(RealtimeLeasePolicy.isFresh(13_000, 11_000, deadline))
        assertFalse(RealtimeLeasePolicy.isFresh(40_000, 11_000, deadline))
    }

    @Test fun monotonicTimestampOverflowSaturatesWithoutWrappingIntoFreshAuthority() {
        val start = Long.MAX_VALUE - 100
        val received = Long.MAX_VALUE - 1
        assertEquals(Long.MAX_VALUE, RealtimeLeasePolicy.deadline(start, received, 3))
        assertTrue(RealtimeLeasePolicy.isFresh(received, received, Long.MAX_VALUE))
        assertFalse(RealtimeLeasePolicy.isFresh(Long.MAX_VALUE, received, Long.MAX_VALUE))
        assertNull(RealtimeLeasePolicy.deadline(Long.MAX_VALUE, Long.MAX_VALUE, 3))
    }
}
