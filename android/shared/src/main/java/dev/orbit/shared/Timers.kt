// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable

// Timers, Pomodoro and focus (PROTOCOL 25.2 / 25.3): the timer object every device shares, rolling it forward without
// messages, the newest-`at`-wins book of timers each device keeps, and the `focus` body.

/**
 * A timer (PROTOCOL 25.2), the same object on every device. [ends] (RFC3339) = end of the current phase while
 * `running`, end of the last phase when `done`, null while `paused` ([left] = ms left then). [at] orders changes.
 */
@Serializable
data class Timer(
    val id: String,
    val label: String = "",
    val minutes: Int = Timers.DEFAULT_MINUTES,
    val pomodoro: Boolean = false,
    val state: String = Timers.RUNNING,
    val phase: Int = 0,
    val ends: String? = null,
    val left: Long = 0,
    val by: String = "",
    val at: String = "",
    val focus: Boolean = false,
)

/** `timer` with state `stopped`: remove timer [id] everywhere (PROTOCOL 25.2). */
@Serializable
data class TimerStop(val id: String, val state: String = Timers.STOPPED, val at: String = "")

/**
 * `focus` (PROTOCOL 25.3): a focus session on / off, started by [device], tied to timer [timer]. Call policy while it
 * is on: [calls] `all` | `starred` | `none` (phones map it to their Do Not Disturb policy, see [Focus.dndPolicy]),
 * [repeatCallers] = a second call from the same number within 15 min rings. [allowApps] (package names / app ids) only
 * filters what the PCs show: Android's Do Not Disturb has no per-app allowlist that Orbit could set.
 */
@Serializable
data class FocusBody(
    val on: Boolean = false,
    val device: String = "",
    val timer: String = "",
    val at: String = "",
    val calls: String = Focus.CALLS_STARRED,
    val repeatCallers: Boolean = true,
    val allowApps: List<String> = emptyList(),
)

/** `POST /api/focus` (PROTOCOL 25.3): a paired phone starts / ends focus everywhere through a PC. */
@Serializable
data class FocusRequest(val on: Boolean)

/** `{"focus":{…}}`, the answer of `GET` / `POST /api/focus`. */
@Serializable
data class FocusState(val on: Boolean = false, val device: String = "", val since: String = "", val timer: String = "")

@Serializable
data class FocusResponse(val focus: FocusState = FocusState())

/** PROTOCOL 25.2: phases, rolling forward, titles and the local changes a phone makes from its notification. */
object Timers {
    const val RUNNING = "running"
    const val PAUSED = "paused"
    const val DONE = "done"
    const val STOPPED = "stopped"

    const val DEFAULT_MINUTES = 25
    const val MIN_MINUTES = 1
    const val MAX_MINUTES = 600
    const val MAX_LABEL = 48
    /** A Pomodoro: focus / break × 4, the last break long. */
    const val POMODORO_PHASES = 8
    const val BREAK_MINUTES = 5
    const val LONG_BREAK_MINUTES = 15
    /** "+5 min". */
    const val ADD_MINUTES = 5
    /** A device keeps at most this many timers (oldest done ones go first). */
    const val MAX_TIMERS = 10
    /** A done timer is forgotten this long after it ended. */
    const val DONE_KEEP_MS = 10 * 60_000L
    /** Focus ends by itself this long after it started when no "off" arrives (PROTOCOL 25.3). */
    const val FOCUS_MAX_MS = 4 * 60 * 60_000L

    private const val MIN = 60_000L

    fun lastPhase(t: Timer): Int = if (t.pomodoro) POMODORO_PHASES - 1 else 0

    /** Focus phase (a plain timer counts as one). */
    fun isFocusPhase(t: Timer, phase: Int = t.phase): Boolean = !t.pomodoro || phase % 2 == 0

    /** Length of [phase] in ms: Pomodoro even = [Timer.minutes], 1/3/5 = 5 min, 7 = 15 min; a plain timer = minutes. */
    fun phaseMs(t: Timer, phase: Int): Long = when {
        !t.pomodoro || phase % 2 == 0 -> t.minutes.toLong() * MIN
        phase == POMODORO_PHASES - 1 -> LONG_BREAK_MINUTES * MIN
        else -> BREAK_MINUTES * MIN
    }

    fun endsMs(t: Timer): Long? = Times.parse(t.ends)?.toEpochMilli()

    /**
     * Rolling forward (the same everywhere, no messages): while running and [nowMs] ≥ ends, the next phase starts at the
     * old ends, or after the last one the timer is done (ends = when the last phase ended).
     */
    fun rollForward(t: Timer, nowMs: Long): Timer {
        if (t.state != RUNNING) return t
        var ends = endsMs(t) ?: return t
        var phase = t.phase
        val last = lastPhase(t)
        while (nowMs >= ends) {
            if (phase >= last) return t.copy(state = DONE, phase = phase, ends = SyncMsgs.stamp(ends))
            phase++
            ends += phaseMs(t, phase)
        }
        return if (phase == t.phase) t else t.copy(phase = phase, ends = SyncMsgs.stamp(ends))
    }

