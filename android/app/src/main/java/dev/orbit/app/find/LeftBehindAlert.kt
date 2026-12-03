// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.find

import android.app.ActivityOptions
import android.app.KeyguardManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.media.AudioAttributes
import android.media.AudioManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.content.edit
import androidx.core.net.toUri
import dev.orbit.app.R
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.msg.Messenger
import dev.orbit.app.notify.ActionReceiver
import dev.orbit.app.notify.Notifier
import dev.orbit.shared.LeftBehindAlertBody
import dev.orbit.shared.LeftBehindAlerts
import dev.orbit.shared.LeftBehindStyle
import dev.orbit.shared.Msg
import dev.orbit.shared.Times
import dev.orbit.shared.bodyAs
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

/**
 * PROTOCOL 32: left-behind alerts on every device. Whatever notices something left behind (an accessory, another
 * phone) calls [raise] with `local = true`: the alert shows here and goes to "*" — every PC and phone shows it full
 * screen, beeps (a short double beep on the alarm stream, raised to an audible level) and vibrates, until it is
 * answered on any one device: "It's with me / I know where" ([dismiss]) clears it everywhere, "Snooze all 1 h"
 * ([snoozeAll]) also keeps new ones quiet on every device. Open alerts live in a small prefs file so the full-screen
 * screen survives a restarted process. How often it beeps and buzzes, and for how long, is this phone's
 * [LeftBehindStyle]; each beep also re-posts the notification, so where the full screen can't show (not allowed,
 * phone in use) the pop-up comes back. [test] shows one here only.
 */
