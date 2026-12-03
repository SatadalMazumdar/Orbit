// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.io.ByteArrayInputStream
import java.io.IOException
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

class SseTest {
    private fun read(text: String, maxLine: Int = SseParser.MAX_LINE): List<SseEvent> {
        val out = ArrayList<SseEvent>()
        SseParser.read(ByteArrayInputStream(text.encodeToByteArray()), maxLine) { out += it }
        return out
    }

    @Test fun parsesEventsCommentsAndLineEndings() {
        val evs = read(
            ": keep-alive\n" +
                "event: hello\ndata: {\"a\":1}\n\n" +
                "event:devices\r\ndata:{\"b\":\r\ndata: 2}\r\n\r\n" + // CRLF, no space after colon, multi-line data
                "data: plain\rid: 7\r\r" + // CR only, default event name
                "event: action\n\n" + // no data: dropped
                "retry: 1000\nevent: call\ndata: x\n", // no final blank line: incomplete, dropped
        )
        assertEquals(listOf("hello", "devices", "message"), evs.map { it.event })
        assertEquals("{\"a\":1}", evs[0].data)
        assertEquals("{\"b\":\n2}", evs[1].data)
        assertEquals("plain", evs[2].data); assertEquals("7", evs[2].id)
    }

    @Test fun utf8SplitAcrossChunksSurvives() {
        val body = "event: call\ndata: {\"name\":\"Mamá 📞\"}\n\n"
        val big = ": " + "x".repeat(8 * 1024 - 5) + "\n" + body // pushes the multibyte chars across the 8 KB read boundary
        val evs = read(big)
        assertEquals("{\"name\":\"Mamá 📞\"}", evs.single().data)
    }

    @Test fun oversizedLineFailsAndOversizedEventIsDropped() {
        assertFailsWith<IOException> { read("data: " + "x".repeat(100) + "\n\n", maxLine = 50) }
        val p = SseParser(maxEvent = 10)
        p.line("data: 0123456789abc")
        assertNull(p.line(""))
        p.line("data: ok")
        assertEquals("ok", p.line("")!!.data)
    }

    @Test fun streamToLiveMessages() {
        val msgs = read("event: hello\ndata: {\"devices\":[{\"id\":\"pc\",\"online\":true}]}\n\nevent: action\ndata: {\"actionId\":\"1\",\"state\":\"done\"}\n\n")
            .mapNotNull { LiveMsg.parse(it) }
        assertTrue(msgs[0] is LiveMsg.Hello)
        assertTrue((msgs[1] as LiveMsg.Action).event.done)
    }
}
