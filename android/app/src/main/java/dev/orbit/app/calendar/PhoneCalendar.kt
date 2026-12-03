// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.calendar

import android.Manifest
import android.content.ContentUris
import android.content.Context
import android.database.ContentObserver
import android.os.Handler
import android.os.Looper
import android.provider.CalendarContract
import android.provider.CalendarContract.Instances
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.msg.Messenger
import dev.orbit.app.sync.granted
import dev.orbit.shared.CalendarSync
import dev.orbit.shared.CalendarSyncBody
import dev.orbit.shared.Msg
import dev.orbit.shared.Msgs
import dev.orbit.shared.SyncMsgs
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

/**
 * PROTOCOL 25.1 on the phone: "Show my calendar on my PCs". While the switch is on (and READ_CALENDAR is granted) the
 * next 24 h of event instances go to every paired PC as `calendar_sync` (one Msg, to `*`): when it is turned on, on
 * every calendar change ([CalendarSync.MIN_GAP_MS] apart), every [CalendarSync.PERIOD_MS] while the process lives
 * (WorkManager's 15-min refresh restarts the process, which sends again). Turning it off sends one empty list.
 */
object PhoneCalendar {
    private const val TIMEOUT = 5000
    /** Rows read before filtering (all-day / declined ones are dropped afterwards). */
    private const val MAX_ROWS = 1000
    /** Meeting links can sit deep in an invite's description. */
    private const val MAX_DESCRIPTION = 20_000
    private const val SETTLE_MS = 2_000L

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    @Volatile private var started = false
    @Volatile private var lastSent = 0L
    private var observer: ContentObserver? = null
    private var pending: Job? = null

    fun hasPermission(context: Context): Boolean = granted(context, Manifest.permission.READ_CALENDAR)

    /** Once per process (OrbitApp): follows the switch. */
    fun start(context: Context) {
        val app = context.applicationContext
        synchronized(this) { if (started) return; started = true }
        scope.launch {
            OrbitSettings.get(app).data.map { it.calendarSync }.distinctUntilChanged().collectLatest { on ->
                if (!on) { unwatch(app); return@collectLatest }
                watch(app)
                while (true) {
                    sendNow(app)
                    delay(CalendarSync.PERIOD_MS)
                }
            }
        }
    }

    /** The user's switch. Off → one empty list so the PCs forget this phone's events. */
    fun setEnabled(context: Context, on: Boolean) {
        val app = context.applicationContext
        scope.launch {
            val settings = OrbitSettings.get(app)
            val was = settings.snapshot().calendarSync
            settings.setCalendarSync(on)
            if (was && !on) send(app, CalendarSyncBody(emptyList(), SyncMsgs.stamp(System.currentTimeMillis())))
        }
    }

    /** READ_CALENDAR was just granted while the switch is on: watch and send now. */
    fun permissionChanged(context: Context) {
        val app = context.applicationContext
        scope.launch {
            if (!OrbitSettings.get(app).snapshot().calendarSync) return@launch
            watch(app)
            sendNow(app)
        }
    }

    @Synchronized
    private fun watch(app: Context) {
        if (observer != null || !hasPermission(app)) return
        val o = object : ContentObserver(Handler(Looper.getMainLooper())) {
            override fun onChange(selfChange: Boolean) = changed(app)
        }
        runCatching {
            app.contentResolver.registerContentObserver(CalendarContract.Events.CONTENT_URI, true, o)
            app.contentResolver.registerContentObserver(Instances.CONTENT_URI, true, o)
            observer = o
        }.onFailure { runCatching { app.contentResolver.unregisterContentObserver(o) } }
    }

    @Synchronized
    private fun unwatch(app: Context) {
        observer?.let { runCatching { app.contentResolver.unregisterContentObserver(it) } }
        observer = null
        pending?.cancel()
        pending = null
    }

    /** A calendar change: one send once things settle, at least [CalendarSync.MIN_GAP_MS] after the last one. */
    @Synchronized
    private fun changed(app: Context) {
        if (pending?.isActive == true) return
        pending = scope.launch {
            delay(maxOf(SETTLE_MS, lastSent + CalendarSync.MIN_GAP_MS - System.currentTimeMillis()))
            if (OrbitSettings.get(app).snapshot().calendarSync) sendNow(app)
        }
    }

    private suspend fun sendNow(app: Context) {
        if (!hasPermission(app)) return // the switch shows "Allow calendar access"
        val now = System.currentTimeMillis()
        val body = runCatching { CalendarSync.build(read(app, now), now) }.getOrNull() ?: return
        send(app, body)
    }

    /** Instances overlapping [now, now + 24 h] of the calendars the phone shows. */
    private fun read(app: Context, now: Long): Sequence<CalendarSync.Row> {
        val uri = Instances.CONTENT_URI.buildUpon().also {
            ContentUris.appendId(it, now)
            ContentUris.appendId(it, now + CalendarSync.WINDOW_MS)
        }.build()
        val proj = arrayOf(
            Instances.EVENT_ID, Instances.BEGIN, Instances.END, Instances.TITLE, Instances.EVENT_LOCATION, Instances.DESCRIPTION,
            Instances.ALL_DAY, Instances.AVAILABILITY, Instances.STATUS, Instances.SELF_ATTENDEE_STATUS,
        )
        val rows = ArrayList<CalendarSync.Row>()
        app.contentResolver.query(uri, proj, "${Instances.VISIBLE} = 1", null, "${Instances.BEGIN} ASC")?.use { c ->
            while (rows.size < MAX_ROWS && c.moveToNext()) {
                rows += CalendarSync.Row(
                    eventId = c.getLong(0),
                    begin = c.getLong(1),
                    end = c.getLong(2),
                    title = c.getString(3),
                    location = c.getString(4),
                    description = c.getString(5)?.take(MAX_DESCRIPTION),
                    allDay = c.getInt(6) != 0,
                    busy = c.isNull(7) || c.getInt(7) == CalendarContract.Events.AVAILABILITY_BUSY,
                    cancelled = !c.isNull(8) && c.getInt(8) == CalendarContract.Events.STATUS_CANCELED,
                    declined = !c.isNull(9) && c.getInt(9) == CalendarContract.Attendees.ATTENDEE_STATUS_DECLINED,
                )
            }
        }
        return rows.asSequence()
    }

    /** The same Msg to every paired PC, in parallel, best effort (the PCs relay and dedupe by id). Never to phones. */
    private suspend fun send(app: Context, body: CalendarSyncBody) {
        val repo = OrbitRepository.get(app)
        val agents = repo.settings.snapshot().agents
        if (agents.isEmpty()) return
        val m: Msg = runCatching { Messenger.create(app, Msgs.CALENDAR_SYNC, Msgs.ALL, body) }.getOrNull() ?: return
        lastSent = System.currentTimeMillis()
        coroutineScope {
            agents.map { a -> async { runCatching { repo.callAgentById(a.id, TIMEOUT) { msg(m) } } } }.awaitAll()
        }
    }
}
