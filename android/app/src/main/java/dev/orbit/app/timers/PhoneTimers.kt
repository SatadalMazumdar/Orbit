// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.timers

import android.app.AlarmManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationCompat
import dev.orbit.app.R
import dev.orbit.app.msg.Messenger
import dev.orbit.app.notify.Notifier
import dev.orbit.app.phonelink.PhoneLink
import dev.orbit.shared.Msg
import dev.orbit.shared.Msgs
import dev.orbit.shared.Timer
import dev.orbit.shared.TimerBook
import dev.orbit.shared.Timers
import dev.orbit.shared.bodyAs
import dev.orbit.shared.decodeJsonOrNull
import dev.orbit.shared.encodeJson
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * PROTOCOL 25.2 on the phone: the timers of all devices, in memory ([TimerBook]: newest `at` wins, stopped removes).
 * Each running or paused timer is an ongoing notification with a countdown and Pause / Resume, +5 min, Stop (they
 * change the local copy and send `timer` to `*` through the PCs and straight to the paired phones). This phone notices
 * phase ends itself — a coroutine while the process lives, an inexact AlarmManager alarm as the backstop (it carries
 * the timers so a restarted process still knows them) — and posts "Time's up" / "Break time" / "Back to focus".
 */
object PhoneTimers {
    private val book = TimerBook()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    /** Ids with an ongoing notification. */
    private val shown = HashSet<String>()
    private var wake: Job? = null

    private const val TAG = "timer:"
    private const val TAG_END = "timer_end:"
    private const val REQ_ALARM = 0x74696d
    internal const val EXTRA_TIMERS = "timers"
    internal const val EXTRA_WRITTEN = "written"
    internal const val EXTRA_ID = "id"

    /** `timer` from a trusted sender (MessageHandler, after dedupe). */
    fun onMessage(context: Context, m: Msg) {
        val app = context.applicationContext
        val t = m.bodyAs<Timer>() ?: return
        val now = System.currentTimeMillis()
        if (t.state == Timers.STOPPED) PhoneFocus.timerEnded(app, t.id)
        if (book.apply(t, now)) refresh(app)
        if (book.get(t.id)?.state == Timers.DONE) PhoneFocus.timerEnded(app, t.id)
    }

    /** A notification button ([TimerReceiver]): change the local copy, show it, send it. */
    suspend fun onAction(context: Context, intent: Intent) {
        val app = context.applicationContext
        val id = intent.getStringExtra(EXTRA_ID) ?: return
        restore(intent)
        val now = System.currentTimeMillis()
        book.tick(now)
        val t = book.get(id) ?: return
        when (intent.action) {
            TimerReceiver.STOP -> {
                val stop = Timers.stop(t, now)
                book.apply(stop, now)
                Notifier.cancel(app, TAG_END + id, Notifier.ID_ITEM)
                refresh(app)
                PhoneFocus.timerEnded(app, id)
                send(app) { Messenger.create(app, Msgs.TIMER, Msgs.ALL, stop) }
            }
            else -> {
                val next = when (intent.action) {
                    TimerReceiver.PAUSE -> Timers.pause(t, now)
                    TimerReceiver.RESUME -> Timers.resume(t, now)
                    TimerReceiver.ADD -> Timers.add(t, now)
                    else -> null
                } ?: return
                book.apply(next, now)
                Notifier.cancel(app, TAG_END + id, Notifier.ID_ITEM)
                refresh(app)
                send(app) { Messenger.create(app, Msgs.TIMER, Msgs.ALL, next) }
            }
        }
    }

    /** The phase-end alarm ([TimerReceiver]). */
    fun onAlarm(context: Context, intent: Intent) {
        restore(intent)
        refresh(context.applicationContext)
    }

    /** A process that died since the alarm / notification was set up knows the timers again (as they were then). */
    private fun restore(intent: Intent) {
        if (book.all().isNotEmpty()) return
        val written = intent.getLongExtra(EXTRA_WRITTEN, 0L).takeIf { it > 0 } ?: return
        decodeJsonOrNull<List<Timer>>(intent.getStringExtra(EXTRA_TIMERS))?.forEach { book.apply(it, written) }
    }

    /**
     * Rolls every timer forward: alerts for phases that just ended, the ongoing notifications in step with the
     * book, the next wake-up scheduled.
     */
    @Synchronized
    private fun refresh(app: Context) {
        val now = System.currentTimeMillis()
        for (t in book.tick(now)) {
            alert(app, t)
            if (t.state == Timers.DONE) PhoneFocus.timerEnded(app, t.id)
        }
        val all = book.all()
        val live = all.filter { it.state == Timers.RUNNING || it.state == Timers.PAUSED }
        for (id in shown - live.map { it.id }.toSet()) Notifier.cancel(app, TAG + id, Notifier.ID_ITEM)
        shown.clear()
        for (t in live) {
            Notifier.post(app, TAG + t.id, Notifier.ID_ITEM, ongoing(app, t, all, now))
            shown += t.id
        }
        schedule(app, all, now)
    }

