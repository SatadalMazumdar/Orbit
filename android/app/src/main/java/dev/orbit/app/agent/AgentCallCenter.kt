// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.agent

import android.app.ActivityOptions
import android.app.KeyguardManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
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
import dev.orbit.app.find.LeftBehindHealth
import dev.orbit.app.notify.ActionReceiver
import dev.orbit.app.notify.Notifier
import dev.orbit.shared.AgentCallBody
import dev.orbit.shared.AgentCallEndBody
import dev.orbit.shared.AgentCalls
import dev.orbit.shared.AgentItem
import dev.orbit.shared.CallAlert
import dev.orbit.shared.CallChannel
import dev.orbit.shared.CallSurface
import dev.orbit.shared.RingerMode
import dev.orbit.shared.Times
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import java.time.Instant

/**
 * Agent calls on the phone (docs/NOTES.md 6, "calls"): a paired PC's `agent_call` shows like an incoming phone call
 * ([AgentCallActivity], over the lock screen) until it is answered or dismissed here, `agent_call_end` says it was
 * settled elsewhere, or it expires.
 *
 *  - A **call** respects the phone. It is a notification on the "Agent calls" channel, whose sound is the ringtone:
 *    Android itself applies Silent, Vibrate and Do Not Disturb to it. On Silent or in Do Not Disturb it is posted
 *    quietly, without the full screen.
 *  - A **priority call** breaks through: Orbit plays the alarm sound on the alarm stream (it sounds on Silent) and
 *    vibrates, on a channel that may bypass Do Not Disturb once the user gave Orbit Do Not Disturb access.
 *
 * Ringing stops after a minute; what stays is a "missed call" notification that still opens the question.
 */
object AgentCallCenter {
    private const val CH_CALL = "agent_calls"
    /** Bypasses Do Not Disturb: Android only honours that for a channel created while Orbit has DND access. */
    private const val CH_PRIORITY = "agent_priority_calls"
    private const val CH_PRIORITY_PLAIN = "agent_priority_calls_plain"
    private const val TAG = "agentcall"
    private const val TAG_MISSED = "agentcall-missed:"
    private const val TEST = "test:"

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val main = Handler(Looper.getMainLooper())
    private val _active = MutableStateFlow<AgentCalls.Active?>(null)
    /** The call showing now; null = none (the call screen closes). */
    val active: StateFlow<AgentCalls.Active?> = _active
    private var ticker: Job? = null

    // ---- messages from a PC ----

    /** `agent_call` from paired PC [pcId] (the sender is who gets the answer, whatever the body names). */
    fun onCall(context: Context, pcId: String, pcName: String, body: AgentCallBody) {
        if (body.id.isBlank()) return
        apply(context.applicationContext, AgentCalls.Event.Incoming(body.copy(pc = pcId, pcName = pcName.ifBlank { body.pcName }.take(64),
            agent = body.agent.take(60), title = body.title.take(200), reason = body.reason.take(500), options = body.options.take(6))))
    }

    /** `agent_call_end`: only the PC that owns the call ends it. */
    fun onEnd(context: Context, pcId: String, end: AgentCallEndBody) {
        val app = context.applicationContext
        if (_active.value?.call?.pc == pcId) apply(app, AgentCalls.Event.Ended(end.id, end.state))
        // Settled somewhere: a "missed call" left behind for it is no longer true.
        if (end.state == AgentCalls.ANSWERED || end.state == AgentCalls.DISMISSED) Notifier.cancel(app, TAG_MISSED + "$pcId/${end.id}", Notifier.ID_ITEM)
    }

    // ---- what the user does ----

    /** Answers the call's question on its PC. Null = done (the call ends), else why not. */
    suspend fun answer(context: Context, text: String): String? {
        val app = context.applicationContext
        val call = _active.value?.takeIf { !it.over }?.call ?: return "The call has ended"
        if (!call.id.startsWith(TEST)) {
            AgentInbox.get(app).answer(AgentItem(call.pc, call.pcName, call.question()), text)?.let { return it }
        }
        apply(app, AgentCalls.Event.Ended(call.id, AgentCalls.ANSWERED))
        return null
    }

