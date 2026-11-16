package org.dringg.phone.push

import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.Uuid
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AppliedPushRegistrationsTest {
    private val uuid = Uuid.of(12)
    private fun token(value: String) = PushRegistration("fcm", "123456", value)

    @Test fun loadingTheAlreadyAppliedTokenDoesNotReaddWhileRotationAndDisableDo() {
        val ledger = AppliedPushRegistrations()
        var native = AccountId(1)
        var readds = 0
        ledger.recorded(uuid, native, token("cached-fixture"))
        fun refresh(desired: PushRegistration?) {
            if (ledger.changed(uuid, native, desired)) {
                readds++
                native = AccountId(native.raw + 1)
                ledger.recorded(uuid, native, desired)
            }
        }
        refresh(token("cached-fixture")) // A different object with identical values is still the same configuration.
        assertEquals(0, readds)
        refresh(token("rotated-fixture"))
        assertEquals(1, readds)
        refresh(token("rotated-fixture"))
        assertEquals(1, readds)
        refresh(null)
        assertEquals(2, readds)
        refresh(null)
        assertEquals(2, readds)
        assertFalse(ledger.toString().contains("fixture"))
    }

    @Test fun removingAnOldNativeIdCannotForgetItsReplacement() {
        val ledger = AppliedPushRegistrations()
        ledger.recorded(uuid, AccountId(1), token("old-fixture"))
        ledger.recorded(uuid, AccountId(2), token("current-fixture"))
        ledger.removed(AccountId(1))
        assertFalse(ledger.changed(uuid, AccountId(2), token("current-fixture")))
        assertTrue(ledger.changed(uuid, AccountId(1), token("current-fixture")))
        ledger.removed(AccountId(2))
        assertTrue(ledger.changed(uuid, AccountId(2), token("current-fixture")))
    }

    @Test fun cacheIsBoundedAndShutdownForgetsAllRegistrations() {
        val ledger = AppliedPushRegistrations(capacity = 2)
        for (value in 1..3) ledger.recorded(Uuid.of(value.toLong()), AccountId(value), token("private-fixture"))
        assertTrue(ledger.changed(Uuid.of(1), AccountId(1), token("private-fixture")))
        assertFalse(ledger.changed(Uuid.of(3), AccountId(3), token("private-fixture")))
        ledger.clear()
        assertTrue(ledger.changed(Uuid.of(3), AccountId(3), token("private-fixture")))
    }
}
