// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.PushbackInputStream
import java.security.MessageDigest

// Screen control (PROTOCOL 15, 20.6): `GET /api/screen/info`, the MJPEG stream and `POST /api/screen/input`. The
// H.264 stream, window list and presets are in Video.kt.

@Serializable
data class ScreenMonitor(val index: Int = 0, val width: Int = 0, val height: Int = 0, val primary: Boolean = false)

@Serializable
data class ScreenInfo(
    val enabled: Boolean = false,
    val monitors: List<ScreenMonitor> = emptyList(),
    /** Virtual mic on the PC that a viewer's microphone can play into ("" = none installed). */
    val mic: String = "",
    /** Stream formats besides tiles (PROTOCOL 20.6): "h264"; empty = MJPEG / tiles only. */
    val video: List<String> = emptyList(),
    /** One window can be shared (`GET /api/screen/windows`, `target` / `window=`). */
    val windows: Boolean = false,
    /** The streamed input pipe (`?pipe=1`); this viewer posts batches either way. */
    val pipe: Boolean = false,
    /** Admin mode is on and set up on the PC (PROTOCOL 48.4): control sessions can see and answer admin prompts. */
    val admin: Boolean = false,
) {
    val h264: Boolean get() = Video.H264 in video
}

/**
 * One input event. [t]: move (x/y 0..1 of the monitor) · rel (dx/dy px) · down/up (b) · click (b, n) · scroll (dy/dx
 * wheel notches) · text (s) · key (k) · keydown/keyup (k, held) · paste (s: put on the PC's clipboard, then Ctrl+V).
 * Control events (PROTOCOL 20.6, also in view-only sessions): ack (ms) · idr · rate (fps, kbps, auto, scale) · target
 * (monitor, window, area) · fit (w, h). Unused fields stay null and are omitted.
 */
@Serializable
data class InputEvent(
    val t: String,
    val x: Float? = null,
    val y: Float? = null,
    val dx: Int? = null,
    val dy: Int? = null,
    val b: String? = null,
    val n: Int? = null,
    val s: String? = null,
    val k: String? = null,
    val ms: Long? = null,
    val fps: Int? = null,
    val kbps: Int? = null,
    val auto: Boolean? = null,
    val scale: Float? = null,
    val monitor: Int? = null,
    val window: String? = null,
    val area: String? = null,
    val w: Int? = null,
    val h: Int? = null,
)

@Serializable
data class ScreenInput(val monitor: Int = 0, val events: List<InputEvent> = emptyList())

/** Stream parameters; the agent clamps fps 1–20, scale 0.2–1, q 30–90. */
data class ScreenQuality(val id: String, val label: String, val fps: Int, val scale: Float, val q: Int)

object Screen {
    const val LEFT = "left"
    const val RIGHT = "right"

    val QUALITIES = listOf(
        ScreenQuality("low", "Fast", 6, 0.4f, 45),
        ScreenQuality("medium", "Balanced", 10, 0.6f, 65),
        ScreenQuality("high", "Sharp", 15, 1f, 85),
    )

    fun quality(id: String?): ScreenQuality = QUALITIES.firstOrNull { it.id == id } ?: QUALITIES[1]

    /** Sticky modifiers of the viewer keyboard: label → key name. */
    val MODIFIERS = listOf("Ctrl" to "ctrl", "Alt" to "alt", "Shift" to "shift", "Win" to "win")

    /** Special keys row (they take the sticky modifiers): label → `key` event name. */
    val KEYS = listOf(
        "Esc" to "esc", "Tab" to "tab", "←" to "left", "↑" to "up", "↓" to "down", "→" to "right",
        "Home" to "home", "End" to "end", "PgUp" to "pageup", "PgDn" to "pagedown", "Del" to "delete",
        "F2" to "f2", "F5" to "f5", "F12" to "f12",
    )

    /** One-tap shortcuts for everyday and editor use: label → `key` event name. */
    val SHORTCUTS = listOf(
        "Copy" to "ctrl+c", "Paste there" to "ctrl+v", "Cut" to "ctrl+x", "Undo" to "ctrl+z", "Redo" to "ctrl+y",
        "Save" to "ctrl+s", "Find" to "ctrl+f", "Select all" to "ctrl+a", "Alt+Tab" to "alt+tab", "Start" to "win",
        "Ctrl+Shift+P" to "ctrl+shift+p", "Ctrl+P" to "ctrl+p", "Ctrl+`" to "ctrl+backquote", "Ctrl+/" to "ctrl+slash",
        "Ctrl+W" to "ctrl+w", "Ctrl+Tab" to "ctrl+tab", "Desktop" to "win+d", "Task Mgr" to "ctrl+shift+esc",
    )