    /** Dismisses the question on its PC: the call ends on every device and the agent gets no answer. */
    suspend fun dismiss(context: Context): String? {
        val app = context.applicationContext
        val call = _active.value?.takeIf { !it.over }?.call ?: return null
        if (!call.id.startsWith(TEST)) {
            AgentInbox.get(app).dismiss(AgentItem(call.pc, call.pcName, call.question()))?.let { return it }
        }
        apply(app, AgentCalls.Event.Ended(call.id, AgentCalls.DISMISSED))
        return null
    }

    /** Stops the sound and vibration on this phone only (a volume key); the call stays. */
    fun silence(context: Context) = apply(context.applicationContext, AgentCalls.Event.Silence)

    /** Settings › "Try it": a call that only exists on this phone. */
    fun test(context: Context, priority: Boolean) {
        val now = Instant.now()
        apply(context.applicationContext, AgentCalls.Event.Incoming(AgentCallBody(
            TEST + now.toEpochMilli(), "", "this phone", "Orbit", if (priority) "This is how a priority call looks" else "This is how a call looks",
            "An agent calls you with a **question** when it can't wait for a message.\n\n- A call respects Silent and Do Not Disturb.\n- A priority call (and every call in the PC's alarm mode) rings through them.",
            "A test from Settings", listOf("Sounds good", "Too loud"), true, priority, Times.format(now.plusSeconds(120)),
        )))
    }

    // ---- the state machine's effects ----

    private fun apply(app: Context, e: AgentCalls.Event) {
        val old: AgentCalls.Active?
        val new: AgentCalls.Active?
        synchronized(this) {
            old = _active.value
            new = AgentCalls.next(old, e, Instant.now())
            if (new === old) return
            _active.value = new?.takeIf { !it.over }
        }
        if (new == null) return
        val started = old == null || old.call.id != new.call.id || old.call.pc != new.call.pc || old.call.ring != new.call.ring
        when {
            new.over -> {
                stopRing(app)
                Notifier.cancel(app, TAG, Notifier.ID_ITEM)
                if (AgentCalls.leavesMissed(new) && !old.wasMissed(new)) postMissed(app, new.call)
                if (!AgentCalls.leavesMissed(new)) Notifier.cancel(app, TAG_MISSED + key(new.call), Notifier.ID_ITEM)
            }
            started -> {
                if (old != null && !old.over) stopRing(app)
                start(app, new)
            }
            old != null && old.ringing && !new.ringing -> {
                stopRing(app)
                if (new.missed) { Notifier.cancel(app, TAG, Notifier.ID_ITEM); postMissed(app, new.call) }
                else post(app, new, ringing = false, alert = alertNow(app, new.call)) // silenced: the same notification, now still
            }
        }
        if (_active.value != null && ticker?.isActive != true) ticker = scope.launch {
            while (_active.value != null) { delay(1000); apply(app, AgentCalls.Event.Tick) }
        }
    }

    private fun AgentCalls.Active?.wasMissed(new: AgentCalls.Active): Boolean = this != null && call.id == new.call.id && missed

    private fun key(c: AgentCallBody) = "${c.pc}/${c.id}"

    private fun alertNow(app: Context, call: AgentCallBody): CallAlert = AgentCalls.alert(call.breaksThrough, ringerMode(app), dnd(app))

    private fun start(app: Context, a: AgentCalls.Active) {
        val alert = alertNow(app, a.call)
        val surface = AgentCalls.surface(alert, LeftBehindHealth.fullScreenAllowed(app))
        Notifier.cancel(app, TAG_MISSED + key(a.call), Notifier.ID_ITEM)
        post(app, a, ringing = true, alert = alert)
        if (alert.ownSound) startRing(app, alert.vibrate)
        if (surface == CallSurface.Quiet) return
        val locked = app.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true
        // Unlocked and in use, Android shows the heads-up (with Answer) instead of the full screen: open it ourselves
        // when Android lets us. Locked without the full-screen right: at least light the screen.
        if (!locked) openScreen(screenIntent(app)) else if (surface == CallSurface.HeadsUp) wakeScreen(app)
    }