    /** "Focus 2/4 · Write report", "Break 2/4", "Long break"; a plain timer: its label or "Timer". */
    fun title(t: Timer): String {
        val label = t.label.trim()
        if (!t.pomodoro) return label.ifEmpty { "Timer" }
        return when {
            t.phase % 2 == 0 -> "Focus ${t.phase / 2 + 1}/4" + if (label.isNotEmpty()) " · $label" else ""
            t.phase == POMODORO_PHASES - 1 -> "Long break"
            else -> "Break ${(t.phase + 1) / 2}/4"
        }
    }

    /** What a phase end says, for the timer after rolling forward: "Time's up", "Break time", "Back to focus". */
    fun phaseEndText(t: Timer): String = when {
        t.state == DONE -> "Time's up"
        isFocusPhase(t) -> "Back to focus"
        else -> "Break time"
    }

    /** "12:30" (mm:ss; h:mm:ss from an hour). */
    fun clock(ms: Long): String {
        val s = (ms.coerceAtLeast(0) + 999) / 1000
        val h = s / 3600
        return if (h > 0) "%d:%02d:%02d".format(h, s / 60 % 60, s % 60) else "%d:%02d".format(s / 60, s % 60)
    }

    /** A body that makes sense (after the envelope's caps): an id, a known state, sane numbers. */
    fun valid(t: Timer): Boolean = t.id.length in 1..64 && t.at.isNotEmpty() && when (t.state) {
        STOPPED -> true
        RUNNING, DONE -> t.minutes in MIN_MINUTES..MAX_MINUTES && t.phase in 0..lastPhase(t) && endsMs(t) != null
        PAUSED -> t.minutes in MIN_MINUTES..MAX_MINUTES && t.phase in 0..lastPhase(t) && t.left >= 0
        else -> false
    }

    /** [t] as stored: label cut to [MAX_LABEL], `by` cut. */
    fun clean(t: Timer): Timer = t.copy(label = t.label.filterNot { it.isISOControl() }.take(MAX_LABEL), by = t.by.take(128))

    /** `at` for a change made here: now, and always after [t]'s own `at` (newest wins). */
    private fun nextAt(t: Timer, nowMs: Long): String =
        SyncMsgs.stamp(maxOf(nowMs, (Times.parse(t.at)?.toEpochMilli() ?: 0L) + 1))

    /** Pause (running → paused with the ms left in this phase); null when it isn't running. */
    fun pause(t0: Timer, nowMs: Long): Timer? {
        val t = rollForward(t0, nowMs)
        if (t.state != RUNNING) return null
        val left = ((endsMs(t) ?: return null) - nowMs).coerceAtLeast(0)
        return t.copy(state = PAUSED, ends = null, left = left, at = nextAt(t, nowMs))
    }

    /** Resume (paused → running, ends = now + left); null when it isn't paused. */
    fun resume(t: Timer, nowMs: Long): Timer? {
        if (t.state != PAUSED) return null
        return t.copy(state = RUNNING, ends = SyncMsgs.stamp(nowMs + t.left.coerceAtLeast(0)), left = 0, at = nextAt(t, nowMs))
    }

    /** "+[minutes] min": lengthens the current phase; a done timer starts again with that many minutes. */
    fun add(t0: Timer, nowMs: Long, minutes: Int = ADD_MINUTES): Timer {
        val t = rollForward(t0, nowMs)
        val ms = minutes.coerceIn(1, 60) * MIN
        val at = nextAt(t, nowMs)
        return when (t.state) {
            RUNNING -> t.copy(ends = SyncMsgs.stamp((endsMs(t) ?: nowMs) + ms), at = at)
            PAUSED -> t.copy(left = t.left + ms, at = at)
            else -> t.copy(state = RUNNING, ends = SyncMsgs.stamp(nowMs + ms), left = 0, at = at)
        }
    }

    /** The `stopped` body for [t]. */
    fun stop(t: Timer, nowMs: Long): TimerStop = TimerStop(t.id, STOPPED, nextAt(t, nowMs))
}

/**
 * One device's timers (PROTOCOL 25.2): newest `at` wins per id (equal or older ignored), `stopped` removes (and is
 * remembered, so an older copy relayed late doesn't bring it back), at most [Timers.MAX_TIMERS] (oldest done ones go
 * first, then the oldest), done ones forgotten [Timers.DONE_KEEP_MS] after they ended. Oldest first. Thread-safe.
 */
class TimerBook {
    private val timers = LinkedHashMap<String, Timer>()
    /** Stopped id → its `at` (epoch ms). */
    private val stopped = LinkedHashMap<String, Long>()

