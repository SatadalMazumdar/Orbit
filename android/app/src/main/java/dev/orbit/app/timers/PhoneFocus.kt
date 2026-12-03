// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.timers

import android.app.AlarmManager
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.media.AudioManager
import android.os.Build
import androidx.core.content.edit
import dev.orbit.app.media.PhoneMedia
import dev.orbit.app.phonelink.PhoneControls
import dev.orbit.app.sync.DeviceSync
import dev.orbit.shared.Focus
import dev.orbit.shared.FocusBody
import dev.orbit.shared.MediaControl
import dev.orbit.shared.Msg
import dev.orbit.shared.SyncMsgs
import dev.orbit.shared.bodyAs
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/**
 * PROTOCOL 25.3 on the phone: a focus session from any device. On: Do Not Disturb to priority with the session's call
 * policy ([Focus.dndPolicy]; needs DND access, marked as applied-from-sync so `dnd_sync` doesn't echo it), ringer to
 * vibrate (a silent phone stays silent), its own media paused. Off — or 4 h after it started, or when its timer is
 * stopped / done — puts back exactly what it changed (and only while it is still as focus left it). What it changed is
 * kept in a small prefs file so a restarted process can still put it back. The session's `allowApps` can't be applied
 * to Android's DND (no per-app allowlist); it only filters what the PCs show.
 */
object PhoneFocus {
    private const val PREFS = "orbit_focus"
    private const val LAST_AT = "last_at"
    private const val ACTIVE = "active"
    private const val ON_AT = "on_at"
    private const val TIMER = "timer"
    private const val DND = "dnd"
    private const val RINGER = "ringer"
    private const val MEDIA = "media"
    private const val POLICY = "policy" // "categories,callSenders,messageSenders,visualEffects,conversationSenders"
    private const val REQ_END = 0x666f63

    private val _on = MutableStateFlow<Boolean?>(null)

    /** Whether a focus session is on, for the Home chip (prefs until the first change; a PC's answer counts too). */
    fun on(ctx: Context): StateFlow<Boolean?> {
        if (_on.value == null) _on.compareAndSet(null, prefs(ctx.applicationContext).getBoolean(ACTIVE, false))
        return _on
    }

    /** A PC answered POST /api/focus: show it before its `focus` message reaches this phone. */
    fun shown(on: Boolean) { _on.value = on }

    private fun prefs(ctx: Context) = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
    private fun nm(ctx: Context) = ctx.getSystemService(NotificationManager::class.java)
    private fun audio(ctx: Context) = ctx.getSystemService(AudioManager::class.java)

    /** `focus` from a trusted sender (MessageHandler, after dedupe). Newest `at` wins. */
    fun onMessage(context: Context, m: Msg) {
        val app = context.applicationContext
        val b = m.bodyAs<FocusBody>()?.takeIf { Focus.valid(it) } ?: return
        val now = System.currentTimeMillis()
        val at = SyncMsgs.atMs(b.at, now) ?: return
        synchronized(this) {
            val p = prefs(app)
            if (at <= p.getLong(LAST_AT, 0L)) return
            p.edit(commit = true) { putLong(LAST_AT, at) }
            if (b.on && !Focus.expired(at, now)) start(app, b, at) else end(app)
        }
    }

    /** The timer of the running session was stopped or finished. */
    fun timerEnded(context: Context, id: String) = synchronized(this) {
        val p = prefs(context)
        if (p.getBoolean(ACTIVE, false) && p.getString(TIMER, null) == id) end(context.applicationContext)
    }

    /** App start and the auto-end alarm: a session past 4 h ends. */
    fun check(context: Context) = synchronized(this) {
        val p = prefs(context)
        if (p.getBoolean(ACTIVE, false) && Focus.expired(p.getLong(ON_AT, 0L), System.currentTimeMillis())) end(context.applicationContext)
    }

