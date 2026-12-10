package org.dringg.phone

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import java.util.concurrent.atomic.AtomicInteger

/** True when an activity entry came from an explicit launcher open or a supported call link (`tel:`, `sip:`, `sips:`). */
internal fun isExplicitUserLaunch(action: String?, isLauncherCategory: Boolean, scheme: String?): Boolean {
    if (action == "android.intent.action.MAIN" && isLauncherCategory) return true
    if (action == "android.intent.action.VIEW" || action == "android.intent.action.DIAL") {
        val s = scheme?.lowercase()
        return s == "tel" || s == "sip" || s == "sips"
    }
    return false
}

/** Durable user intent, independent of background calling and push preferences. */
class ManualExitPolicy(initiallyExited: Boolean, private val persist: (Boolean) -> Boolean) {
    private var exited = initiallyExited
    private var exiting = false

    @Synchronized fun blocked(): Boolean = exited || exiting

    @Synchronized fun requestExit(): Boolean {
        if (exited || exiting || !persist(true)) return false
        exited = true
        exiting = true
        return true
    }

    /** Notification and headless entries cannot revoke a manual exit. A launch racing shutdown cannot revoke it either. */
    @Synchronized fun explicitLaunch(isLauncher: Boolean): Boolean {
        if (exiting) return false
        if (!exited) return true
        if (!isLauncher || !persist(false)) return false
        exited = false
        return true
    }
}

/** Cleanup jobs are siblings of the deadline watcher. A blocking native/HTTPS call cannot postpone termination. */
class ManualExitCoordinator(
    private val policy: ManualExitPolicy,
    private val scope: CoroutineScope,
    private val stopSources: List<() -> Unit>,
    private val cleanups: List<suspend () -> Unit>,
    private val terminate: () -> Unit,
    private val cleanupDispatcher: CoroutineDispatcher = Dispatchers.IO,
    private val watchdogDispatcher: CoroutineDispatcher = Dispatchers.Default,
    private val deadlineMillis: Long = 3_000,
) {
    fun requestExit(): Boolean {
        if (!policy.requestExit()) return false
        val remaining = AtomicInteger(cleanups.size)
        val completed = CompletableDeferred<Unit>()
        if (cleanups.isEmpty()) completed.complete(Unit)
        // Start before any platform callback: even a stalled Binder call on the main thread cannot postpone exit.
        scope.launch(watchdogDispatcher) {
            withTimeoutOrNull(deadlineMillis) { completed.await() }
            terminate()
        }
        stopSources.forEach { runCatching(it) }
        cleanups.forEach { cleanup -> scope.launch(cleanupDispatcher) {
            try { cleanup() } catch (_: Exception) { /* Best effort; never surface native or request secrets. */ }
            finally { if (remaining.decrementAndGet() == 0) completed.complete(Unit) }
        } }
        return true
    }
}
