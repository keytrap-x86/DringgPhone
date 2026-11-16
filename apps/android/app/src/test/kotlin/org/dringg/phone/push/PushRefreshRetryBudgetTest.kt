package org.dringg.phone.push

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PushRefreshRetryBudgetTest {
    @Test fun ownAccountStateChangesCannotRestartFailedConfigurationRefresh() {
        val budget = PushRefreshRetryBudget()
        assertTrue(budget.permits(17))
        assertEquals(1000L, budget.failed(17))
        assertTrue(budget.permits(17))
        assertEquals(2000L, budget.failed(17))
        assertTrue(budget.permits(17))
        assertEquals(4000L, budget.failed(17))
        assertTrue(budget.permits(17))
        assertNull(budget.failed(17))
        repeat(100) { assertFalse(budget.permits(17)) }
        assertTrue("A new token or opt-in generation gets its own bounded retry budget", budget.permits(18))
        assertEquals(1000L, budget.failed(18))
    }
}
