// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.io.IOException
import java.io.InputStream

/** One Server-Sent Event (V3-API 1). [event] defaults to "message" as in the SSE spec. */
data class SseEvent(val event: String, val data: String, val id: String? = null)

/**
 * Incremental `text/event-stream` parser (WHATWG SSE subset: `event`, `data`, `id`; comments and `retry` ignored).
 * Feed it lines without their terminator; a blank line dispatches. An event with no `data` line is dropped (per spec).
 * Events whose data exceeds [maxEvent] bytes are dropped whole (the stream keeps going).
 */
class SseParser(private val maxEvent: Int = MAX_EVENT) {
    private var event: String? = null
    private var id: String? = null
    private val data = StringBuilder()
    private var hasData = false
    private var tooBig = false

    fun line(line: String): SseEvent? {
        if (line.isEmpty()) return dispatch()
        if (line.startsWith(":")) return null // comment / keep-alive
        val colon = line.indexOf(':')
        val field = if (colon < 0) line else line.substring(0, colon)
        var value = if (colon < 0) "" else line.substring(colon + 1)
        if (value.startsWith(" ")) value = value.substring(1)
        when (field) {
            "event" -> event = value
            "id" -> if ('\u0000' !in value) id = value
            "data" -> {
                if (hasData) data.append('\n')
                data.append(value)
                hasData = true
                if (data.length > maxEvent) { tooBig = true; data.setLength(0) }
            }
        }
        return null
    }

    private fun dispatch(): SseEvent? {
        val out = if (hasData && !tooBig) SseEvent(event?.takeIf { it.isNotEmpty() } ?: "message", data.toString(), id) else null
        event = null; data.setLength(0); hasData = false; tooBig = false
        return out
    }

    companion object {
        /** Cap for one event's data (a `hello` with 500 devices stays far below). */
        const val MAX_EVENT = 4 shl 20
        /** Cap for one line; longer lines are a broken / hostile stream. */
        const val MAX_LINE = MAX_EVENT + 64

        /**
         * Reads [input] until EOF, calling [onEvent] for every complete event. Lines end in LF, CRLF or CR (UTF-8).
         * A line over [MAX_LINE] bytes throws IOException. Returns normally at EOF.
         */
        fun read(input: InputStream, maxLine: Int = MAX_LINE, onEvent: (SseEvent) -> Unit) {
            val parser = SseParser(minOf(MAX_EVENT, maxLine))
            val buf = java.io.ByteArrayOutputStream(1024)
            val chunk = ByteArray(8 * 1024)
            var lastCr = false
            fun flush() {
                val line = buf.toByteArray().decodeToString()
                buf.reset()
                parser.line(line)?.let(onEvent)
            }
            while (true) {
                val n = input.read(chunk)
                if (n < 0) break
                for (i in 0 until n) {
                    val b = chunk[i]
                    when (b) {
                        '\n'.code.toByte() -> { if (!lastCr) flush(); lastCr = false }
                        '\r'.code.toByte() -> { flush(); lastCr = true }
                        else -> {
                            lastCr = false
                            if (buf.size() >= maxLine) throw IOException("Event stream line too long")
                            buf.write(b.toInt())
                        }
                    }
                }
            }
        }
    }
}
