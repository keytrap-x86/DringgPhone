package org.dringg.app.core.handoff

import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.Preferences

/**
 * The per-account settings of "Move to device" (park template and slot range) and of the call pickup (the code), kept in
 * the preferences like the password hints: `<app id>.pref.park.template.<uuid>`, `park.slots.<uuid>` and
 * `pickup.code.<uuid>`, removed when empty and when the account is deleted. Provider configuration only: neither a secret
 * nor personal data. Reads never fail.
 */
class HandoffPrefs(private val prefs: Preferences, private val identity: AppIdentity) {
    private fun templateKey(id: Uuid) = identity.prefKey("park.template.$id")
    private fun slotsKey(id: Uuid) = identity.prefKey("park.slots.$id")
    private fun pickupKey(id: Uuid) = identity.prefKey("pickup.code.$id")

    fun park(id: Uuid): ParkSettings = ParkSettings(prefs.getString(templateKey(id)).orEmpty(), prefs.getString(slotsKey(id)).orEmpty())

    /** Saves valid settings trimmed (both empty turns the feature off); returns the problem when nothing was saved. */
    fun setPark(id: Uuid, settings: ParkSettings): ParkProblem {
        val (_, problem) = settings.check()
        when (problem) {
            ParkProblem.NotConfigured -> { prefs.remove(templateKey(id)); prefs.remove(slotsKey(id)) }
            ParkProblem.Ok -> {
                prefs.setString(templateKey(id), settings.template.trim())
                prefs.setString(slotsKey(id), settings.slots.trim())
            }
            else -> return problem
        }
        return ParkProblem.Ok
    }

    fun pickupCode(id: Uuid): String = prefs.getString(pickupKey(id)).orEmpty()

    /** Saves a valid code (empty turns the feature off); returns the problem when nothing was saved. */
    fun setPickupCode(id: Uuid, code: String): PickupProblem {
        val (kept, problem) = Pickup.checkCode(code)
        when (problem) {
            PickupProblem.NotConfigured -> prefs.remove(pickupKey(id))
            PickupProblem.Ok -> prefs.setString(pickupKey(id), kept)
            PickupProblem.Invalid -> return problem
        }
        return PickupProblem.Ok
    }

    /** The account was deleted. */
    fun clear(id: Uuid) {
        prefs.remove(templateKey(id))
        prefs.remove(slotsKey(id))
        prefs.remove(pickupKey(id))
    }
}
