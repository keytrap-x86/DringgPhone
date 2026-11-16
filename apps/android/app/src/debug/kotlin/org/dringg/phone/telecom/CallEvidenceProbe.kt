package org.dringg.phone.telecom

import android.content.Context
import android.os.Handler
import android.os.HandlerThread
import android.os.Process
import android.system.Os
import java.io.File
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.engine.EngineClient
import org.json.JSONArray
import org.json.JSONObject

/** Disposable operator-fixture evidence only. Every persisted value is numeric; no event text is accepted. */
internal object CallEvidenceProbe {
    @Volatile private var worker: Handler? = null
    private var enabled = false // Worker confined, including all I/O and native diagnostic reads.
    private var directory: File? = null
    private var engine: EngineClient? = null
    @Volatile private var networkTriggers: () -> Int = { 0 }
    @Volatile private var networkCause: () -> Int = { 0 }
    @Volatile private var networkMask: () -> Int = { 0 }
    private var sequence = 0L
    private val records = ArrayDeque<LongArray>()
    private val calls = LinkedHashMap<Int, Int>()
    private val statuses = ArrayList<LongArray>()
    private var queried = false
    private var statusComplete = false
    private var polling = false

    @Synchronized fun initialize(context: Context, networkCount: () -> Int, cause: () -> Int, mask: () -> Int) {
        if (worker != null) return
        val target = File(context.noBackupFilesDir, "hosted-sip-wake")
        val handler = Handler(HandlerThread("dringg-fixture-evidence").apply { start() }.looper)
        worker = handler
        handler.post {
            try {
                val marker = File(target, "numeric-evidence-enabled")
                enabled = context.packageName == "org.dringg.phone.dev" && marker.isFile && marker.length() == 1L && marker.readText() == "1"
                if (enabled) {
                    directory = target
                    networkTriggers = networkCount
                    networkCause = cause
                    networkMask = mask
                    write()
                }
            } catch (_: Exception) { enabled = false }
        }
    }

    /** stage1=Store after apply; stage2=service call projection; stage3=shown incoming ID/live count. */
    fun record(stage: Int, type: Int, account: Int, call: Int, state: Int) {
        val at = System.nanoTime()
        val triggers = networkTriggers()
        val cause = networkCause()
        val mask = networkMask()
        worker?.post {
            if (!enabled) return@post
            records.addLast(longArrayOf(++sequence, at, stage.toLong(), type.toLong(), account.toLong(), call.toLong(), state.toLong(), triggers.toLong(), cause.toLong(), mask.toLong()))
            while (records.size > 128) records.removeFirst()
            if (stage == 1 && type == 2 && call > 0) {
                calls[call] = state
                while (calls.size > 128) calls.remove(calls.keys.first())
            }
            write()
        }
    }

    fun engineReady(value: EngineClient) {
        val handler = worker ?: return
        handler.post {
            if (!enabled || polling) return@post
            engine = value
            polling = true
            val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(180)
            val tick = object : Runnable {
                override fun run() {
                    if (!enabled || System.nanoTime() >= deadline) return
                    val target = directory ?: return
                    if (!queried && File(target, "query-native-status").isFile) queryNativeStatus()
                    write()
                    handler.postDelayed(this, 500)
                }
            }
            tick.run()
        }
    }

    private fun queryNativeStatus() {
        queried = true
        val native = engine ?: return
        val executor = Executors.newSingleThreadExecutor { task -> Thread(task, "dringg-fixture-stats").apply { isDaemon = true } }
        try {
            for ((id, _) in calls.filterValues { it != 0 && it != 6 }.entries.take(4)) {
                val future = executor.submit<Int> {
                    try {
                        native.statistics(CallId(id)) // Direct read only: do not update Store.lastError or retain stats.
                        0
                    } catch (error: EngineException) { error.status }
                    catch (_: Exception) { -101 }
                }
                val status = try { future.get(750, TimeUnit.MILLISECONDS) } catch (_: Exception) {
                    future.cancel(true)
                    -100
                }
                statuses.add(longArrayOf(id.toLong(), status.toLong()))
            }
        } finally {
            executor.shutdownNow()
            statusComplete = true
        }
    }

    private fun write() {
        if (!enabled) return
        val target = directory ?: return
        try {
            var readout = 0
            val native = try {
                val method = Class.forName("org.dringg.binding.JniBridge").getDeclaredMethod("nDebugCallEvents")
                method.isAccessible = true
                (method.invoke(null) as? LongArray)?.also { readout = 1 } ?: longArrayOf()
            } catch (_: Exception) { longArrayOf() }
            val document = JSONObject().put("version", 1).put("pid", Process.myPid())
                .put("network_triggers", networkTriggers()).put("native_readout", readout)
                .put("network_cause", networkCause()).put("path_change_mask", networkMask())
                .put("native_status_complete", if (statusComplete) 1 else 0)
                .put("events", JSONArray().apply { records.forEach { row -> put(JSONArray(row.toList())) } })
                .put("native_events", JSONArray(native.take(128 * 8)))
                .put("native_status", JSONArray().apply { statuses.forEach { row -> put(JSONArray(row.toList())) } })
            val temporary = File(target, "numeric-evidence.tmp")
            temporary.outputStream().use { output ->
                Os.chmod(temporary.absolutePath, 384) // 0600, before writing even numeric fixture data.
                output.write(document.toString().toByteArray(Charsets.UTF_8))
            }
            if (!temporary.renameTo(File(target, "numeric-evidence.json"))) temporary.delete()
        } catch (_: Exception) { /* No exception/event/credential text belongs in logs or this ledger. */ }
    }
}