object LeftBehindAlert {
    private const val PREFS = "orbit_left_behind"
    private const val ALERTS = "alerts"
    private const val GONE = "gone"
    private const val SNOOZE = "snooze_until"
    private const val TAG = "lb:"
    private const val LOG = "LeftBehindAlert"
    private const val KEEP_MS = 6 * 60 * 60_000L
    /** One beep burst: two loops of the soft double beep. */
    private const val BURST_MS = 3_000L
    const val EXTRA_ID = "lb_id"

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = false }
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val main = Handler(Looper.getMainLooper())

    private val _open = MutableStateFlow<List<LeftBehindAlertBody>?>(null)

    /** Open alerts, newest first (the full-screen activity watches this). */
    fun open(ctx: Context): StateFlow<List<LeftBehindAlertBody>?> {
        if (_open.value == null) _open.compareAndSet(null, load(ctx.applicationContext))
        return _open
    }

    private fun prefs(ctx: Context) = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    private fun load(ctx: Context): List<LeftBehindAlertBody> {
        val now = System.currentTimeMillis()
        return runCatching { json.decodeFromString<List<LeftBehindAlertBody>>(prefs(ctx).getString(ALERTS, "[]")!!) }.getOrDefault(emptyList())
            .filter { now - (Times.parse(it.at)?.toEpochMilli() ?: now) < KEEP_MS }
    }

    private fun save(ctx: Context, list: List<LeftBehindAlertBody>) {
        prefs(ctx).edit(commit = true) { putString(ALERTS, json.encodeToString(list)) }
        _open.value = list
    }

    private fun gone(ctx: Context): Map<String, Long> =
        prefs(ctx).getStringSet(GONE, emptySet())!!.mapNotNull { e -> e.substringAfterLast('|').toLongOrNull()?.let { e.substringBeforeLast('|') to it } }.toMap()

    private fun markGone(ctx: Context, ids: Collection<String>) {
        val now = System.currentTimeMillis()
        val keep = gone(ctx).filterValues { now - it < 2 * KEEP_MS } + ids.associateWith { now }
        prefs(ctx).edit(commit = true) { putStringSet(GONE, keep.map { (k, v) -> "$k|$v" }.toSet()) }
    }

    fun snoozedUntil(ctx: Context): Long = prefs(ctx.applicationContext).getLong(SNOOZE, 0L)
    fun snoozed(ctx: Context): Boolean = snoozedUntil(ctx) > System.currentTimeMillis()

    private fun isTest(id: String) = id.startsWith(LeftBehindAlerts.TEST_PREFIX)

    /**
     * Shows [b] here (full screen, beep, vibration); [local] = this phone noticed it, so it also goes to every
     * device. Nothing while snoozed or after the same alert was answered (a test shows even while snoozed).
     */
    fun raise(context: Context, b: LeftBehindAlertBody, local: Boolean) {
        val app = context.applicationContext
        synchronized(this) {
            if (snoozed(app) && !isTest(b.id) || b.id in gone(app) || b.item.isNullOrBlank()) return
            val cur = open(app).value.orEmpty()
            val known = cur.any { it.id == b.id }
            save(app, listOf(b) + cur.filterNot { it.id == b.id })
            post(app, b, reopen = true)
            if (!known) startSound(app)
        }
        if (local && !isTest(b.id)) scope.launch { send(app, b.copy(on = true)) }
    }

    /**
     * Settings → "Test alert": a made-up left-behind alert exactly as a real one shows here (full screen or pop-up,
     * this phone's sound and vibration). Never sent to other devices; answering it mutes or snoozes nothing.
     */
    fun test(context: Context) {
        val now = System.currentTimeMillis()
        raise(context, LeftBehindAlertBody(
            id = LeftBehindAlerts.TEST_PREFIX + now, on = true, item = "Your earbuds", kind = LeftBehindAlerts.KIND_ACCESSORY,
            place = "where they disconnected at ${dev.orbit.shared.Format.clock(java.time.Instant.ofEpochMilli(now))}, 350 m away",
            at = Times.formatMillis(now), why = "Test alert · Left home Wi-Fi without your earbuds · 350 m away",
        ), local = false)
    }

    /** "It's with me / I know where" here: clears [id] ("*" = all) on every device. */
    fun dismiss(context: Context, id: String) {
        val app = context.applicationContext
        val b = LeftBehindAlertBody(id = id, on = false, at = Times.now())
        clear(app, b)
        if (!isTest(id)) scope.launch { send(app, b) }
    }

    /** "Snooze all 1 h" here: every open alert goes and new ones stay quiet on every device for an hour. */
    fun snoozeAll(context: Context) {
        val app = context.applicationContext
        // Only test alerts open: just close them.
        if (open(app).value.orEmpty().all { isTest(it.id) }) {
            clear(app, LeftBehindAlertBody(id = LeftBehindAlerts.ALL, on = false, at = Times.now()))
            return
        }
        val until = System.currentTimeMillis() + LeftBehindAlerts.SNOOZE_MS
        val b = LeftBehindAlertBody(id = LeftBehindAlerts.ALL, on = false, at = Times.now(), snoozeUntil = Times.formatMillis(until))
        clear(app, b)
        scope.launch { send(app, b) }
    }

    /** `left_behind` from a trusted device (MessageHandler). */
    fun onMessage(context: Context, m: Msg) {
        val b = m.bodyAs<LeftBehindAlertBody>() ?: return
        if (b.id.isEmpty() || b.id.length > 128 || isTest(b.id)) return
        if (b.on) raise(context, b.copy(owner = b.owner ?: m.from, ownerName = b.ownerName ?: m.fromName,
            item = b.item?.take(80), place = b.place?.take(160), why = b.why?.take(160)), local = false)
        else clear(context.applicationContext, b.copy(by = b.by ?: m.fromName))
    }

    private fun clear(app: Context, b: LeftBehindAlertBody) {
        synchronized(this) {
            val cur = open(app).value.orEmpty()
            val ids = if (b.id == LeftBehindAlerts.ALL) cur.map { it.id } else listOf(b.id)
            markGone(app, ids)
            ids.forEach { id ->
                Notifier.cancel(app, TAG + id, Notifier.ID_ITEM)
                if (id.startsWith("acc:")) scope.launch { runCatching { LastSeen.mute(app, id.removePrefix("acc:")) } }
            }
            LeftBehindAlerts.snoozeEnd(b.snoozeUntil?.let { Times.parse(it)?.toEpochMilli() }, System.currentTimeMillis())?.let { u ->
                if (u > snoozedUntil(app)) prefs(app).edit(commit = true) { putLong(SNOOZE, u) }
            }
            val left = cur.filterNot { it.id in ids }
            save(app, left)
            if (left.isEmpty()) stopSound(app)
        }
    }

    private suspend fun send(app: Context, b: LeftBehindAlertBody) {
        runCatching { Messenger.send(app, Messenger.create(app, LeftBehindAlerts.TYPE, dev.orbit.shared.Msgs.ALL, b)) }
    }

    // --- the full-screen notification ---

    fun screenIntent(app: Context, id: String): PendingIntent = PendingIntent.getActivity(app, ("lb:$id").hashCode(),
        Intent(app, LeftBehindActivity::class.java).putExtra(EXTRA_ID, id).setData("orbit-lb://$id".toUri())
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)

    /**
     * Posts (or re-posts, which pops it up again) [b]: an ongoing alarm with the full-screen intent. [reopen]: also
     * opens the screen ourselves while unlocked (Android shows a pop-up instead of the full screen then), and lights
     * the screen when locked but the full screen is not allowed, so the lock-screen alert is seen. Each post carries
     * its own time and "2 min ago", so a re-post is a changed notification that alerts and pops up again.
     */
    private fun post(app: Context, b: LeftBehindAlertBody, reopen: Boolean) {
        val screen = screenIntent(app, b.id)
        val text = text(b)
        val now = System.currentTimeMillis()
        val n = Notifier.builder(app, Notifier.CH_LEFT_BEHIND)
            .setContentTitle(title(b))
            .setContentText(text)
            .setWhen(now)
            .setShowWhen(true)
            .setSubText(ago(b, now))
            .setStyle(NotificationCompat.BigTextStyle().bigText(text))
            .setCategory(NotificationCompat.CATEGORY_ALARM)
            .setPriority(NotificationCompat.PRIORITY_MAX)
            .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
            .setColorized(true)
            .setOnlyAlertOnce(false)
            .setFullScreenIntent(screen, true)
            .setContentIntent(screen)
            .setOngoing(true)
            .setAutoCancel(false)
            .addAction(R.drawable.ic_check, "It's with me", Notifier.broadcast(app, ActionReceiver.LB_DISMISS, mapOf(ActionReceiver.EXTRA_ID to b.id)))
            .addAction(R.drawable.ic_sleep, if (isTest(b.id)) "Close test" else "Snooze all 1 h", Notifier.broadcast(app, ActionReceiver.LB_SNOOZE))
            .build()
        Notifier.post(app, TAG + b.id, Notifier.ID_ITEM, n)
        if (!reopen) return
        val locked = app.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true
        // Unlocked and in use: Android shows a heads-up instead of the full screen, so open it ourselves.
        if (!locked) openScreen(screen)
        else if (!LeftBehindHealth.fullScreenAllowed(app)) wakeScreen(app)
    }

    /**
     * Starts the full screen from the background. Android 14+ only lets a PendingIntent start an activity with the
     * sender's own background-start rights when the sender opts in; without them (another app in front and no
     * exemption, see [LeftBehindHealth.screenWhileInUse]) Android refuses it and the heads-up pop-up is what shows.
     */
    private fun openScreen(screen: PendingIntent) {
        val opts = if (Build.VERSION.SDK_INT >= 34) bgStartAllowed() else null
        runCatching { screen.send(null, 0, null, null, null, null, opts) }
            .onFailure { Log.w(LOG, "full screen not opened (${it.javaClass.simpleName}: ${it.message}); the pop-up shows instead") }
    }

    @androidx.annotation.RequiresApi(34)
    @Suppress("DEPRECATION") // MODE_BACKGROUND_ACTIVITY_START_ALLOWED: the targetSdk 35 name (ALLOW_ALWAYS is 36)
    private fun bgStartAllowed() = ActivityOptions.makeBasic()
        .setPendingIntentBackgroundActivityStartMode(ActivityOptions.MODE_BACKGROUND_ACTIVITY_START_ALLOWED).toBundle()

    /** "Just now" / "2 min ago" / "1 h 5 min ago" since [b] was noticed. */
    private fun ago(b: LeftBehindAlertBody, now: Long): String {
        val min = ((now - (Times.parse(b.at)?.toEpochMilli() ?: now)) / 60_000L).coerceAtLeast(0)
        return when {
            min < 1 -> "Just now"
            min < 60 -> "$min min ago"
            else -> "${min / 60} h${if (min % 60 > 0) " ${min % 60} min" else ""} ago"
        }
    }

    fun title(b: LeftBehindAlertBody): String = "${b.item} left behind"

    /** "Left home Wi-Fi without … · 350 m away" (why), then where it was last seen. */
    fun text(b: LeftBehindAlertBody): String = buildString {
        b.why?.takeIf { it.isNotBlank() }?.let { append(it).append('\n') }
        append("Last seen ").append(b.place?.takeIf { it.isNotBlank() } ?: "nearby")
        b.ownerName?.takeIf { it.isNotBlank() }?.let { append(" · noticed by ").append(it) }
    }

    @Suppress("DEPRECATION") // the only way to light the screen for a lock-screen notification
    private fun wakeScreen(app: Context) {
        runCatching {
            app.getSystemService(PowerManager::class.java)
                ?.newWakeLock(PowerManager.SCREEN_BRIGHT_WAKE_LOCK or PowerManager.ACQUIRE_CAUSES_WAKEUP, "orbit:left-behind-screen")
                ?.acquire(10_000L)
        }
    }

    // --- beep + vibration ---

    private var tone: ToneTrack? = null
    private var restoreVolume = -1
    private var running: LeftBehindStyle? = null
    private var wake: PowerManager.WakeLock? = null
    @Volatile private var style: LeftBehindStyle? = null
    private val stopLater = Runnable { synchronized(this) { stopSoundLocked(null) } }
    private val endBurst = Runnable { synchronized(this) { tone?.stop(); tone = null } }
    /** One cycle: a beep burst (interval sound) and the notification posted again (pops up again). */
    private val cycle = object : Runnable {
        override fun run() {
            synchronized(this@LeftBehindAlert) {
                val s = running ?: return
                val app = appRef ?: return
                if (s.soundEverySec > 0) beepBurst()
                open(app).value.orEmpty().forEach { post(app, it, reopen = false) }
                main.postDelayed(this, s.nagMs)
            }
        }
    }

    /** Settings now, read once at most 0.5 s when the cached copy is not there yet (process just started). */
    private fun style(app: Context): LeftBehindStyle = style ?: runCatching {
        runBlocking { withTimeoutOrNull(500) { OrbitSettings.get(app).snapshot().leftBehindStyle } }
    }.getOrNull() ?: LeftBehindStyle()

    private fun startSound(app: Context) {
        main.removeCallbacks(stopLater)
        main.removeCallbacks(cycle)
        val s = style(app)
        running = s
        val am = app.getSystemService(AudioManager::class.java)
        if (s.soundEverySec != LeftBehindStyle.OFF && restoreVolume < 0 && am != null) runCatching {
            // Audible, not blasting: an alarm volume under 60 % goes up to 60 % while the alert sounds.
            val max = am.getStreamMaxVolume(AudioManager.STREAM_ALARM)
            val cur = am.getStreamVolume(AudioManager.STREAM_ALARM)
            val want = (max * 0.6).toInt().coerceAtLeast(1)
            if (cur < want) { restoreVolume = cur; am.setStreamVolume(AudioManager.STREAM_ALARM, want, 0) }
        }
        when {
            s.soundEverySec == LeftBehindStyle.CONTINUOUS -> {
                main.removeCallbacks(endBurst)
                if (tone == null) tone = ToneTrack.start(AudioAttributes.USAGE_ALARM, null, soft = true)
            }
            s.soundEverySec > 0 -> beepBurst()
        }
        vibrate(app, s.vibrateEverySec)
        // Interval beeps and re-posts run on this process's timer: keep the CPU awake for them, never past the end.
        // Not reference counted, so acquiring again re-arms the timeout for this (possibly later) run.
        wake = runCatching {
            (wake ?: app.getSystemService(PowerManager::class.java)?.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "orbit:left-behind")
                ?.apply { setReferenceCounted(false) })?.apply { acquire(s.runMs + 5_000L) }
        }.getOrNull()
        main.postDelayed(cycle, s.nagMs)
        main.postDelayed(stopLater, s.runMs)
    }

    private fun beepBurst() {
        main.removeCallbacks(endBurst)
        if (tone == null) tone = ToneTrack.start(AudioAttributes.USAGE_ALARM, null, soft = true)
        main.postDelayed(endBurst, BURST_MS)
    }

    /** Buzz-buzz then a pause: 2.25 s apart ("continuous") or [everySec] apart; the system repeats it on its own. */
    private fun vibrate(app: Context, everySec: Int) {
        if (everySec == LeftBehindStyle.OFF) return
        val v = vibrator(app)?.takeIf { it.hasVibrator() } ?: return
        val gap = if (everySec == LeftBehindStyle.CONTINUOUS) 1200L else (everySec * 1000L - 1050L).coerceAtLeast(500L)
        val timings = longArrayOf(0, 400, 250, 400, gap)
        val attrs = AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ALARM).build()
        @Suppress("DEPRECATION") runCatching { v.vibrate(VibrationEffect.createWaveform(timings, 0), attrs) }
    }

    private fun stopSound(app: Context) {
        main.removeCallbacks(stopLater)
        stopSoundLocked(app)
    }

    /** Silences the alert (the notification and screen stay). */
    fun silence(context: Context) = synchronized(this) { stopSound(context.applicationContext) }

    private fun stopSoundLocked(ctx: Context?) {
        running = null
        main.removeCallbacks(cycle)
        main.removeCallbacks(endBurst)
        tone?.stop()
        tone = null
        runCatching { wake?.takeIf { it.isHeld }?.release() }
        wake = null
        val app = ctx ?: appRef ?: return
        vibrator(app)?.cancel()
        if (restoreVolume >= 0) {
            runCatching { app.getSystemService(AudioManager::class.java)?.setStreamVolume(AudioManager.STREAM_ALARM, restoreVolume, 0) }
            restoreVolume = -1
        }
    }

    @Volatile private var appRef: Context? = null

    /** OrbitApp.onCreate: keeps the app context for the timed stop, and this phone's alert style at hand. */
    fun init(context: Context) {
        val app = context.applicationContext
        appRef = app
        scope.launch {
            runCatching { OrbitSettings.get(app).data.map { it.leftBehindStyle }.distinctUntilChanged().collect { style = it } }
        }
    }

    private fun vibrator(app: Context): Vibrator? =
        if (Build.VERSION.SDK_INT >= 31) app.getSystemService(VibratorManager::class.java)?.defaultVibrator
        else @Suppress("DEPRECATION") app.getSystemService(Vibrator::class.java)
}
