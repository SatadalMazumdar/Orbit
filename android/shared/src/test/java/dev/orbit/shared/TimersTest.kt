// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** PROTOCOL 25.2 / 25.3: phases, rolling forward, titles, the book's ordering / limits, local changes, wire shape. */
class TimersTest {
    private val t0 = 1_762_336_800_000L // 2025-11-05T10:00:00Z
    private val min = 60_000L

    private fun timer(
        id: String = "a1", minutes: Int = 25, pomodoro: Boolean = false, phase: Int = 0, endsMs: Long? = t0 + minutes * min,
        state: String = Timers.RUNNING, atMs: Long = t0, label: String = "", left: Long = 0,
    ) = Timer(id, label, minutes, pomodoro, state, phase, endsMs?.let { SyncMsgs.stamp(it) }, left, "pc-1", SyncMsgs.stamp(atMs))

    @Test
    fun phaseLengths() {
        val p = timer(pomodoro = true, minutes = 30)
        assertEquals(listOf(30L, 5, 30, 5, 30, 5, 30, 15), (0..7).map { Timers.phaseMs(p, it) / min })
        assertEquals(7, Timers.lastPhase(p))
        assertEquals(0, Timers.lastPhase(timer(minutes = 4)))
        assertEquals(4 * min, Timers.phaseMs(timer(minutes = 4), 0))
    }

    @Test
    fun rollForwardPlainTimer() {
        val t = timer(minutes = 4)
        assertEquals(t, Timers.rollForward(t, t0 + 4 * min - 1))
        val done = Timers.rollForward(t, t0 + 4 * min)
        assertEquals(Timers.DONE, done.state)
        assertEquals(SyncMsgs.stamp(t0 + 4 * min), done.ends)
        assertEquals(done, Timers.rollForward(done, t0 + 60 * min))
        val paused = timer(state = Timers.PAUSED, endsMs = null, left = 1000)
        assertEquals(paused, Timers.rollForward(paused, t0 + 600 * min))
    }

    @Test
    fun rollForwardPomodoroStartsEachPhaseAtTheOldEnd() {
        val p = timer(pomodoro = true) // 25 / 5 / 25 / 5 / 25 / 5 / 25 / 15
        val r1 = Timers.rollForward(p, t0 + 26 * min)
        assertEquals(1, r1.phase)
        assertEquals(SyncMsgs.stamp(t0 + 30 * min), r1.ends)
        val r3 = Timers.rollForward(p, t0 + 61 * min) // 25+5+25 = 55 → phase 3 ends at 60, phase 4 ends at 85
        assertEquals(4, r3.phase)
        assertEquals(SyncMsgs.stamp(t0 + 85 * min), r3.ends)
        val long = Timers.rollForward(p, t0 + 115 * min) // 4×25 + 3×5 = 115 → long break until 130
        assertEquals(7, long.phase)
        assertEquals(SyncMsgs.stamp(t0 + 130 * min), long.ends)
        val done = Timers.rollForward(p, t0 + 999 * min)
        assertEquals(Timers.DONE, done.state)
        assertEquals(7, done.phase)
        assertEquals(SyncMsgs.stamp(t0 + 130 * min), done.ends)
    }

    @Test
    fun titles() {
        assertEquals("Timer", Timers.title(timer()))
        assertEquals("Tea", Timers.title(timer(label = "Tea")))
        assertEquals("Focus 1/4", Timers.title(timer(pomodoro = true)))
        assertEquals("Focus 2/4 · Write report", Timers.title(timer(pomodoro = true, phase = 2, label = "Write report")))
        assertEquals("Break 1/4", Timers.title(timer(pomodoro = true, phase = 1)))
        assertEquals("Break 2/4", Timers.title(timer(pomodoro = true, phase = 3)))
        assertEquals("Break 3/4", Timers.title(timer(pomodoro = true, phase = 5)))
        assertEquals("Long break", Timers.title(timer(pomodoro = true, phase = 7)))
        assertEquals("Break time", Timers.phaseEndText(timer(pomodoro = true, phase = 1)))
        assertEquals("Back to focus", Timers.phaseEndText(timer(pomodoro = true, phase = 2)))
        assertEquals("Time's up", Timers.phaseEndText(timer(state = Timers.DONE)))
        assertEquals("12:30", Timers.clock(12 * min + 30_000))
        assertEquals("1:00:00", Timers.clock(60 * min))
    }

    @Test
    fun newestAtWins() {
        val b = TimerBook()
        assertTrue(b.apply(timer(atMs = t0), t0))
        assertFalse(b.apply(timer(atMs = t0, label = "same at"), t0))
        assertFalse(b.apply(timer(atMs = t0 - 1, label = "older"), t0))
        assertTrue(b.apply(timer(atMs = t0 + 1, label = "newer"), t0 + 1))
        assertEquals("newer", b.get("a1")!!.label)
    }

