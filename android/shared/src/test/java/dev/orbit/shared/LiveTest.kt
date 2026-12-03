// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue

class LiveTest {
    @Test fun actionEventParses() {
        val e = ActionEvent.parse("""{"actionId":"a1b2","device":"pc","action":"shutdown","state":"pending","message":"Shutting down","undoUntil":"2026-11-04T10:00:10Z"}""")!!
        assertEquals("a1b2", e.actionId); assertEquals("pc", e.device); assertEquals("shutdown", e.action)
        assertTrue(e.pending); assertEquals("Shutting down", e.message); assertNull(e.error)
        assertEquals(java.time.Instant.parse("2026-11-04T10:00:10Z").toEpochMilli(), e.undoUntil)
        val f = ActionEvent.parse("""{"actionId":"x","device":"pc","action":"lock","state":"failed","error":"denied","undoUntil":null}""")!!
        assertTrue(f.failed); assertEquals("denied", f.error); assertNull(f.undoUntil)
        assertNull(ActionEvent.parse("""{"device":"pc"}""")) // no id
        assertNull(ActionEvent.parse("not json"))
        assertNull(ActionEvent.parse(null))
    }

    @Test fun callInfoParses() {
        val c = CallInfo.parse("""{"phoneId":"android-1","phoneName":"S24","callId":"c1","name":"Mom","number":"+911234",
            "incoming":true,"state":"active","since":"2026-11-04T10:00:00Z","extra":1}""")!!
        assertEquals("android-1", c.phoneId); assertEquals("S24", c.phoneName); assertEquals("c1", c.callId)
        assertEquals("Mom", c.label); assertTrue(c.incoming); assertEquals(CallInfo.STATE_ACTIVE, c.state); assertTrue(c.active)
        assertEquals(java.time.Instant.parse("2026-11-04T10:00:00Z").toEpochMilli(), c.since)
        // minimal: defaults
        val m = CallInfo.parse("""{"phoneId":"p","state":"ringing"}""")!!
        assertEquals(0L, m.since); assertFalse(m.incoming)
        assertEquals("Unknown", m.label); assertTrue(m.ringing)
        assertEquals("+1", CallInfo.parse("""{"phoneId":"p","name":"","number":"+1"}""")!!.label)
        assertNull(CallInfo.parse("""{"state":"ringing"}"""))
    }

    @Test fun callListParsesBothShapes() {
        val wrapped = OrbitJson.parseToJsonElement("""{"calls":[{"phoneId":"a"},{"bad":1},{"phoneId":"b"}]}""")
        assertEquals(listOf("a", "b"), CallInfo.parseList(wrapped).map { it.phoneId })
        val bare = OrbitJson.parseToJsonElement("""[{"phoneId":"a"}]""")
        assertEquals(1, CallInfo.parseList(bare).size)
        assertEquals(0, CallInfo.parseList(OrbitJson.parseToJsonElement("""{"calls":null}""")).size)
    }

    @Test fun liveMsgParsesEveryEvent() {
        val hello = LiveMsg.parse(SseEvent("hello", """{"devices":[{"id":"pc","name":"Desk","agent":true,"caps":["power","media"],
            "trust":"full","primary":"lock"},{"broken":true}],"calls":[{"phoneId":"p"}],"config":{"labs":{"screen":true}},"now":"2026-11-04T10:00:00Z"}"""))
        assertIs<LiveMsg.Hello>(hello)
        val pc = hello.devices!!.single()
        assertEquals(listOf("power", "media"), pc.caps); assertEquals("full", pc.trust); assertEquals("lock", pc.primary)
        assertEquals(1, hello.calls!!.size); assertEquals(true, hello.config!!.labsScreen)
        // parts the agent didn't register are null, not empty
        val bare = LiveMsg.parse(SseEvent("hello", """{"now":"x"}""")) as LiveMsg.Hello
        assertNull(bare.devices); assertNull(bare.calls); assertNull(bare.config)

        assertEquals(1, (LiveMsg.parse(SseEvent("devices", """{"devices":[{"id":"a"}]}""")) as LiveMsg.DeviceList).devices.size)
        assertEquals("a1", (LiveMsg.parse(SseEvent("action", """{"actionId":"a1","state":"done"}""")) as LiveMsg.Action).event.actionId)
        assertEquals("p", (LiveMsg.parse(SseEvent("call", """{"phoneId":"p","state":"active"}""")) as LiveMsg.Call).call.phoneId)
        assertEquals(2, (LiveMsg.parse(SseEvent("calls", """{"calls":[{"phoneId":"p"},{"phoneId":"q"}]}""")) as LiveMsg.Calls).calls.size)
        val cfg = (LiveMsg.parse(SseEvent("config", """{"labs":{"screen":false},"modules":{"calls":true,"remote":false,"x":"y"}}""")) as LiveMsg.Config).config
        assertEquals(false, cfg.labsScreen); assertEquals(mapOf("calls" to true, "remote" to false), cfg.modules)
        assertIs<LiveMsg.Notify>(LiveMsg.parse(SseEvent("notify", """{"id":"n"}""")))
        assertNull(LiveMsg.parse(SseEvent("future", """{}""")))
        assertNull(LiveMsg.parse(SseEvent("devices", "garbage")))
    }