    // ---- notifications ----

    fun screenIntent(app: Context): PendingIntent {
        val i = Intent(app, AgentCallActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_NO_USER_ACTION)
        return PendingIntent.getActivity(app, 0x61636c, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    private fun post(app: Context, a: AgentCalls.Active, ringing: Boolean, alert: CallAlert) {
        channels(app)
        val call = a.call
        val screen = screenIntent(app)
        val text = listOf(call.title, call.reason).filter { it.isNotBlank() }.joinToString("\n")
        val b = Notifier.builder(app, if (alert.channel == CallChannel.Priority) priorityChannel(app) else CH_CALL)
            .setContentTitle("${AgentCalls.label(call)} · ${AgentCalls.caller(call)}")
            .setContentText(call.title)
            .setStyle(NotificationCompat.BigTextStyle().bigText(text))
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setPriority(if (alert.quiet) NotificationCompat.PRIORITY_DEFAULT else NotificationCompat.PRIORITY_MAX)
            .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
            .setOngoing(true)
            .setAutoCancel(false)
            .setWhen(a.since.toEpochMilli())
            .setShowWhen(true)
            .setContentIntent(screen)
            .addAction(R.drawable.ic_send, "Answer", screen)
        // Mute while it makes a sound: the ringing stops on this phone, the question stays open (like a volume key).
        if (ringing && !alert.quiet) b.addAction(R.drawable.ic_bell_off, "Mute", Notifier.broadcast(app, ActionReceiver.AGENT_CALL_SILENCE))
        b.addAction(R.drawable.ic_close, "Dismiss", Notifier.broadcast(app, ActionReceiver.AGENT_CALL_DISMISS))
        call.expiresAt?.let { b.setTimeoutAfter((it.toEpochMilli() - System.currentTimeMillis()).coerceAtLeast(1000)) }
        // Quiet (Silent, Do Not Disturb) and a silenced call make no sound; a re-post never rings a second time.
        if (alert.quiet || !ringing) b.setSilent(true).setOnlyAlertOnce(true)
        else if (AgentCalls.surface(alert, LeftBehindHealth.fullScreenAllowed(app)) == CallSurface.FullScreen) b.setFullScreenIntent(screen, true)
        val n = b.build()
        // A call keeps ringing like one: the channel's ringtone repeats until the notification changes or goes.
        if (ringing && !alert.quiet && !alert.ownSound) n.flags = n.flags or Notification.FLAG_INSISTENT
        Notifier.post(app, TAG, Notifier.ID_ITEM, n)
    }

    /** What stays after the ringing: it still opens the question while that takes an answer. */
    private fun postMissed(app: Context, call: AgentCallBody) {
        if (call.id.startsWith(TEST)) return
        channels(app)
        val open = AgentInbox.openIntent(app, key(call))
        val n = Notifier.builder(app, if (call.breaksThrough) priorityChannel(app) else Notifier.CH_ALERTS)
            .setContentTitle("${AgentCalls.missedTitle(call)} · ${AgentCalls.caller(call)}")
            .setContentText(call.title)
            .setStyle(NotificationCompat.BigTextStyle().bigText(listOf(call.title, call.reason).filter { it.isNotBlank() }.joinToString("\n")))
            .setCategory(NotificationCompat.CATEGORY_MISSED_CALL)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setSilent(true)
            .setAutoCancel(true)
            // A missed priority call stays until it is looked at; an ordinary one can be swiped away like any other.
            .setOngoing(call.breaksThrough)
            .setContentIntent(open)
            .addAction(R.drawable.ic_external, "Open", open)
            .build()
        Notifier.post(app, TAG_MISSED + key(call), Notifier.ID_ITEM, n)
    }

    private fun nm(app: Context) = app.getSystemService(NotificationManager::class.java)

    /** Idempotent. The priority channel that bypasses Do Not Disturb appears once Orbit has DND access. */
    fun channels(app: Context) {
        val nm = nm(app) ?: return
        runCatching {
            if (nm.getNotificationChannel(CH_CALL) == null) nm.createNotificationChannel(
                NotificationChannel(CH_CALL, "Agent calls", NotificationManager.IMPORTANCE_HIGH).apply {
                    description = "An AI agent on your PC calls about a question you haven't answered. Follows Silent and Do Not Disturb."
                    setSound(RingtoneManager.getDefaultUri(RingtoneManager.TYPE_RINGTONE), AudioAttributes.Builder()
                        .setUsage(AudioAttributes.USAGE_NOTIFICATION_RINGTONE).setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build())
                    enableVibration(true)
                    vibrationPattern = longArrayOf(0, 700, 400, 700, 1200)
                    lockscreenVisibility = Notification.VISIBILITY_PUBLIC
                },
            )
            fun priority(id: String, bypass: Boolean) = NotificationChannel(id, "Priority agent calls", NotificationManager.IMPORTANCE_HIGH).apply {
                description = "Emergencies only. Rings at alarm volume, also on Silent and in Do Not Disturb."
                setSound(null, null) // Orbit plays the alarm itself
                enableVibration(false)
                lockscreenVisibility = Notification.VISIBILITY_PUBLIC
                if (bypass) setBypassDnd(true)
            }
            if (dndAccess(app)) {
                if (nm.getNotificationChannel(CH_PRIORITY) == null) nm.createNotificationChannel(priority(CH_PRIORITY, true))
                if (nm.getNotificationChannel(CH_PRIORITY_PLAIN) != null) nm.deleteNotificationChannel(CH_PRIORITY_PLAIN)
            } else if (nm.getNotificationChannel(CH_PRIORITY) == null && nm.getNotificationChannel(CH_PRIORITY_PLAIN) == null) {
                nm.createNotificationChannel(priority(CH_PRIORITY_PLAIN, false))
            }
        }
    }

    private fun priorityChannel(app: Context): String = if (nm(app)?.getNotificationChannel(CH_PRIORITY) != null) CH_PRIORITY else CH_PRIORITY_PLAIN

    // ---- what the phone is set to ----

    fun dndAccess(app: Context): Boolean = runCatching { nm(app)?.isNotificationPolicyAccessGranted == true }.getOrDefault(false)

    /** Priority calls show through Do Not Disturb: Orbit has the access and Android kept the channel's override on. */
    fun priorityBypassesDnd(app: Context): Boolean {
        channels(app)
        return dndAccess(app) && runCatching { nm(app)?.getNotificationChannel(CH_PRIORITY)?.canBypassDnd() == true }.getOrDefault(false)
    }

    fun openDndAccess(context: Context) {
        val ok = runCatching { context.startActivity(Intent(Settings.ACTION_NOTIFICATION_POLICY_ACCESS_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.isSuccess
        if (!ok) LeftBehindHealth.open(context, LeftBehindHealth.Fix.NOTIFICATIONS)
    }

    private fun dnd(app: Context): Boolean = (nm(app)?.currentInterruptionFilter ?: NotificationManager.INTERRUPTION_FILTER_ALL) > NotificationManager.INTERRUPTION_FILTER_ALL

    private fun ringerMode(app: Context): RingerMode = when (app.getSystemService(AudioManager::class.java)?.ringerMode) {
        AudioManager.RINGER_MODE_SILENT -> RingerMode.Silent
        AudioManager.RINGER_MODE_VIBRATE -> RingerMode.Vibrate
        else -> RingerMode.Normal
    }

    // ---- the screen ----

    private fun openScreen(screen: PendingIntent) {
        val opts = if (Build.VERSION.SDK_INT >= 34) bgStartAllowed() else null
        runCatching { screen.send(null, 0, null, null, null, null, opts) } // refused while another app is in front: the heads-up shows
    }

    @androidx.annotation.RequiresApi(34)
    @Suppress("DEPRECATION") // MODE_BACKGROUND_ACTIVITY_START_ALLOWED: the targetSdk 35 name
    private fun bgStartAllowed() = ActivityOptions.makeBasic()
        .setPendingIntentBackgroundActivityStartMode(ActivityOptions.MODE_BACKGROUND_ACTIVITY_START_ALLOWED).toBundle()

    private fun wakeScreen(app: Context) {
        runCatching {
            @Suppress("DEPRECATION")
            app.getSystemService(PowerManager::class.java)
                ?.newWakeLock(PowerManager.SCREEN_BRIGHT_WAKE_LOCK or PowerManager.ACQUIRE_CAUSES_WAKEUP, "orbit:agent-call-screen")
                ?.acquire(10_000L)
        }
    }

    // ---- a priority call's own sound: the alarm stream, which Silent doesn't mute ----

    private var player: MediaPlayer? = null
    private var savedVolume: Int? = null
    private var deadline = 0L
    private var vibrating = false

    private fun startRing(app: Context, vibrate: Boolean) = main.post {
        stopRingNow(app)
        deadline = System.currentTimeMillis() + AgentCalls.RING_SECONDS * 1000
        val audio = app.getSystemService(AudioManager::class.java)
        if (audio != null) runCatching {
            // Loud enough to be heard, never quieter than the user's own alarm volume; put back afterwards.
            val max = audio.getStreamMaxVolume(AudioManager.STREAM_ALARM)
            val cur = audio.getStreamVolume(AudioManager.STREAM_ALARM)
            val want = (max * 0.8f).toInt().coerceAtLeast(1)
            if (cur < want) { savedVolume = cur; audio.setStreamVolume(AudioManager.STREAM_ALARM, want, 0) }
        }
        val attrs = AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ALARM).setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build()
        val sounds = listOfNotNull(
            RingtoneManager.getDefaultUri(RingtoneManager.TYPE_RINGTONE),
            runCatching { RingtoneManager.getActualDefaultRingtoneUri(app, RingtoneManager.TYPE_ALARM) }.getOrNull(),
            Settings.System.DEFAULT_ALARM_ALERT_URI,
        )
        for (uri: Uri in sounds) {
            val p = MediaPlayer()
            val ok = runCatching {
                p.setAudioAttributes(attrs)
                p.setDataSource(app, uri)
                p.setWakeMode(app, PowerManager.PARTIAL_WAKE_LOCK) // held only while it plays (a minute at most)
                p.isLooping = false
                // Restarted by hand until the deadline, so a frozen process can't leave the phone ringing.
                p.setOnCompletionListener { mp -> if (System.currentTimeMillis() < deadline) runCatching { mp.seekTo(0); mp.start() } }
                p.prepare()
                p.start()
            }.isSuccess
            if (ok) { player = p; break }
            p.release()
        }
        if (vibrate) vibrator(app)?.takeIf { it.hasVibrator() }?.let { v ->
            val timings = LongArray((AgentCalls.RING_SECONDS * 2).toInt()) { if (it % 2 == 0) 400L else 600L }.also { it[0] = 0 }
            @Suppress("DEPRECATION")
            runCatching { v.vibrate(VibrationEffect.createWaveform(timings, -1), AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ALARM).build()) }
            vibrating = true
        }
        main.removeCallbacks(ringTimeout)
        main.postDelayed(ringTimeout, AgentCalls.RING_SECONDS * 1000 + 500)
    }

    private var ringApp: Context? = null
    private val ringTimeout = Runnable { ringApp?.let { stopRingNow(it) } }

    private fun stopRing(app: Context) { main.post { stopRingNow(app) } }

    private fun stopRingNow(app: Context) {
        ringApp = app
        main.removeCallbacks(ringTimeout)
        player?.let { p -> runCatching { p.stop() }; p.release() }
        player = null
        if (vibrating) vibrator(app)?.cancel()
        vibrating = false
        savedVolume?.let { v -> runCatching { app.getSystemService(AudioManager::class.java)?.setStreamVolume(AudioManager.STREAM_ALARM, v, 0) } }
        savedVolume = null
    }

    private fun vibrator(app: Context): Vibrator? =
        if (Build.VERSION.SDK_INT >= 31) app.getSystemService(VibratorManager::class.java)?.defaultVibrator
        else @Suppress("DEPRECATION") app.getSystemService(Vibrator::class.java)
}