    /** Order modifiers are written in a key combo. */
    private val MOD_ORDER = listOf("ctrl", "alt", "shift", "win")

    /** Key name of a typed character for a combo with modifiers (US layout), or null if it has none. */
    fun comboKey(c: Char): String? = when {
        c in 'a'..'z' || c in '0'..'9' -> c.toString()
        c in 'A'..'Z' -> c.lowercaseChar().toString()
        else -> when (c) {
            ' ' -> "space"; '`' -> "backquote"; '/' -> "slash"; '\\' -> "backslash"; '[' -> "bracketleft"
            ']' -> "bracketright"; ';' -> "semicolon"; '\'' -> "quote"; ',' -> "comma"; '.' -> "period"
            '-' -> "minus"; '=' -> "equal"; '\n' -> "enter"; '\t' -> "tab"
            else -> null
        }
    }

    /** [key] with [mods] in front ("ctrl+shift+p"); an uppercase letter adds shift. Duplicates dropped. */
    fun combo(mods: Collection<String>, key: String, upper: Boolean = false): String {
        val all = (mods + (if (upper) listOf("shift") else emptyList())).toSet()
        val k = key.split('+')
        return (MOD_ORDER.filter { it in all || it in k } + k.filterNot { it in MOD_ORDER }).joinToString("+")
    }

    fun move(x: Float, y: Float) = InputEvent("move", x = x.coerceIn(0f, 1f), y = y.coerceIn(0f, 1f))
    fun rel(dx: Int, dy: Int) = InputEvent("rel", dx = dx, dy = dy)
    fun click(b: String = LEFT, n: Int = 1) = InputEvent("click", b = b, n = n)
    fun down(b: String = LEFT) = InputEvent("down", b = b)
    fun up(b: String = LEFT) = InputEvent("up", b = b)
    fun scroll(dy: Int, dx: Int = 0) = InputEvent("scroll", dx = dx, dy = dy)
    fun text(s: String) = InputEvent("text", s = s)
    fun key(k: String) = InputEvent("key", k = k)
    fun keyDown(k: String) = InputEvent("keydown", k = k)
    fun keyUp(k: String) = InputEvent("keyup", k = k)
    fun paste(s: String) = InputEvent("paste", s = s)

    const val ACK = "ack"
    private val CONTROL = setOf(ACK, "idr", "rate", "target", "fit")
    /** Repeats of these in a row keep only the last. */
    private val LAST_WINS = setOf("idr", "rate", "target", "fit")

    /** Not input: allowed in view-only sessions (PROTOCOL 20.6). */
    fun isControl(e: InputEvent) = e.t in CONTROL

    /** The frame with [captureMs] arrived (sent on arrival, before decoding). */
    fun ack(captureMs: Long) = InputEvent(ACK, ms = captureMs)
    /** Ask for a key frame (the decoder lost track). */
    fun idr() = InputEvent("idr")
    fun rate(p: VideoPreset, scale: Float) = InputEvent("rate", fps = p.fps, kbps = p.kbps, auto = p.auto, scale = scale)
    /** Share [window] ("" = the whole of [monitor]) without reconnecting. */
    fun target(monitor: Int, window: String = "", area: String = "full") = InputEvent("target", monitor = monitor, window = window, area = area)
    /** Resize the shared window's frame to [w]×[h] physical pixels. */
    fun fit(w: Int, h: Int) = InputEvent("fit", w = w, h = h)

    fun streamPath(monitor: Int, q: ScreenQuality, session: String) =
        "/api/screen/stream?monitor=$monitor&fps=${q.fps}&scale=${q.scale}&q=${q.q}&session=${OrbitApi.queryEscape(session)}"

