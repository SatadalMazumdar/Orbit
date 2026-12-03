// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.find

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioManager
import android.media.MediaPlayer
import android.media.RingtoneManager
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import android.provider.Settings
import androidx.core.app.NotificationCompat
import dev.orbit.app.R
import dev.orbit.app.notify.ActionReceiver
import dev.orbit.app.notify.Notifier
import dev.orbit.app.service.OrbitService

/**
 * Rings this phone (PROTOCOL 12): alarm sound at max alarm volume (restored afterwards), vibration, a
 * high-priority notification with Stop, 30 s max. [from] = who asked, shown in the notification.
 *
 * The sound is not looped by the media server: it is restarted on completion until the deadline, so a frozen
 * process can never leave the phone ringing forever. Same for the vibration (one finite waveform).
 */
object Ringer {
    const val MAX_MS = 30_000L

    private val main = Handler(Looper.getMainLooper())
    private var player: MediaPlayer? = null
    private var tone: ToneTrack? = null
    private var savedVolume: Int? = null
    private var deadline = 0L
    private val timeout = Runnable { stopNow(appContext ?: return@Runnable) }
    private var appContext: Context? = null

    val isRinging: Boolean get() = player != null || tone != null

    fun start(context: Context, from: String) {
        val app = context.applicationContext
        main.post { startNow(app, from) }
    }

    fun stop(context: Context) {
        val app = context.applicationContext
        main.post { stopNow(app) }
    }

    private fun startNow(app: Context, from: String) {
        appContext = app
        deadline = System.currentTimeMillis() + MAX_MS
        main.removeCallbacks(timeout)
        main.postDelayed(timeout, MAX_MS)
        notify(app, from)
        dev.orbit.app.data.LiveEvents.ringing.value = true
        if (isRinging) return // already ringing: just extend and re-label
        OrbitService.ensureRunning(app) // keeps the process alive (not frozen) while ringing, when allowed

        val audio = app.getSystemService(AudioManager::class.java)
        if (audio != null) runCatching {
            savedVolume = audio.getStreamVolume(AudioManager.STREAM_ALARM)
            audio.setStreamVolume(AudioManager.STREAM_ALARM, audio.getStreamMaxVolume(AudioManager.STREAM_ALARM), 0)
        }
        player = alarmPlayer(app)
        if (player == null) tone = ToneTrack.start(AudioAttributes.USAGE_ALARM, null)
        vibrate(app)
    }

    private fun stopNow(app: Context) {
        main.removeCallbacks(timeout)
        player?.let { p -> runCatching { p.stop() }; p.release() }
        player = null
        tone?.stop()
        tone = null
        vibrator(app)?.cancel()
        savedVolume?.let { v ->
            runCatching { app.getSystemService(AudioManager::class.java)?.setStreamVolume(AudioManager.STREAM_ALARM, v, 0) }
        }
        savedVolume = null
        Notifier.cancel(app, null, Notifier.ID_RING)
        dev.orbit.app.data.LiveEvents.ringing.value = false
    }

    /** First alarm sound that prepares: user's alarm tone, system default alarm, ringtone, notification. */
    private fun alarmPlayer(app: Context): MediaPlayer? {
        val attrs = AudioAttributes.Builder()
            .setUsage(AudioAttributes.USAGE_ALARM)
            .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
            .build()
        val candidates = listOfNotNull(
            runCatching { RingtoneManager.getActualDefaultRingtoneUri(app, RingtoneManager.TYPE_ALARM) }.getOrNull(),
            Settings.System.DEFAULT_ALARM_ALERT_URI,
            RingtoneManager.getDefaultUri(RingtoneManager.TYPE_RINGTONE),
            RingtoneManager.getDefaultUri(RingtoneManager.TYPE_NOTIFICATION),
        )
        for (uri: Uri in candidates) {
            val p = MediaPlayer()
            val ok = runCatching {
                p.setAudioAttributes(attrs)
                p.setDataSource(app, uri)
                p.setWakeMode(app, PowerManager.PARTIAL_WAKE_LOCK) // held only while playing (≤ 30 s)
                p.isLooping = false
                p.setOnCompletionListener { mp ->
                    if (System.currentTimeMillis() < deadline) runCatching { mp.seekTo(0); mp.start() }
                }
                p.prepare()
                p.start()
            }.isSuccess
            if (ok) return p
            p.release()
        }
        return null
    }

    private fun vibrator(app: Context): Vibrator? =
        if (Build.VERSION.SDK_INT >= 31) app.getSystemService(VibratorManager::class.java)?.defaultVibrator
        else @Suppress("DEPRECATION") app.getSystemService(Vibrator::class.java)

    private fun vibrate(app: Context) {
        val v = vibrator(app)?.takeIf { it.hasVibrator() } ?: return
        // 30 × (700 ms on, 300 ms off) = 30 s, not repeating.
        val timings = LongArray(60) { if (it % 2 == 0) 300L else 700L }.also { it[0] = 0 }
        val attrs = AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ALARM).build()
        @Suppress("DEPRECATION")
        runCatching { v.vibrate(VibrationEffect.createWaveform(timings, -1), attrs) }
    }

    private fun notify(app: Context, from: String) {
        val stop = Notifier.broadcast(app, ActionReceiver.STOP_RING)
        val n = Notifier.builder(app, Notifier.CH_RING)
            .setContentTitle("Ringing")
            .setContentText(if (from.isBlank()) "Find my phone" else "Find my phone · from $from")
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setCategory(NotificationCompat.CATEGORY_ALARM)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(stop)
            .setDeleteIntent(stop)
            .setTimeoutAfter(MAX_MS + 2000)
            .addAction(R.drawable.ic_ring_off, "Stop", stop)
            .build()
        Notifier.post(app, null, Notifier.ID_RING, n)
    }
}
