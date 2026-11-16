package org.dringg.phone.telecom

import android.content.Context
import android.media.AudioAttributes
import android.media.MediaPlayer
import android.os.Handler
import android.os.Looper
import android.util.Log
import org.dringg.phone.R

/**
 * Process-owned playback of the bundled ringtone. Main-looper confined, including MediaPlayer callbacks.
 * Ringtone audio attributes use the system's ring volume, silent mode and DND policy; no volume/route/focus changes
 * or microphone access are needed. This does not keep the SIP engine alive in the background (AND-009).
 */
internal class AndroidRingtone(private val context: Context) : RingtonePlayback {
    private var player: MediaPlayer? = null

    override fun start() {
        if (player != null) return
        val next = MediaPlayer()
        player = next
        try {
            next.setAudioAttributes(
                AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_NOTIFICATION_RINGTONE)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                    .build(),
            )
            context.resources.openRawResourceFd(R.raw.ringtone).use { resource ->
                next.setDataSource(resource.fileDescriptor, resource.startOffset, resource.length)
            }
            next.isLooping = true
            next.setOnPreparedListener { prepared ->
                // Answer/cancel while prepareAsync is running must never start a stale ringtone.
                if (player === prepared) {
                    try {
                        prepared.start()
                    } catch (e: IllegalStateException) {
                        Log.w(TAG, "Could not start ringtone", e)
                        stop()
                    }
                }
            }
            next.setOnErrorListener { failed, what, extra ->
                Log.w(TAG, "Ringtone playback failed ($what/$extra)")
                if (player === failed) stop()
                true
            }
            next.prepareAsync()
        } catch (e: Exception) {
            Log.w(TAG, "Could not prepare ringtone", e)
            stop()
        }
    }

    override fun stop() {
        val previous = player ?: return
        player = null
        previous.setOnPreparedListener(null)
        previous.setOnErrorListener(null)
        // release is valid while preparing as well as playing; stop is not valid in the Preparing state.
        previous.release()
    }

    companion object {
        private const val TAG = "DringgRingtone"

        fun integration(context: Context): CallIntegration {
            val handler = Handler(Looper.getMainLooper())
            return RingtoneCallIntegration(AndroidRingtone(context.applicationContext)) { action ->
                if (Looper.myLooper() == Looper.getMainLooper()) action() else handler.post { action() }
            }
        }
    }
}