    @Test
    fun stoppedRemovesAndOlderCopiesStayGone() {
        val b = TimerBook()
        b.apply(timer(atMs = t0), t0)
        assertTrue(b.apply(TimerStop("a1", at = SyncMsgs.stamp(t0 + 5)), t0 + 5))
        assertNull(b.get("a1"))
        assertFalse(b.apply(timer(atMs = t0 + 2), t0 + 6)) // a late relay of an older copy
        assertTrue(b.apply(timer(atMs = t0 + 10), t0 + 10)) // a newer one (restarted) counts
        val wire = Msgs.create(Msgs.TIMER, "pc", "PC", Msgs.ALL, TimerStop("a1", at = "2025-11-05T10:00:00Z"))
        assertEquals(setOf("id", "state", "at"), wire.body.keys)
        assertEquals(Timers.STOPPED, wire.bodyAs<Timer>()!!.state)
    }

    @Test
    fun invalidBodiesIgnored() {
        val b = TimerBook()
        assertFalse(b.apply(timer(minutes = 0), t0))
        assertFalse(b.apply(timer(minutes = 601), t0))
        assertFalse(b.apply(timer(phase = 1), t0)) // a plain timer has phase 0 only
        assertFalse(b.apply(timer(state = "bogus"), t0))
        assertFalse(b.apply(timer(endsMs = null), t0))
        assertFalse(b.apply(timer().copy(at = ""), t0))
        assertTrue(b.apply(timer(label = "x".repeat(80)), t0))
        assertEquals(48, b.get("a1")!!.label.length)
    }

    @Test
    fun tickReportsPhaseEndsOnce() {
        val b = TimerBook()
        b.apply(timer(pomodoro = true), t0)
        assertTrue(b.tick(t0 + 24 * min).isEmpty())
        val ended = b.tick(t0 + 25 * min)
        assertEquals(1, ended.single().phase)
        assertTrue(b.tick(t0 + 25 * min + 1).isEmpty())
        assertEquals(t0 + 30 * min, b.nextEnd())
    }

    @Test
    fun receivedTimersAreStoredRolledForward() {
        val b = TimerBook()
        b.apply(timer(pomodoro = true), t0 + 26 * min) // arrived late: already in the first break
        assertEquals(1, b.get("a1")!!.phase)
        assertTrue(b.tick(t0 + 26 * min).isEmpty())
    }

    @Test
    fun doneOnesForgottenAfterTenMinutes() {
        val b = TimerBook()
        b.apply(timer(minutes = 1), t0)
        assertEquals(Timers.DONE, b.tick(t0 + min).single().state)
        b.tick(t0 + min + Timers.DONE_KEEP_MS - 1)
        assertNotNull(b.get("a1"))
        b.tick(t0 + min + Timers.DONE_KEEP_MS)
        assertNull(b.get("a1"))
    }

    @Test
    fun atMostTenOldestDoneFirst() {
        val b = TimerBook()
        b.apply(timer(id = "done-late", state = Timers.DONE, endsMs = t0 - 1000), t0)
        b.apply(timer(id = "done-early", state = Timers.DONE, endsMs = t0 - 2000), t0)
        for (i in 1..9) b.apply(timer(id = "r$i"), t0)
        assertEquals(10, b.all().size)
        assertNull(b.get("done-early"))
        assertNotNull(b.get("done-late"))
        b.apply(timer(id = "r10"), t0)
        assertNull(b.get("done-late"))
        b.apply(timer(id = "r11"), t0)
        assertNull(b.get("r1")) // no done ones left: the oldest goes
        assertEquals(10, b.all().size)
    }

    @Test
    fun localChanges() {
        val t = timer(minutes = 10)
        val p = Timers.pause(t, t0 + 4 * min)!!
        assertEquals(Timers.PAUSED, p.state)
        assertNull(p.ends)
        assertEquals(6 * min, p.left)
        assertEquals(SyncMsgs.stamp(t0 + 4 * min), p.at)
        assertNull(Timers.pause(p, t0 + 5 * min))
        val r = Timers.resume(p, t0 + 20 * min)!!
        assertEquals(Timers.RUNNING, r.state)
        assertEquals(SyncMsgs.stamp(t0 + 26 * min), r.ends)
        assertNull(Timers.resume(r, t0))
        assertEquals(SyncMsgs.stamp(t0 + 31 * min), Timers.add(r, t0 + 21 * min).ends)
        assertEquals(11 * min, Timers.add(p, t0 + 5 * min).left)
        val restarted = Timers.add(t, t0 + 60 * min) // done by then: starts again with 5 min
        assertEquals(Timers.RUNNING, restarted.state)
        assertEquals(SyncMsgs.stamp(t0 + 65 * min), restarted.ends)
        // `at` always moves forward, even when the clock is behind the last change.
        assertEquals(SyncMsgs.stamp(t0 + 1), Timers.pause(t, t0 - 10_000)!!.at)
        assertEquals(SyncMsgs.stamp(t0 + 1), Timers.stop(t, t0 - 10_000).at)
    }

