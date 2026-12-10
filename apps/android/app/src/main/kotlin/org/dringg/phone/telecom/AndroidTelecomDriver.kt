package org.dringg.phone.telecom

import android.content.Context
import android.net.Uri
import android.telecom.DisconnectCause
import android.util.Log
import androidx.core.net.toUri
import androidx.core.telecom.CallAttributesCompat
import androidx.core.telecom.CallControlResult
import androidx.core.telecom.CallEndpointCompat
import androidx.core.telecom.CallsManager
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.launch
import java.util.concurrent.atomic.AtomicReference

/**
 * Jetpack `androidx.core:core-telecom` driver for Android API 26–37.
 *
 * Registers the app with [CallsManager] using [CallsManager.CAPABILITY_BASELINE] and opens a Telecom session per live
 * SIP call so Android owns audio focus, Bluetooth routing, and speakerphone switching.
 */
internal class AndroidTelecomDriver(
    context: Context,
    private val scope: CoroutineScope,
) : TelecomDriver {
    private val appContext = context.applicationContext
    private val callsManager = CallsManager(appContext)

    override fun registerApp(): Boolean {
        return try {
            callsManager.registerAppWithTelecom(CallsManager.CAPABILITY_BASELINE)
            true
        } catch (e: Throwable) {
            Log.w(TAG, "Telecom registration unavailable: ${e.javaClass.simpleName}")
            false
        }
    }

    override fun startCall(request: TelecomCallRequest, callbacks: TelecomCallCallbacks): TelecomCallHandle {
        val commands = Channel<SessionCommand>(capacity = Channel.UNLIMITED)
        val latestEndpoints = AtomicReference<Map<String, CallEndpointCompat>>(emptyMap())

        val attributes = CallAttributesCompat(
            displayName = request.displayName,
            address = safeCallUri(request.address),
            direction = if (request.isIncoming) {
                CallAttributesCompat.DIRECTION_INCOMING
            } else {
                CallAttributesCompat.DIRECTION_OUTGOING
            },
            callType = CallAttributesCompat.CALL_TYPE_AUDIO_CALL,
            callCapabilities = CallAttributesCompat.SUPPORTS_SET_INACTIVE,
        )

        val job: Job = scope.launch {
            try {
                callsManager.addCall(
                    callAttributes = attributes,
                    onAnswer = { _ -> callbacks.onSystemAnswer(request.callId) },
                    onDisconnect = { _ -> callbacks.onSystemDisconnect(request.callId) },
                    onSetActive = { callbacks.onSystemResume(request.callId) },
                    onSetInactive = { callbacks.onSystemHold(request.callId) },
                ) {
                    val endpointsJob = launch {
                        combine(currentCallEndpoint, availableEndpoints) { current, available ->
                            current to available
                        }.collect { (current, available) ->
                            val byId = LinkedHashMap<String, CallEndpointCompat>(available.size + 1)
                            for (ep in available) {
                                byId[ep.identifier.toString()] = ep
                            }
                            byId.putIfAbsent(current.identifier.toString(), current)
                            latestEndpoints.set(byId)
                            callbacks.onEndpointsChanged(
                                callId = request.callId,
                                active = current.toAudioEndpoint(),
                                available = byId.values.map { it.toAudioEndpoint() },
                            )
                        }
                    }
                    launch {
                        try {
                            for (cmd in commands) {
                                when (cmd) {
                                    SessionCommand.Answer -> {
                                        runCatching { answer(CallAttributesCompat.CALL_TYPE_AUDIO_CALL) }
                                    }
                                    SessionCommand.SetActive -> {
                                        runCatching { setActive() }
                                    }
                                    SessionCommand.SetInactive -> {
                                        runCatching { setInactive() }
                                    }
                                    is SessionCommand.SwitchEndpoint -> {
                                        val target = latestEndpoints.get()[cmd.endpointId]
                                        val ok = if (target != null) {
                                            runCatching {
                                                requestEndpointChange(target) is CallControlResult.Success
                                            }.getOrDefault(false)
                                        } else {
                                            false
                                        }
                                        cmd.result.complete(ok)
                                    }
                                    is SessionCommand.Disconnect -> {
                                        val cause = DisconnectCause(
                                            if (cmd.local) DisconnectCause.LOCAL else DisconnectCause.REMOTE,
                                        )
                                        runCatching { disconnect(cause) }
                                        break
                                    }
                                }
                            }
                        } finally {
                            endpointsJob.cancel()
                        }
                    }
                }
            } catch (e: Throwable) {
                Log.w(TAG, "Telecom call session ended: ${e.javaClass.simpleName}")
            } finally {
                // Fail any pending endpoint switch requests so callers never hang.
                while (true) {
                    val pending = commands.tryReceive().getOrNull() ?: break
                    if (pending is SessionCommand.SwitchEndpoint) pending.result.complete(false)
                }
                callbacks.onSessionEnded(request.callId)
            }
        }

        return object : TelecomCallHandle {
            override fun answer() {
                commands.trySend(SessionCommand.Answer)
            }

            override fun setActive() {
                commands.trySend(SessionCommand.SetActive)
            }

            override fun setInactive() {
                commands.trySend(SessionCommand.SetInactive)
            }

            override fun disconnect(local: Boolean) {
                commands.trySend(SessionCommand.Disconnect(local))
            }

            override suspend fun requestEndpointChange(endpointId: String): Boolean {
                if (!job.isActive) return false
                val deferred = CompletableDeferred<Boolean>()
                val sent = commands.trySend(SessionCommand.SwitchEndpoint(endpointId, deferred))
                if (sent.isFailure) return false
                return runCatching { deferred.await() }.getOrDefault(false)
            }

            override fun close() {
                commands.close()
            }
        }
    }

    private sealed interface SessionCommand {
        data object Answer : SessionCommand
        data object SetActive : SessionCommand
        data object SetInactive : SessionCommand
        data class Disconnect(val local: Boolean) : SessionCommand
        data class SwitchEndpoint(val endpointId: String, val result: CompletableDeferred<Boolean>) : SessionCommand
    }

    companion object {
        private const val TAG = "DringgTelecom"

        private fun safeCallUri(raw: String): Uri {
            val trimmed = raw.trim()
            val candidate = if (trimmed.startsWith("sip:", ignoreCase = true) ||
                trimmed.startsWith("sips:", ignoreCase = true) ||
                trimmed.startsWith("tel:", ignoreCase = true)
            ) {
                trimmed
            } else {
                "sip:${trimmed.ifEmpty { "call" }}"
            }
            return runCatching { candidate.toUri() }.getOrNull()
                ?.takeIf { !it.scheme.isNullOrBlank() }
                ?: Uri.fromParts("sip", "call", null)
        }

        private fun CallEndpointCompat.toAudioEndpoint(): AudioEndpoint {
            val mappedType = when (type) {
                CallEndpointCompat.TYPE_EARPIECE -> AudioEndpointType.Earpiece
                CallEndpointCompat.TYPE_SPEAKER -> AudioEndpointType.Speaker
                CallEndpointCompat.TYPE_WIRED_HEADSET -> AudioEndpointType.WiredHeadset
                CallEndpointCompat.TYPE_BLUETOOTH -> AudioEndpointType.Bluetooth
                CallEndpointCompat.TYPE_STREAMING -> AudioEndpointType.Streaming
                else -> AudioEndpointType.Unknown
            }
            return AudioEndpoint(
                id = identifier.toString(),
                name = name.toString().trim(),
                type = mappedType,
            )
        }
    }
}
