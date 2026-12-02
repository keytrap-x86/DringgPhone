package org.dringg.app.core.intents

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch

/**
 * The serial intent queue: user intents run one at a time, in submission order, on `dispatcher` (never the main thread,
 * because engine calls block until the core's engine thread ran them). This replaces the Swift app's @MainActor
 * serialisation: a second tap on Answer queues behind the first instead of racing it, and no engine call ever runs on
 * the UI thread.
 */
class IntentQueue(scope: CoroutineScope, dispatcher: CoroutineDispatcher) {
    private val jobs = Channel<() -> Unit>(Channel.UNLIMITED)

    init {
        scope.launch(dispatcher) {
            for (job in jobs) job()
        }
    }

    /** Queues `block`; the result (or its exception) completes the returned Deferred. Never blocks the caller. */
    fun <T> submit(block: () -> T): Deferred<T> {
        val result = CompletableDeferred<T>()
        val sent = jobs.trySend {
            try {
                result.complete(block())
            } catch (t: Throwable) {
                result.completeExceptionally(t)
            }
        }
        if (sent.isFailure) result.completeExceptionally(IllegalStateException("the intent queue is closed"))
        return result
    }

    /** Queues `block` and says whether the queue took it (false: closed; the caller answers at once). Never blocks. */
    fun offer(block: () -> Unit): Boolean = jobs.trySend { try { block() } catch (_: Throwable) { } }.isSuccess

    /** Stops accepting intents; queued ones still run. */
    fun close() {
        jobs.close()
    }
}