    @Test
    fun wireShapeMatchesTheSpec() {
        val json = """{"id":"a1b2c3d4e5f60718","label":"Tea","minutes":4,"pomodoro":false,"state":"running","phase":0,
            "ends":"2026-11-05T10:04:00Z","left":0,"by":"pc-1","at":"2026-11-05T10:00:00Z","focus":false}"""
        val t = decodeJsonOrNull<Timer>(json)!!
        assertEquals("Tea", t.label)
        assertEquals(4, t.minutes)
        assertTrue(Timers.valid(t))
        val paused = encodeJson(t.copy(state = Timers.PAUSED, ends = null, left = 1000))
        assertFalse(paused.contains("ends"))
        val m = Msgs.create(Msgs.TIMER, "android-1", "Pixel", Msgs.ALL, t)
        assertEquals(setOf("id", "label", "minutes", "pomodoro", "state", "phase", "ends", "left", "by", "at", "focus"), m.body.keys)
        val f = Msgs.create(Msgs.FOCUS, "pc-1", "PC", Msgs.ALL, FocusBody(true, "pc-1", "a1", "2026-11-05T10:00:00Z"))
        assertEquals(setOf("on", "device", "timer", "at", "calls", "repeatCallers", "allowApps"), f.body.keys)
        val old = decodeJsonOrNull<FocusBody>("""{"on":true,"device":"pc-1","timer":"a1","at":"2026-11-05T10:00:00Z"}""")!!
        assertEquals(Focus.CALLS_STARRED, old.calls)
        assertTrue(old.repeatCallers)
        assertTrue(old.allowApps.isEmpty())
        assertEquals("timer", Msgs.TIMER)
        assertEquals("focus", Msgs.FOCUS)
    }

    @Test
    fun focusExpiresAfterFourHours() {
        assertFalse(Focus.expired(t0, t0 + Timers.FOCUS_MAX_MS - 1))
        assertTrue(Focus.expired(t0, t0 + Timers.FOCUS_MAX_MS))
        assertTrue(Focus.valid(FocusBody(true, "pc", "a1", "x")))
        assertFalse(Focus.valid(FocusBody(true, "pc", "a1", "")))
    }

    @Test
    fun focusDndPolicy() {
        val calls = Focus.PRIORITY_CATEGORY_CALLS
        val repeat = Focus.PRIORITY_CATEGORY_REPEAT_CALLERS
        val alarms = Focus.PRIORITY_CATEGORY_ALARMS
        val messages = 1 shl 2 // PRIORITY_CATEGORY_MESSAGES: left as the user had it
        assertEquals(8, calls)
        assertEquals(16, repeat)
        assertEquals(32, alarms)
        assertEquals(2, Focus.PRIORITY_SENDERS_STARRED)
        assertEquals(0, Focus.PRIORITY_SENDERS_ANY)
        assertEquals(Focus.DndPolicy(messages or calls or repeat or alarms, Focus.PRIORITY_SENDERS_STARRED),
            Focus.dndPolicy(messages, Focus.PRIORITY_SENDERS_CONTACTS, Focus.CALLS_STARRED, true))
        assertEquals(Focus.DndPolicy(calls or alarms, Focus.PRIORITY_SENDERS_ANY),
            Focus.dndPolicy(repeat, Focus.PRIORITY_SENDERS_STARRED, Focus.CALLS_ALL, false))
        assertEquals(Focus.DndPolicy(repeat or alarms, Focus.PRIORITY_SENDERS_CONTACTS),
            Focus.dndPolicy(calls, Focus.PRIORITY_SENDERS_CONTACTS, Focus.CALLS_NONE, true))
        assertEquals(Focus.DndPolicy(alarms, Focus.PRIORITY_SENDERS_ANY), Focus.dndPolicy(calls or repeat, 0, Focus.CALLS_NONE, false))
        // Unknown → starred (the default).
        assertEquals(Focus.PRIORITY_SENDERS_STARRED, Focus.dndPolicy(0, 0, "bogus", true).callSenders)
    }
}
