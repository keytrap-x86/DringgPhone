package org.dringg.phone.telecom

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.ResultReceiver
import android.os.SystemClock
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withTimeoutOrNull
import org.dringg.app.core.domain.CallId
import org.dringg.phone.AppContainer
import org.dringg.phone.ManualExit

/** Visible, explicit Answer: obtain microphone service capability before touching native media. */
internal object IncomingCallAnswer {
    suspend fun answer(activity: Activity, container: AppContainer, call: CallId): Boolean {
        if (ManualExit.blocked(activity)) return false
        val request = IncomingCallRequest(IncomingCallActionReceiver.session, call)
        // Permission ActivityResult delivery can precede onResume. Wait for the visible Answer UI, never promote from STARTED.
        val lifecycle = (activity as? LifecycleOwner)?.lifecycle ?: return false
        if (withTimeoutOrNull(1_500) {
            lifecycle.currentStateFlow.first { it == Lifecycle.State.DESTROYED || it.isAtLeast(Lifecycle.State.RESUMED) }
        } != Lifecycle.State.RESUMED) return false
        if (ManualExit.blocked(activity) || !visible(activity) || !request.isIncoming(IncomingCallActionReceiver.session, container.store.state) ||
            ContextCompat.checkSelfPermission(activity, Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) return false
        val ready = CompletableDeferred<Boolean>()
        val receiver = object : ResultReceiver(Handler(Looper.getMainLooper())) {
            override fun onReceiveResult(resultCode: Int, resultData: Bundle?) { ready.complete(resultCode == Activity.RESULT_OK) }
        }
        try {
            ContextCompat.startForegroundService(activity, Intent(activity, BackgroundCallingService::class.java)
                .setAction(BackgroundCallingService.PREPARE_MICROPHONE)
                .putExtra(IncomingCallActionReceiver.SESSION, request.session)
                .putExtra(IncomingCallActionReceiver.CALL, call.raw)
                .putExtra(BackgroundCallingService.PREPARE_RESULT, receiver))
        } catch (_: RuntimeException) { return false }
        if (withTimeoutOrNull(3_000) { ready.await() } != true || ManualExit.blocked(activity) || !visible(activity)) return false
        val expires = SystemClock.elapsedRealtime() + 8_000
        return withTimeoutOrNull(8_000) {
            container.queue.submit {
                if (ManualExit.blocked(activity)) return@submit false
                // A caller can cancel while the permission dialog or service promotion is in flight.
                if (SystemClock.elapsedRealtime() < expires && visible(activity) && request.isIncoming(IncomingCallActionReceiver.session, container.store.state)) container.store.answer(call).isOk else false
            }.await()
        } == true
    }

    private fun visible(activity: Activity): Boolean = !activity.isFinishing &&
        (activity as? LifecycleOwner)?.lifecycle?.currentStateFlow?.value?.isAtLeast(Lifecycle.State.RESUMED) == true
}
