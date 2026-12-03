// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.media

import android.app.Notification
import android.content.Context
import android.graphics.BitmapFactory
import android.graphics.drawable.Icon
import dev.orbit.app.R
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.notify.ActionReceiver
import dev.orbit.app.notify.Notifier
import dev.orbit.shared.MediaControl
import dev.orbit.shared.OtherMediaPicker
import dev.orbit.shared.Palette
import dev.orbit.shared.SyncMsgs
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

/**
 * "Media on other devices" (docs/SYNC.md, phones): an ongoing notification "Playing on Desk PC — Title · Artist" with
 * art, previous / play-pause / next and Snooze 1 h, for the other device that most recently started playing
 * ([OtherMediaPicker]); it goes 30 s after everything stopped. A platform MediaStyle **without** a MediaSession: no
 * session means it never shows up as this phone's player, never gets the headset / lock-screen media keys, and never
 * hijacks the phone's own media controls. Buttons go through the usual media routes ([OrbitRepository.mediaControl]:
 * the PC's media API, the phone link, or a PC relay). No overlay windows.
 */
object OtherMedia {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val picker = OtherMediaPicker()
    private val tick = MutableStateFlow(0)
    private var timer: Job? = null
    private var shownKey: String? = null
    @Volatile private var started = false

    /** Once per process (OrbitApp): follows the device list and the two settings. */
    fun start(context: Context) {
        val app = context.applicationContext
        synchronized(this) { if (started) return; started = true }
        scope.launch { // off the main thread: the repository reads its cache from disk when first created
            val repo = OrbitRepository.get(app)
            val prefs = OrbitSettings.get(app).data.map { it.showOtherMedia to it.otherMediaSnoozeUntil }.distinctUntilChanged()
            combine(repo.state, prefs, tick) { st, p, _ -> st to p }.collect { (st, p) ->
                runCatching { render(app, st.devices, st.selfId, p.first, p.second) }
            }
        }
    }

    @Synchronized
    private fun render(app: Context, devices: List<dev.orbit.shared.Device>, selfId: String, enabled: Boolean, snoozeUntil: Long) {
        val now = System.currentTimeMillis()
        val (pick, lingerEnd) = picker.update(devices, selfId, now)
        val snoozed = snoozeUntil > now
        wakeAt(listOfNotNull(lingerEnd, snoozeUntil.takeIf { snoozed }).minOrNull(), now)
        if (!enabled || snoozed || pick == null || selfId.isEmpty()) {
            if (shownKey != null) { Notifier.cancel(app, null, Notifier.ID_OTHER_MEDIA); shownKey = null }
            return
        }
        val d = pick.device
        val m = pick.media
        val key = listOf(d.id, d.name, m.copy(positionMs = null, at = null, art = null), m.art?.hashCode()).toString()
        if (key == shownKey) return
        shownKey = key
        Notifier.post(app, null, Notifier.ID_OTHER_MEDIA, build(app, d.id, d.name, m))
    }

    /** Re-evaluates at [at] (linger end, snooze end). */
    private fun wakeAt(at: Long?, now: Long) {
        timer?.cancel()
        timer = at?.let { t -> scope.launch { delay((t - now).coerceAtLeast(0) + 100); tick.value++ } }
    }

    private fun build(app: Context, deviceId: String, name: String, m: dev.orbit.shared.Media): Notification {
        fun act(icon: Int, label: String, action: String) = Notification.Action.Builder(
            Icon.createWithResource(app, icon), label,
            Notifier.broadcast(app, ActionReceiver.OTHER_MEDIA, mapOf(ActionReceiver.EXTRA_ID to deviceId, ActionReceiver.EXTRA_ACTION to action)),
        ).build()
        val actions = buildList {
            if (m.canPrev) add(act(R.drawable.ic_previous, "Previous", MediaControl.PREVIOUS))
            add(if (m.playing) act(R.drawable.ic_pause, "Pause", MediaControl.PLAY_PAUSE) else act(R.drawable.ic_play, "Play", MediaControl.PLAY_PAUSE))
            if (m.canNext) add(act(R.drawable.ic_next, "Next", MediaControl.NEXT))
        }
        val snooze = Notification.Action.Builder(Icon.createWithResource(app, R.drawable.ic_sleep), "Snooze 1 h",
            Notifier.broadcast(app, ActionReceiver.OTHER_MEDIA_SNOOZE)).build()
        val art = MediaControl.artBytes(m.art)?.let { b -> runCatching { BitmapFactory.decodeByteArray(b, 0, b.size) }.getOrNull() }
        val b = Notification.Builder(app, Notifier.CH_OTHER_MEDIA)
            .setSmallIcon(R.drawable.ic_orbit)
            .setColor(Palette.Light.ACCENT)
            .setContentTitle((if (m.playing) "Playing on " else "Paused on ") + name)
            .setContentText(m.line)
            .setSubText(m.app.takeIf { it.isNotBlank() })
            .setOngoing(m.playing)
            .setOnlyAlertOnce(true)
            .setShowWhen(false)
            .setCategory(Notification.CATEGORY_TRANSPORT)
            .setContentIntent(Notifier.openApp(app, deviceId))
            // No setMediaSession: see the class comment.
            .setStyle(Notification.MediaStyle().setShowActionsInCompactView(*actions.indices.toList().toIntArray()))
        art?.let { b.setLargeIcon(Icon.createWithBitmap(it)) }
        (actions + snooze).forEach { b.addAction(it) }
        return b.build()
    }

    /** A notification button: [action] (MediaControl) on [deviceId]'s media, then a refresh so the state follows. */
    suspend fun control(context: Context, deviceId: String, action: String) {
        val repo = OrbitRepository.get(context)
        val r = repo.mediaControl(deviceId, action)
        if (!r.ok) {
            val n = Notifier.builder(context, Notifier.CH_CLIPBOARD) // silent, low
                .setContentTitle("Media control failed").setContentText(r.message).setAutoCancel(true).setTimeoutAfter(10_000).build()
            Notifier.post(context, "other_media_err", Notifier.ID_ITEM, n)
        }
        delay(1_500)
        runCatching { repo.refresh() }
    }

    /** "Snooze 1 h" (notification): hidden until then; Settings shows "Snoozed until … · Resume". */
    suspend fun snooze(context: Context) {
        OrbitSettings.get(context).setOtherMediaSnooze(System.currentTimeMillis() + SyncMsgs.SNOOZE_MS)
    }
}
