// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

class AgentCallTest {
    private val now = Instant.parse("2026-11-14T10:00:00Z")
    private fun call(id: String = "q1", priority: Boolean = false, expires: String? = "2026-11-14T10:10:00Z") =
        AgentCallBody(id, "pc-desk", "Desk", "Claude", "Deploy to prod?", "**Details**", "No answer for 5 minutes", listOf("Yes", "No"), false, priority, expires)
    private fun step(cur: AgentCalls.Active?, e: AgentCalls.Event, at: Instant = now) = AgentCalls.next(cur, e, at)
    private val incoming = AgentCalls.Event.Incoming(call())

    @Test fun decodesThePcsMessages() {
        val c = decodeJsonOrNull<AgentCallBody>(
            """{"id":"a1","pc":"pc-desk","pcName":"Desk","agent":"Claude","title":"Deploy?","body":"- [ ] check","reason":"Waiting 5 min",
               "options":["Yes","No"],"allowText":true,"priority":true,"expires":"2026-11-14T15:40:00+05:30","later":1}""",
        )!!
        assertTrue(c.priority && c.allowText)
        assertEquals(Instant.parse("2026-11-14T10:10:00Z"), c.expiresAt)
        assertEquals(AgentCallEndBody("a1", "answered"), decodeJsonOrNull<AgentCallEndBody>("""{"id":"a1","state":"answered"}"""))
        // As a question for the inbox: open, with its options; no options means free text.
        val q = c.question()
        assertTrue(AgentMsgs.isOpen(q, now))
        assertNull(AgentMsgs.answerProblem(q, "Yes", now))
        assertTrue(decodeJsonOrNull<AgentCallBody>("""{"id":"b"}""")!!.question().allowText)
        assertEquals("Claude on Desk", AgentCalls.caller(c))
        assertEquals("An agent on your PC", AgentCalls.caller(AgentCallBody("x")))
    }

    @Test fun alertingRespectsThePhoneUnlessPriority() {
        // call × ringer mode × Do Not Disturb
        val ring = AgentCalls.alert(false, RingerMode.Normal, dnd = false)
        assertEquals(CallAlert(CallChannel.Call, CallSound.Ringtone, vibrate = true, fullScreen = true, quiet = false), ring)
        assertFalse(ring.ownSound) // the channel rings: the system keeps applying the phone's modes
        assertEquals(CallAlert(CallChannel.Call, CallSound.None, vibrate = true, fullScreen = true, quiet = false), AgentCalls.alert(false, RingerMode.Vibrate, false))
        val quiet = CallAlert(CallChannel.Call, CallSound.None, vibrate = false, fullScreen = false, quiet = true)
        assertEquals(quiet, AgentCalls.alert(false, RingerMode.Silent, false))
        for (mode in RingerMode.entries) assertEquals(quiet, AgentCalls.alert(false, mode, dnd = true), "DND, $mode")

        // priority: the same everywhere — alarm sound Orbit plays itself, vibration, full screen, its own channel
        val loud = CallAlert(CallChannel.Priority, CallSound.Alarm, vibrate = true, fullScreen = true, quiet = false)
        for (mode in RingerMode.entries) for (dnd in listOf(false, true)) assertEquals(loud, AgentCalls.alert(true, mode, dnd), "$mode dnd=$dnd")
        assertTrue(loud.ownSound)
    }

    @Test fun surfaceFallsBackToHeadsUp() {
        val ring = AgentCalls.alert(false, RingerMode.Normal, false)
        assertEquals(CallSurface.FullScreen, AgentCalls.surface(ring, fullScreenAllowed = true))
        assertEquals(CallSurface.HeadsUp, AgentCalls.surface(ring, fullScreenAllowed = false))
        assertEquals(CallSurface.HeadsUp, AgentCalls.surface(AgentCalls.alert(true, RingerMode.Silent, true), fullScreenAllowed = false))
        assertEquals(CallSurface.Quiet, AgentCalls.surface(AgentCalls.alert(false, RingerMode.Silent, false), fullScreenAllowed = true))
    }

    @Test fun callRingsThenIsMissedThenExpires() {
        var a = step(null, incoming)!!
        assertTrue(a.ringing && !a.missed && !a.over)
        a = step(a, AgentCalls.Event.Tick, now.plusSeconds(59))!!
        assertTrue(a.ringing)
        a = step(a, AgentCalls.Event.Tick, now.plusSeconds(60))!!
        assertTrue(!a.ringing && a.missed && !a.over) // rang out: quiet, still answerable
        assertTrue(AgentCalls.leavesMissed(a))
        assertSame(a, step(a, AgentCalls.Event.Tick, now.plusSeconds(120)))
        a = step(a, AgentCalls.Event.Tick, now.plusSeconds(600))!!
        assertEquals(AgentCalls.EXPIRED, a.end)
        assertTrue(a.over && AgentCalls.leavesMissed(a))
        assertSame(a, step(a, AgentCalls.Event.Tick, now.plusSeconds(700)))
    }