    /**
     * Merges what can be merged without changing the outcome: consecutive `move`s keep the last, consecutive `rel`s
     * and `scroll`s add up, consecutive `text`s join (< 1000 chars), repeated idr / rate / target / fit keep the last.
     * Everything else keeps its order.
     */
    fun coalesce(events: List<InputEvent>): List<InputEvent> {
        val out = ArrayList<InputEvent>(events.size)
        for (e in events) {
            val last = out.lastOrNull()
            when {
                last != null && e.t == "move" && last.t == "move" -> out[out.lastIndex] = e
                last != null && e.t == "rel" && last.t == "rel" ->
                    out[out.lastIndex] = rel((last.dx ?: 0) + (e.dx ?: 0), (last.dy ?: 0) + (e.dy ?: 0))
                last != null && e.t == "scroll" && last.t == "scroll" ->
                    out[out.lastIndex] = scroll((last.dy ?: 0) + (e.dy ?: 0), (last.dx ?: 0) + (e.dx ?: 0))
                last != null && e.t == "text" && last.t == "text" && (last.s.orEmpty().length + e.s.orEmpty().length) < 1000 ->
                    out[out.lastIndex] = text(last.s.orEmpty() + e.s.orEmpty())
                last != null && e.t == last.t && e.t in LAST_WINS -> out[out.lastIndex] = e
                else -> out += e
            }
        }
        return out.filterNot { (it.t == "rel" || it.t == "scroll") && (it.dx ?: 0) == 0 && (it.dy ?: 0) == 0 }
    }

    /** `boundary` parameter of a `multipart/x-mixed-replace` Content-Type (quotes and leading dashes removed). */
    fun boundary(contentType: String?): String? = contentType?.split(';')?.map { it.trim() }
        ?.firstOrNull { it.startsWith("boundary=", true) }?.substringAfter('=')?.trim()?.removeSurrounding("\"")
        ?.removePrefix("--")?.takeIf { it.isNotEmpty() }

    /** `X-Orbit-From` value: percent-encoded UTF-8 (PROTOCOL 15 notes), spaces as %20. */
    fun headerSafe(s: String): String = OrbitApi.queryEscape(s.trim())
}

/** Hex SHA-256 of the UTF-8 text (clipboard echo suppression, PROTOCOL 15). */
fun sha256Hex(text: String): String =
    MessageDigest.getInstance("SHA-256").digest(text.encodeToByteArray()).joinToString("") { "%02x".format(it) }

/**
 * Reads the parts of a `multipart/x-mixed-replace` body. Each part: `--boundary`, headers, blank line, then
 * `Content-Length` bytes (or, without it, everything up to the next boundary line). [next] returns null at the end.
 */
class MjpegReader(input: InputStream, boundary: String, private val maxFrame: Int = 16 shl 20) {
    private val delimiter = "--$boundary"
    private val pushback = PushbackInputStream(BufferedInputStream(input, 64 * 1024), 2)

    fun next(): ByteArray? {
        // Skip to the boundary line.
        while (true) {
            val line = readLine() ?: return null
            if (line == delimiter) break
            if (line == "$delimiter--") return null
        }
        var length = -1
        while (true) {
            val line = readLine() ?: return null
            if (line.isEmpty()) break
            val name = line.substringBefore(':').trim()
            if (name.equals("Content-Length", true)) length = line.substringAfter(':').trim().toIntOrNull() ?: -1
        }
        if (length in 0..maxFrame) {
            val buf = ByteArray(length)
            var off = 0
            while (off < length) {
                val n = pushback.read(buf, off, length - off)
                if (n < 0) return null
                off += n
            }
            return buf
        }
        return readUntilDelimiter()
    }

    /** Body without Content-Length: bytes up to "\r\n--boundary" (the delimiter is pushed back for the next call). */
    private fun readUntilDelimiter(): ByteArray? {
        val out = ByteArrayOutputStream(64 * 1024)
        val marker = "\r\n$delimiter".encodeToByteArray()
        var matched = 0
        while (true) {
            val b = pushback.read()
            if (b < 0) return if (out.size() > 0) out.toByteArray() else null
            if (b.toByte() == marker[matched]) {
                matched++
                if (matched == marker.size) {
                    pending = delimiter + readLine().orEmpty() // rest of the boundary line ("" or "--")
                    return out.toByteArray()
                }
            } else {
                if (matched > 0) {
                    out.write(marker, 0, matched)
                    matched = 0
                    if (b.toByte() == marker[0]) { matched = 1; continue }
                }
                out.write(b)
            }
            if (out.size() > maxFrame) return null
        }
    }

    /** A boundary line already consumed by [readUntilDelimiter]. */
    private var pending: String? = null

    /** One line without CR/LF; null at end of stream. */
    private fun readLine(): String? {
        pending?.let { pending = null; return it }
        val sb = StringBuilder()
        while (true) {
            val b = pushback.read()
            if (b < 0) return if (sb.isEmpty()) null else sb.toString()
            if (b == '\n'.code) return sb.toString()
            if (b == '\r'.code) {
                val n = pushback.read()
                if (n != '\n'.code && n >= 0) pushback.unread(n)
                return sb.toString()
            }
            sb.append(b.toChar())
            if (sb.length > 8192) return sb.toString()
        }
    }
}