    @Test fun deviceV3FieldsDefaultForOldAgents() {
        val d = decodeJsonOrNull<Device>("""{"id":"pc","caps":null}""")!!
        assertEquals(emptyList(), d.caps); assertNull(d.trust); assertNull(d.primary)
    }

    private fun call(phone: String, state: String, id: String = "c1") = CallInfo(phone, "Phone", id, null, "+1", true, state, 0)

    @Test fun callBookMergesSources() {
        val book = CallBook(endedLingerMs = 1000)
        assertTrue(book.put("pcA", call("p", CallInfo.STATE_RINGING), 0))
        assertTrue(book.put("pcA", call("p", CallInfo.STATE_ACTIVE), 10))
        // a lagging PC repeating "ringing" for the same call doesn't move it back
        assertFalse(book.put("pcB", call("p", CallInfo.STATE_RINGING), 20))
        assertEquals(CallInfo.STATE_ACTIVE, book.list(20).single().state)
        // but another source may otherwise refine it
        assertTrue(book.put("pcB", call("p", CallInfo.STATE_ANSWERING), 30))
        // the same source is authoritative and ordered
        assertTrue(book.put("pcA", call("p", CallInfo.STATE_ACTIVE), 40))
        // an `ended` for an older call doesn't end the new one
        assertTrue(book.put("pcA", call("p", CallInfo.STATE_RINGING, "c2"), 50))
        assertFalse(book.put("msg", call("p", CallInfo.STATE_ENDED, "c1"), 60))
        assertEquals("c2", book.list(60).single().callId)
        // ended lingers, then disappears
        book.put("pcA", call("p", CallInfo.STATE_ENDED, "c2"), 100)
        assertEquals(CallInfo.STATE_ENDED, book.list(500).single().state)
        assertEquals(600, book.nextExpiry(500))
        assertTrue(book.list(1200).isEmpty())
    }

    @Test fun callBookReplaceAndExpiry() {
        val book = CallBook()
        book.replaceFrom("pcA", listOf(call("p", CallInfo.STATE_RINGING), call("q", CallInfo.STATE_ACTIVE)), 0)
        book.put("msg:r", call("r", CallInfo.STATE_ACTIVE), 0)
        assertEquals(listOf("p", "q", "r").toSet(), book.list(0).map { it.phoneId }.toSet())
        assertEquals("p", book.list(0).first().phoneId) // ringing first
        // pcA no longer lists p: dropped; r came from another source and stays
        assertTrue(book.replaceFrom("pcA", listOf(call("q", CallInfo.STATE_ACTIVE)), 5))
        assertEquals(setOf("q", "r"), book.list(5).map { it.phoneId }.toSet())
        assertTrue(book.dropSource("pcA"))
        assertEquals(listOf("r"), book.list(5).map { it.phoneId })
        // a ringing call nobody ended expires after 2 min
        book.put("x", call("s", CallInfo.STATE_RINGING), 0)
        assertTrue(book.list(CallBook.RINGING_TTL_MS + 1).none { it.phoneId == "s" })
    }

    @Test fun callFromV2Msg() {
        val ringing = CallBook.fromMsg("p", "S24", CallBody("c", Msgs.CALL_RINGING, "+1", "Mom", true, "2026-11-04T10:00:00Z"), 5)
        assertEquals(CallInfo.STATE_RINGING, ringing.state); assertEquals("Mom", ringing.label)
        val off = CallBook.fromMsg("p", "S24", CallBody("c", Msgs.CALL_OFFHOOK, time = "bad"), 5)
        assertEquals(CallInfo.STATE_ACTIVE, off.state); assertEquals(5, off.since)
        assertEquals(CallInfo.STATE_ENDED, CallBook.fromMsg("p", "S24", CallBody("c", Msgs.CALL_IDLE), 5).state)
    }
}