    @Test fun callEndsWhenAnyDeviceAnswers() {
        val a = step(null, incoming)!!
        assertSame(a, step(a, AgentCalls.Event.Ended("other", "answered"))) // not this call
        val answered = step(a, AgentCalls.Event.Ended("q1", "answered"), now.plusSeconds(5))!!
        assertTrue(answered.over && !answered.ringing)
        assertEquals("answered", answered.end)
        assertFalse(AgentCalls.leavesMissed(answered))
        // Answered after it rang out: no "missed" note stays.
        val late = step(step(a, AgentCalls.Event.Tick, now.plusSeconds(61)), AgentCalls.Event.Ended("q1", "dismissed"), now.plusSeconds(90))!!
        assertTrue(late.missed && !AgentCalls.leavesMissed(late))
        assertEquals("dismissed", step(a, AgentCalls.Event.Ended("q1", ""))!!.end)
        assertNull(step(null, AgentCalls.Event.Ended("q1", "answered")))
        assertSame(answered, step(answered, AgentCalls.Event.Ended("q1", "expired"))) // over stays over
    }

    @Test fun silenceKeepsTheCall() {
        val a = step(step(null, incoming), AgentCalls.Event.Silence)!!
        assertTrue(!a.ringing && !a.missed && !a.over)
        assertFalse(AgentCalls.leavesMissed(a))
        assertSame(a, step(a, AgentCalls.Event.Tick, now.plusSeconds(120))) // silenced isn't missed
        assertNull(step(null, AgentCalls.Event.Silence))
    }

    @Test fun whichCallShows() {
        val a = step(null, incoming)!!
        // Delivered twice (two transports): one call, it doesn't start ringing again.
        assertSame(a, step(a, incoming, now.plusSeconds(30)))
        // Already expired when it arrives (the phone was offline): it never rings.
        assertNull(step(null, AgentCalls.Event.Incoming(call(expires = "2026-11-14T09:59:59Z"))))
        assertNull(step(null, AgentCalls.Event.Incoming(call(expires = "2026-11-14T10:00:00Z"))))
        // No expiry given: it rings (and is missed after a minute).
        assertTrue(step(null, AgentCalls.Event.Incoming(call(expires = null)))!!.ringing)
        // Another call takes over, a priority one too; but an ordinary one never pushes a priority call aside.
        assertEquals("q2", step(a, AgentCalls.Event.Incoming(call("q2")), now.plusSeconds(10))!!.call.id)
        val p = step(a, AgentCalls.Event.Incoming(call("p", priority = true)), now.plusSeconds(10))!!
        assertTrue(p.call.priority && p.ringing && p.since == now.plusSeconds(10))
        assertSame(p, step(p, AgentCalls.Event.Incoming(call("q3")), now.plusSeconds(20)))
        assertEquals("p2", step(p, AgentCalls.Event.Incoming(call("p2", priority = true)), now.plusSeconds(20))!!.call.id)
        // After a call ended, the next one starts fresh.
        val over = step(p, AgentCalls.Event.Ended("p", "answered"))
        assertEquals("q4", step(over, AgentCalls.Event.Incoming(call("q4")))!!.call.id)
        assertEquals("Priority call", AgentCalls.label(p.call))
        assertEquals("Missed priority call", AgentCalls.missedTitle(p.call))
        assertEquals("Missed call", AgentCalls.missedTitle(a.call))
    }

    @Test fun theSameQuestionRingsAgain() {
        val a = step(null, incoming)!!
        val missed = step(a, AgentCalls.Event.Tick, now.plusSeconds(AgentCalls.RING_SECONDS))!!
        assertTrue(missed.missed && !missed.ringing)
        // ring 2 (alarm mode on the PC): rings again, through Silent / DND
        val again = step(missed, AgentCalls.Event.Incoming(call().copy(ring = 2, alarm = true)), now.plusSeconds(120))!!
        assertTrue(again.ringing && !again.missed && again.call.breaksThrough && again.since == now.plusSeconds(120))
        assertEquals("Alarm call", AgentCalls.label(again.call))
        // the same ring delivered twice doesn't
        assertSame(again, step(again, AgentCalls.Event.Incoming(call().copy(ring = 2, alarm = true)), now.plusSeconds(125)))
        // escalated to a priority call: rings again even over an ordinary call of the same question
        val p = step(again, AgentCalls.Event.Incoming(call(priority = true).copy(ring = 3)), now.plusSeconds(130))!!
        assertTrue(p.call.priority && p.ringing)
        val alarm = AgentCalls.alert(again.call.breaksThrough, RingerMode.Silent, dnd = true)
        assertEquals(CallSound.Alarm, alarm.sound)
    }
}
