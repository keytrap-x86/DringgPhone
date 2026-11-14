package org.dringg.phone.telecom

import org.dringg.app.core.state.AppState

/**
 * SEAM for the system call integration (AND-010, later): Jetpack core-telecom `CallsManager` (self-managed calls), which
 * also brings the foreground-service tie-in, audio endpoints (earpiece / speaker / Bluetooth) and answer/decline from
 * the system UI. NOT implemented in this slice: the app shows its own in-app incoming banner and keeps calls in-app.
 *
 * TODO(AND-010): implement with androidx.core:core-telecom (CallsManager.addCall per core call; map the system's
 *   answer/disconnect/setActive/setInactive callbacks to Store intents; follow the core's audio focus for "held").
 * TODO(AND-009): opt-in foreground service (type phoneCall) that keeps the engine registered in the background.
 * TODO(AND-011): incoming-call notification with full-screen intent (POST_NOTIFICATIONS / USE_FULL_SCREEN_INTENT).
 * TODO(AND-012): audio routing (AudioManager communication devices) behind CallEndpoint once Telecom is in.
 */
interface CallIntegration {
    /** Called after every state change with the previous and the new state (on the thread that changed it). */
    fun stateChanged(old: AppState, new: AppState)
}

/** This slice: nothing is registered with the system. */
object NoCallIntegration : CallIntegration {
    override fun stateChanged(old: AppState, new: AppState) = Unit
}
