package org.dringg.phone.push

/** Four attempts per real configuration generation; account-state emissions cannot restart an exhausted budget. */
internal class PushRefreshRetryBudget {
    private var revision: Long? = null
    private var failures = 0

    fun permits(next: Long): Boolean {
        if (revision != next) {
            revision = next
            failures = 0
        }
        return failures < 4
    }

    fun failed(current: Long): Long? {
        if (!permits(current)) return null
        failures++
        return if (failures < 4) 1000L shl (failures - 1) else null
    }
}
