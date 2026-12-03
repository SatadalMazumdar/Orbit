// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.find

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioDeviceInfo
import android.media.AudioManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import androidx.core.app.NotificationCompat
import dev.orbit.app.R
import dev.orbit.app.notify.ActionReceiver
import dev.orbit.app.notify.Notifier
import dev.orbit.app.tags.OwnTags
import dev.orbit.app.tags.TagLink

/**
 * Rings an accessory of this phone (PROTOCOL 12). Earbuds/headphones: a loud chirp on STREAM_MUSIC routed to the
 * accessory while it is the connected A2DP (or LE audio) output, music volume at max and restored after, 30 s max.
 * Plain Bluetooth tags (PHONE-LINK 5): their own beeper, through [TagLink] (Immediate Alert).
 */
object AccessoryRinger {
    private val main = Handler(Looper.getMainLooper())
    private var tone: ToneTrack? = null
    private var savedVolume: Int? = null
    private var appContext: Context? = null
    private val timeout = Runnable { appContext?.let { stopTone(it) } }

    /** The earbuds tone plays (Orbit's own sound: never media for sync). */
    val isRinging: Boolean get() = tone != null

    /** [accessoryId] without the "acc:" prefix ("bt:AABB…"). Returns false when it can't ring. */
    suspend fun start(context: Context, accessoryId: String, name: String?): Boolean {
        val app = context.applicationContext
        if (OwnTags.isPlainTag(app, accessoryId)) return TagLink.ring(app, accessoryId.removePrefix("acc:"), name)
        val out = audioOutput(app, accessoryId) ?: return false
        main.post { startTone(app, out, name ?: out.productName?.toString() ?: "Earbuds") }
        return true
    }

    @Suppress("UNUSED_PARAMETER") // one tone at a time: stopping any accessory stops it
    fun stop(context: Context, accessoryId: String?) {
        val app = context.applicationContext
        main.post { stopTone(app) }
    }

    /** Local stop from the notification (also stops a ringing tag: one ring notification for both). */
    fun stopTone(context: Context) {
        val app = context.applicationContext
        TagLink.stopAll(app)
        main.removeCallbacks(timeout)
        tone?.stop()
        tone = null
        savedVolume?.let { v -> runCatching { app.getSystemService(AudioManager::class.java)?.setStreamVolume(AudioManager.STREAM_MUSIC, v, 0) } }
        savedVolume = null
        Notifier.cancel(app, null, Notifier.ID_ACCESSORY_RING)
    }

    private fun startTone(app: Context, out: AudioDeviceInfo, name: String) {
        appContext = app
        main.removeCallbacks(timeout)
        main.postDelayed(timeout, Ringer.MAX_MS)
        if (tone == null) {
            val audio = app.getSystemService(AudioManager::class.java)
            if (audio != null) runCatching {
                savedVolume = audio.getStreamVolume(AudioManager.STREAM_MUSIC)
                audio.setStreamVolume(AudioManager.STREAM_MUSIC, audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC), 0)
            }
            tone = ToneTrack.start(AudioAttributes.USAGE_MEDIA, out)
        }
        val stop = Notifier.broadcast(app, ActionReceiver.STOP_ACCESSORY_RING)
        Notifier.post(app, null, Notifier.ID_ACCESSORY_RING, Notifier.builder(app, Notifier.CH_RING)
            .setContentTitle("Ringing $name")
            .setContentText("Playing a sound in the earbuds")
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(stop)
            .setTimeoutAfter(Ringer.MAX_MS + 2000)
            .addAction(R.drawable.ic_ring_off, "Stop", stop)
            .build())
    }

    /**
     * The connected Bluetooth media output for "bt:<MAC>". Addresses are only exposed on Android 9+; before that
     * (or when hidden) a single Bluetooth media output is assumed to be it.
     */
    private fun audioOutput(app: Context, accessoryId: String): AudioDeviceInfo? {
        val audio = app.getSystemService(AudioManager::class.java) ?: return null
        val types = buildSet {
            add(AudioDeviceInfo.TYPE_BLUETOOTH_A2DP)
            if (Build.VERSION.SDK_INT >= 31) add(AudioDeviceInfo.TYPE_BLE_HEADSET)
        }
        val outs = audio.getDevices(AudioManager.GET_DEVICES_OUTPUTS).filter { it.type in types }
        val mac = accessoryId.removePrefix("bt:").uppercase()
        fun addr(d: AudioDeviceInfo) = if (Build.VERSION.SDK_INT >= 28) d.address.filter { it.isLetterOrDigit() }.uppercase() else ""
        return outs.firstOrNull { addr(it) == mac } ?: outs.singleOrNull()?.takeIf { addr(it).isEmpty() }
    }
}