    private fun start(app: Context, b: FocusBody, at: Long) {
        val p = prefs(app)
        if (p.getBoolean(ACTIVE, false)) { // a newer session while one runs: keep what the first one changed
            p.edit(commit = true) { putLong(ON_AT, at); putString(TIMER, b.timer) }
            scheduleEnd(app, at)
            return
        }
        var ringer = -1
        var dnd = false
        var policy: String? = null
        var media: String? = null
        val am = audio(app)
        // Ringer first: with Do Not Disturb on, Android refuses ringer changes from apps without DND access.
        if (am != null && am.ringerMode == AudioManager.RINGER_MODE_NORMAL) {
            DeviceSync.markRemoteDnd()
            if (runCatching { am.ringerMode = AudioManager.RINGER_MODE_VIBRATE }.isSuccess) ringer = AudioManager.RINGER_MODE_NORMAL
        }
        val nm = nm(app)
        if (nm != null && PhoneControls.dndAccess(app) && PhoneControls.dnd(app) == false) {
            val prev = runCatching { nm.notificationPolicy }.getOrNull()
            if (prev != null) runCatching {
                val f = Focus.dndPolicy(prev.priorityCategories, prev.priorityCallSenders, b.calls, b.repeatCallers)
                nm.notificationPolicy = policyOf(f.categories, f.callSenders, prev.priorityMessageSenders, prev.suppressedVisualEffects,
                    conversationSenders(prev))
                policy = encode(prev)
            }
            DeviceSync.markRemoteDnd()
            dnd = runCatching { nm.setInterruptionFilter(NotificationManager.INTERRUPTION_FILTER_PRIORITY) }.isSuccess
        }
        if (PhoneMedia.current()?.playing == true) {
            val pkg = PhoneMedia.currentPackage().orEmpty()
            DeviceSync.markRemoteMedia() // not the user's own pause (SYNC §3)
            if (PhoneMedia.control(app, MediaControl.PAUSE).ok) media = pkg
        }
        p.edit(commit = true) {
            putBoolean(ACTIVE, true); putLong(ON_AT, at); putString(TIMER, b.timer)
            putBoolean(DND, dnd); putInt(RINGER, ringer); putString(MEDIA, media); putString(POLICY, policy)
        }
        _on.value = true
        PhoneControls.onChange?.invoke()
        scheduleEnd(app, at)
    }

    private fun end(app: Context) {
        val p = prefs(app)
        if (!p.getBoolean(ACTIVE, false)) { _on.value = false; return }
        val nm = nm(app)
        if (nm != null && PhoneControls.dndAccess(app)) {
            if (p.getBoolean(DND, false) && runCatching { nm.currentInterruptionFilter }.getOrNull() == NotificationManager.INTERRUPTION_FILTER_PRIORITY) {
                DeviceSync.markRemoteDnd()
                runCatching { nm.setInterruptionFilter(NotificationManager.INTERRUPTION_FILTER_ALL) }
            }
            decode(p.getString(POLICY, null))?.let { prev -> runCatching { nm.notificationPolicy = prev } }
        }
        val ringer = p.getInt(RINGER, -1)
        val am = audio(app)
        if (ringer >= 0 && am != null && am.ringerMode == AudioManager.RINGER_MODE_VIBRATE) {
            DeviceSync.markRemoteDnd()
            runCatching { am.ringerMode = ringer }
        }
        p.getString(MEDIA, null)?.let { pkg ->
            val cur = PhoneMedia.current()
            if (cur?.playing != true && (pkg.isEmpty() || PhoneMedia.currentPackage() == null || PhoneMedia.currentPackage() == pkg)) {
                DeviceSync.markRemoteMedia() // resuming what focus paused is not a play-start to sync
                PhoneMedia.control(app, MediaControl.PLAY)
            }
        }
        p.edit(commit = true) { remove(ACTIVE); remove(ON_AT); remove(TIMER); remove(DND); remove(RINGER); remove(MEDIA); remove(POLICY) }
        _on.value = false
        PhoneControls.onChange?.invoke()
        val am2 = app.getSystemService(AlarmManager::class.java)
        runCatching { am2?.cancel(endIntent(app)) }
    }

    private fun scheduleEnd(app: Context, at: Long) {
        val am = app.getSystemService(AlarmManager::class.java) ?: return
        runCatching { am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at + dev.orbit.shared.Timers.FOCUS_MAX_MS, endIntent(app)) }
    }

    private fun endIntent(app: Context): PendingIntent = PendingIntent.getBroadcast(app, REQ_END,
        Intent(app, TimerReceiver::class.java).setAction(TimerReceiver.FOCUS_END), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)

    // --- the user's DND policy, kept so it can be put back ---

    private fun conversationSenders(p: NotificationManager.Policy): Int =
        if (Build.VERSION.SDK_INT >= 30) p.priorityConversationSenders else -1

    private fun policyOf(categories: Int, calls: Int, messages: Int, visual: Int, conversations: Int): NotificationManager.Policy = when {
        Build.VERSION.SDK_INT >= 30 && conversations >= 0 -> NotificationManager.Policy(categories, calls, messages, visual, conversations)
        Build.VERSION.SDK_INT >= 28 -> NotificationManager.Policy(categories, calls, messages, visual)
        else -> @Suppress("DEPRECATION") NotificationManager.Policy(categories, calls, messages)
    }

    private fun encode(p: NotificationManager.Policy): String =
        listOf(p.priorityCategories, p.priorityCallSenders, p.priorityMessageSenders, p.suppressedVisualEffects, conversationSenders(p)).joinToString(",")

    private fun decode(s: String?): NotificationManager.Policy? {
        val v = s?.split(',')?.mapNotNull { it.toIntOrNull() }?.takeIf { it.size == 5 } ?: return null
        return runCatching { policyOf(v[0], v[1], v[2], v[3], v[4]) }.getOrNull()
    }
}