    private fun schedule(app: Context, all: List<Timer>, now: Long) {
        wake?.cancel()
        val next = book.nextEnd()
        val am = app.getSystemService(AlarmManager::class.java)
        val pi = PendingIntent.getBroadcast(app, REQ_ALARM, intent(app, TimerReceiver.ALARM, null, all, now),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        if (next == null) {
            runCatching { am?.cancel(pi) }
            return
        }
        runCatching { am?.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, next, pi) }
        wake = scope.launch {
            delay((next - System.currentTimeMillis()).coerceAtLeast(0) + 50)
            refresh(app)
        }
    }

    private fun intent(app: Context, action: String, id: String?, all: List<Timer>, now: Long): Intent =
        Intent(app, TimerReceiver::class.java).setAction(action)
            .putExtra(EXTRA_TIMERS, encodeJson(all))
            .putExtra(EXTRA_WRITTEN, now)
            .also { i -> id?.let { i.putExtra(EXTRA_ID, it) } }

    private fun button(app: Context, action: String, t: Timer, all: List<Timer>, now: Long): PendingIntent =
        PendingIntent.getBroadcast(app, "$action|${t.id}".hashCode(), intent(app, action, t.id, all, now),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)

    private fun ongoing(app: Context, t: Timer, all: List<Timer>, now: Long): android.app.Notification {
        val b = Notifier.builder(app, Notifier.CH_TIMERS)
            .setContentTitle(Timers.title(t))
            .setOngoing(true)
            .setSilent(true)
            .setOnlyAlertOnce(true)
            .setCategory(NotificationCompat.CATEGORY_STOPWATCH)
            .setSortKey("timer:${t.id}")
            .setContentIntent(Notifier.openApp(app))
        if (t.state == Timers.RUNNING) {
            val ends = Timers.endsMs(t) ?: now
            val time = android.text.format.DateFormat.getTimeFormat(app).format(java.util.Date(ends))
            b.setUsesChronometer(true).setChronometerCountDown(true).setWhen(ends).setShowWhen(true)
                .setContentText("Ends at $time")
                .addAction(R.drawable.ic_pause, "Pause", button(app, TimerReceiver.PAUSE, t, all, now))
        } else {
            b.setShowWhen(false)
                .setContentText("Paused · ${Timers.clock(t.left)} left")
                .addAction(R.drawable.ic_play, "Resume", button(app, TimerReceiver.RESUME, t, all, now))
        }
        return b.addAction(R.drawable.ic_plus, "+${Timers.ADD_MINUTES} min", button(app, TimerReceiver.ADD, t, all, now))
            .addAction(R.drawable.ic_close, "Stop", button(app, TimerReceiver.STOP, t, all, now))
            .build()
    }

    /** A phase ended (or the timer is done): a notification with sound, as an alarm so focus' DND lets it through. */
    private fun alert(app: Context, t: Timer) {
        val done = t.state == Timers.DONE
        val text = if (done) t.label.trim().ifEmpty { if (t.pomodoro) "Pomodoro" else "Timer" } else Timers.title(t)
        val b = Notifier.builder(app, Notifier.CH_TIMER_ALERTS)
            .setContentTitle(Timers.phaseEndText(t))
            .setContentText(text)
            .setCategory(NotificationCompat.CATEGORY_ALARM)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setAutoCancel(true)
            .setTimeoutAfter(Timers.DONE_KEEP_MS)
            .setContentIntent(Notifier.openApp(app))
        if (done) b.addAction(R.drawable.ic_plus, "+${Timers.ADD_MINUTES} min", button(app, TimerReceiver.ADD, t, book.all(), System.currentTimeMillis()))
        Notifier.post(app, TAG_END + t.id, Notifier.ID_ITEM, b.build())
    }

    /** To `*` through the PCs and straight to every paired phone, in parallel, best effort (receivers dedupe by id). */
    private suspend fun send(app: Context, build: suspend () -> Msg) {
        val m = runCatching { build() }.getOrNull() ?: return
        coroutineScope {
            launch { runCatching { Messenger.sendViaPc(app, m) } }
            launch { runCatching { PhoneLink.get(app).broadcastMsg(m) } }
        }
    }
}