    /**
     * Applies a received or local change. Running timers whose phases already ended are stored rolled forward (no
     * phase-end alert for those: see [tick]). True when something changed.
     */
    @Synchronized
    fun apply(t: Timer, nowMs: Long): Boolean {
        if (!Timers.valid(t)) return false
        val at = SyncMsgs.atMs(t.at, nowMs) ?: return false
        val cur = timers[t.id]
        if (cur != null && at <= (Times.parse(cur.at)?.toEpochMilli() ?: Long.MIN_VALUE)) return false
        stopped[t.id]?.let { if (at <= it) return false }
        if (t.state == Timers.STOPPED) {
            timers.remove(t.id)
            stopped[t.id] = at
            while (stopped.size > 4 * Timers.MAX_TIMERS) stopped.remove(stopped.keys.first())
            return cur != null
        }
        timers[t.id] = Timers.rollForward(Timers.clean(t), nowMs)
        prune(nowMs)
        return true
    }

    /** A stop body applied (see [apply]). */
    fun apply(s: TimerStop, nowMs: Long): Boolean = apply(Timer(id = s.id, state = Timers.STOPPED, at = s.at), nowMs)

    /**
     * Rolls every timer forward to [nowMs] and returns the ones that reached a new phase or finished since the last
     * call (each device notices phase ends itself).
     */
    @Synchronized
    fun tick(nowMs: Long): List<Timer> {
        val ended = ArrayList<Timer>()
        for ((id, t) in timers.entries.toList()) {
            val r = Timers.rollForward(t, nowMs)
            if (r != t) { timers[id] = r; ended += r }
        }
        prune(nowMs)
        return ended
    }

    @Synchronized
    fun get(id: String): Timer? = timers[id]

    /** Every timer, oldest first, as stored (call [tick] first to roll them forward). */
    @Synchronized
    fun all(): List<Timer> = timers.values.toList()

    /** The earliest phase end among running timers (epoch ms), for the next alarm; null when none runs. */
    @Synchronized
    fun nextEnd(): Long? = timers.values.filter { it.state == Timers.RUNNING }.mapNotNull { Timers.endsMs(it) }.minOrNull()

    private fun prune(nowMs: Long) {
        timers.values.removeAll { it.state == Timers.DONE && (Timers.endsMs(it) ?: 0L) + Timers.DONE_KEEP_MS <= nowMs }
        while (timers.size > Timers.MAX_TIMERS) {
            val victim = timers.values.filter { it.state == Timers.DONE }.minByOrNull { Timers.endsMs(it) ?: 0L }
                ?: timers.values.first()
            timers.remove(victim.id)
        }
    }
}

/** PROTOCOL 25.3 ordering: newest `at` wins (equal ignored), and an "on" older than [Timers.FOCUS_MAX_MS] is over. */
object Focus {
    const val CALLS_ALL = "all"
    const val CALLS_STARRED = "starred"
    const val CALLS_NONE = "none"

    // Android's NotificationManager.Policy values (platform constants, stable since API 23 / 28).
    const val PRIORITY_CATEGORY_CALLS = 1 shl 3
    const val PRIORITY_CATEGORY_REPEAT_CALLERS = 1 shl 4
    const val PRIORITY_CATEGORY_ALARMS = 1 shl 5
    const val PRIORITY_SENDERS_ANY = 0
    const val PRIORITY_SENDERS_CONTACTS = 1
    const val PRIORITY_SENDERS_STARRED = 2

    /** Priority categories + call senders for a Do Not Disturb policy. */
    data class DndPolicy(val categories: Int, val callSenders: Int)

    fun valid(b: FocusBody): Boolean = b.at.isNotEmpty() && b.device.length <= 128 && b.timer.length <= 64

    /**
     * The phone's DND policy while focus is on, from the user's current one ([prevCategories] / [prevCallSenders]):
     * calls `all` → CALLS from anyone, `starred` (also anything unknown) → CALLS from starred contacts, `none` → no
     * CALLS; REPEAT_CALLERS exactly when [repeatCallers]; ALARMS always (timer alerts are alarms). Other categories
     * (messages, events, …) stay as the user had them.
     */
    fun dndPolicy(prevCategories: Int, prevCallSenders: Int, calls: String, repeatCallers: Boolean): DndPolicy {
        var cat = (prevCategories and (PRIORITY_CATEGORY_CALLS or PRIORITY_CATEGORY_REPEAT_CALLERS).inv()) or PRIORITY_CATEGORY_ALARMS
        if (repeatCallers) cat = cat or PRIORITY_CATEGORY_REPEAT_CALLERS
        return when (calls) {
            CALLS_ALL -> DndPolicy(cat or PRIORITY_CATEGORY_CALLS, PRIORITY_SENDERS_ANY)
            CALLS_NONE -> DndPolicy(cat, prevCallSenders)
            else -> DndPolicy(cat or PRIORITY_CATEGORY_CALLS, PRIORITY_SENDERS_STARRED)
        }
    }

    /** A focus "on" that started at [atMs] has ended by itself at [nowMs]. */
    fun expired(atMs: Long, nowMs: Long): Boolean = nowMs >= atMs + Timers.FOCUS_MAX_MS
}
