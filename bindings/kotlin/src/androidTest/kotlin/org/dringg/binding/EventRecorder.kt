package org.dringg.binding

import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock

/** Records engine events (with the delivering thread) and lets a test wait for one that matches. */
class EventRecorder {
    data class Seen(val event: Event, val thread: String)

    private val lock = ReentrantLock()
    private val changed = lock.newCondition()
    private val seen = CopyOnWriteArrayList<Seen>()

    val onEvent: (Event) -> Unit = { e ->
        lock.withLock {
            seen += Seen(e, Thread.currentThread().name)
            changed.signalAll()
        }
    }

    val all: List<Seen> get() = seen.toList()
    val events: List<Event> get() = seen.map { it.event }

    /** Waits until an event (from index [from]) matches; returns it, or fails with what was seen. */
    fun <T : Event> await(timeoutMs: Long, what: String, from: Int = 0, match: (Event) -> T?): T {
        val deadline = System.nanoTime() + TimeUnit.MILLISECONDS.toNanos(timeoutMs)
        lock.withLock {
            while (true) {
                for (i in from until seen.size) match(seen[i].event)?.let { return it }
                val left = deadline - System.nanoTime()
                if (left <= 0) throw AssertionError("timed out after $timeoutMs ms waiting for $what; seen: ${events.takeLast(30)}")
                changed.awaitNanos(left)
            }
        }
    }

    fun mark(): Int = seen.size
}
