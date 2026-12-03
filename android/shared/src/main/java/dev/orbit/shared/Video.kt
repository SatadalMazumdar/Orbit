// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.serialization.Serializable
import java.io.IOException
import java.util.Base64

// Video stream, one window, control events (PROTOCOL 20.6): the `application/x-orbit-video` record parser, its JSON
// records, the window list, quality presets and the input / ack sender policy. Pure: covered by VideoTest.

/** What a config record says is shared. [area]: "full" | "work". [window] "" = a whole monitor. */
@Serializable
data class VideoTarget(val monitor: Int = 0, val window: String = "", val title: String = "", val area: String = "full")

/** Type 1 record: the picture's size and encoder; a key frame follows. Numbers are lenient (Double). */
@Serializable
data class VideoConfig(
    val codec: String = "avc1.640028",
    val w: Int = 0,
    val h: Int = 0,
    val fps: Double? = null,
    val kbps: Double? = null,
    val encoder: String = "",
    val hw: Boolean = false,
    val target: VideoTarget? = null,
    val color: String = "",
)

/**
 * Type 3 record: the PC's pointer, x/y 0..1 of the picture. [shape] = a CSS cursor keyword, or "image" with [png]
 * (a data URL, sent once per shape) and its hotspot [hx]/[hy] in the PNG's pixels.
 */
@Serializable
data class VideoCursor(
    val x: Double = 0.0,
    val y: Double = 0.0,
    val on: Boolean = true,
    val shape: String = "default",
    val png: String? = null,
    val hx: Double = 0.0,
    val hy: Double = 0.0,
) {
    /** This record cleaned up, keeping [prev]'s image when an image pointer comes back without its PNG. */
    fun merge(prev: VideoCursor?): VideoCursor {
        val keep = shape == "image" && png.isNullOrEmpty() && prev?.shape == "image"
        return copy(
            x = x.coerceIn(0.0, 1.0).takeUnless { it.isNaN() } ?: 0.0,
            y = y.coerceIn(0.0, 1.0).takeUnless { it.isNaN() } ?: 0.0,
            png = if (keep) prev?.png else png?.takeIf { Video.isPngDataUrl(it) },
            hx = if (keep) prev!!.hx else hx.coerceIn(0.0, 255.0),
            hy = if (keep) prev!!.hy else hy.coerceIn(0.0, 255.0),
        )
    }
}

/** Type 4 record (every second): what the PC sends, and [lat] = capture → our ack in ms; or a title / closed note. */
@Serializable
data class VideoInfo(
    val fps: Double? = null,
    val changes: Double? = null,
    val kbps: Double? = null,
    val target: Double? = null,
    val lat: Double? = null,
    val title: String? = null,
    val closed: Boolean? = null,
    /** Input was refused there lately: the PC is locked, or an admin window is in front of a non-admin Orbit. */
    val blocked: Boolean? = null,
    /**
     * The PC is locked or shows a UAC / secure-desktop prompt and the stream waits for it (sent about every 2 s while
     * waiting); a config and a key frame follow once the desktop is back.
     */
    val locked: Boolean? = null,
)

/** One window the PC can share (`GET /api/screen/windows`). [icon]: a 32 × 32 PNG data URL or "". */
@Serializable
data class ScreenWindow(
    val id: String = "",
    val title: String = "",
    val app: String = "",
    val icon: String = "",
    val w: Int = 0,
    val h: Int = 0,
    val min: Boolean = false,
)

@Serializable
data class ScreenWindows(val windows: List<ScreenWindow> = emptyList())

sealed interface VideoRecord {
    data object KeepAlive : VideoRecord
    data class Config(val config: VideoConfig) : VideoRecord
    data class Cursor(val cursor: VideoCursor) : VideoRecord
    data class Info(val info: VideoInfo) : VideoRecord

    /** One H.264 access unit (Annex B; SPS + PPS in front of key frames): [bytes] from [offset], [size] bytes. */
    class Frame(val key: Boolean, val captureMs: Long, val bytes: ByteArray, val offset: Int) : VideoRecord {
        val size: Int get() = bytes.size - offset
    }
}

/**
 * Parses the video stream (`"OV"` · u8 type · u8 flags · u32 length · payload, big-endian) from chunks of any size:
 * a header or payload split across reads is put together. Unknown record types, short frames, unreadable JSON and
 * configs without a size are skipped; a bad magic or a record over [maxRecord] throws [IOException].
 */
class VideoParser(private val maxRecord: Int = MAX_RECORD, private val onRecord: (VideoRecord) -> Unit) {
    private val head = ByteArray(8)
    private var headLen = 0
    private var type = 0
    private var flags = 0
    private var payload: ByteArray? = null
    private var got = 0

    /** Total bytes fed (for the stats line). */
    var bytes = 0L
        private set

    fun feed(b: ByteArray, off: Int = 0, len: Int = b.size - off) {
        bytes += len
        var i = off
        val end = off + len
        while (i < end) {
            val p = payload
            if (p == null) {
                val n = minOf(8 - headLen, end - i)
                System.arraycopy(b, i, head, headLen, n)
                headLen += n
                i += n
                if (headLen < 8) return
                headLen = 0
                if (head[0] != 'O'.code.toByte() || head[1] != 'V'.code.toByte()) throw IOException("Unexpected screen stream")
                val length = u32(head, 4)
                if (length > maxRecord) throw IOException("Unexpected screen stream")
                type = head[2].toInt() and 0xFF
                flags = head[3].toInt() and 0xFF
                got = 0
                val np = ByteArray(length.toInt())
                if (np.isEmpty()) emit(np) else payload = np
            } else {
                val n = minOf(p.size - got, end - i)
                System.arraycopy(b, i, p, got, n)
                got += n
                i += n
                if (got == p.size) { payload = null; emit(p) }
            }
        }
    }

    private fun emit(p: ByteArray) {
        val rec: VideoRecord = when (type) {
            0 -> VideoRecord.KeepAlive
            2 -> if (p.size >= 4) VideoRecord.Frame(flags and 1 != 0, u32(p, 0), p, 4) else return
            1 -> decodeJsonOrNull<VideoConfig>(p)?.takeIf { it.w > 0 && it.h > 0 }
                ?.let { VideoRecord.Config(if (it.codec.isBlank()) it.copy(codec = "avc1.640028") else it) } ?: return
            3 -> decodeJsonOrNull<VideoCursor>(p)?.let { VideoRecord.Cursor(it) } ?: return
            4 -> decodeJsonOrNull<VideoInfo>(p)?.let { VideoRecord.Info(it) } ?: return
            else -> return
        }
        onRecord(rec)
    }

    companion object {
        const val MAX_RECORD = 64 shl 20

        private fun u32(b: ByteArray, at: Int): Long =
            ((b[at].toLong() and 0xFF) shl 24) or ((b[at + 1].toLong() and 0xFF) shl 16) or
                ((b[at + 2].toLong() and 0xFF) shl 8) or (b[at + 3].toLong() and 0xFF)

        /** One record's bytes (tests, tools). */
        fun record(type: Int, payload: ByteArray, flags: Int = 0): ByteArray {
            val n = payload.size
            return byteArrayOf('O'.code.toByte(), 'V'.code.toByte(), type.toByte(), flags.toByte(),
                (n ushr 24).toByte(), (n ushr 16).toByte(), (n ushr 8).toByte(), n.toByte()) + payload
        }
    }
}

/**
 * H.264 quality (PROTOCOL 20.6 `fps` / `kbps` / `auto` / `scale`). [scale] 0 = chosen from the phone's screen
 * ([Video.autoScale]).
 */
data class VideoPreset(val id: String, val label: String, val fps: Int, val kbps: Int, val auto: Boolean, val scale: Float) {
    /** The `scale` to ask for: fixed, or the phone's long side against the source's ([Video.autoScale]). */
    fun scaleFor(phoneLongPx: Int, sourceLongPx: Int): Float = if (scale > 0f) scale else Video.autoScale(phoneLongPx, sourceLongPx)
}

object Video {
    const val H264 = "h264"
    const val MIME = "application/x-orbit-video"

    /**
     * Auto: adaptive bitrate starting at min(4000, 3000) kbps (the agent's start) up to 4000 × 1.5 = 6000; Data saver:
     * fixed 1 Mbit/s, 15 fps, half size; Sharp: fixed 8 Mbit/s, 30 fps, every pixel (for zooming into small text).
     */
    val PRESETS = listOf(
        VideoPreset("auto", "Auto", 60, 4000, true, 0f),
        VideoPreset("saver", "Data saver", 15, 1000, false, 0.5f),
        VideoPreset("sharp", "Sharp", 30, 8000, false, 1f),
    )

    fun preset(id: String?): VideoPreset = PRESETS.firstOrNull { it.id == id } ?: PRESETS[0]

    /**
     * Stream scale for a phone whose screen's long side is [phoneLongPx] showing a source [sourceLongPx] long: the
     * phone's long side in stream pixels (at least 1280), never more than the source; 0.25–1, two decimals, and 1
     * from 0.9 up (resampling blurs text for a few % of data). A 4K monitor on a 2400 px phone → 0.63; a 1440p
     * monitor → 1. In portrait the picture is only the short side wide, which leaves ~2× of pinch-zoom before
     * pixels show.
     */
    fun autoScale(phoneLongPx: Int, sourceLongPx: Int): Float {
        if (sourceLongPx <= 0) return 1f
        val s = maxOf(1280, phoneLongPx).toFloat() / sourceLongPx
        if (s >= 0.9f) return 1f
        return (Math.round(s * 100f) / 100f).coerceIn(0.25f, 1f)
    }

    /**
     * "Fit to phone": the shared window's frame (physical PC pixels) for a view of [viewW]×[viewH] px at [density]
     * px per dp: 1.5 PC pixels per phone dp. One PC pixel per phone pixel would make 100 %-scaled text ~3× smaller
     * than the phone's own; one per dp gives phone-sized text but windows too narrow for desktop layouts (a portrait
     * phone is ~400 dp); 1.5 gives ~600 px wide in portrait, ~1300 in landscape, text about 2/3 of the phone's size
     * on a 100 % PC and the same size on a 150 % one. Even numbers, at least 320 × 240.
     */
    fun fitSize(viewW: Int, viewH: Int, density: Float): Pair<Int, Int> {
        val d = if (density > 0f) density else 1f
        fun even(v: Float, min: Int) = maxOf(min, (Math.round(v * FIT_PER_DP / d) / 2) * 2)
        return even(viewW.toFloat(), 320) to even(viewH.toFloat(), 240)
    }

    const val FIT_PER_DP = 1.5f

    /** `GET /api/screen/stream?…&fmt=h264` (PROTOCOL 20.6). [window] wins over [monitor] / [area]. */
    fun streamPath(
        session: String, preset: VideoPreset, scale: Float, monitor: Int? = null, window: String? = null,
        area: String? = null, fitW: Int? = null, fitH: Int? = null,
    ): String = buildString {
        append("/api/screen/stream?session=").append(OrbitApi.queryEscape(session)).append("&fmt=h264")
        append("&fps=").append(preset.fps).append("&kbps=").append(preset.kbps).append("&auto=").append(if (preset.auto) 1 else 0)
        append("&scale=").append(scale)
        if (!window.isNullOrEmpty()) {
            append("&window=").append(OrbitApi.queryEscape(window))
            if (fitW != null && fitH != null && fitW > 0 && fitH > 0) append("&fitw=").append(fitW).append("&fith=").append(fitH)
        } else {
            if (monitor != null) append("&monitor=").append(monitor)
            if (area == "work") append("&area=work")
        }
    }

    private val PNG = Regex("^data:image/png;base64,[A-Za-z0-9+/]+={0,2}$")

    /** A PNG data URL under 256 KB (it comes from another machine). */
    fun isPngDataUrl(s: String?): Boolean = s != null && s.length < 262_144 && PNG.matches(s)

    /** The PNG bytes of a data URL, or null. */
    fun pngBytes(dataUrl: String?): ByteArray? = dataUrl?.takeIf { isPngDataUrl(it) }
        ?.let { runCatching { Base64.getDecoder().decode(it.substringAfter(',')) }.getOrNull() }

    private val WINDOW_ID = Regex("^[0-9a-fA-F]{1,16}$")

    /** The windows reply, checked: hex ids only, ≤ 64, titles ≤ 300, app names ≤ 100, icons PNG data URLs. */
    fun windows(reply: ScreenWindows): List<ScreenWindow> = reply.windows.asSequence().filter { WINDOW_ID.matches(it.id) }.take(64)
        .map { it.copy(title = it.title.take(300), app = it.app.take(100), icon = if (isPngDataUrl(it.icon)) it.icon else "", w = maxOf(0, it.w), h = maxOf(0, it.h)) }
        .toList()
}

/** Annex B helpers for the decoder's first configuration. */
object H264 {
    /** NAL units of an Annex B buffer as (start, end) of each unit's payload (after its start code). */
    fun nals(b: ByteArray, off: Int = 0, end: Int = b.size): List<IntRange> {
        val starts = ArrayList<Int>() // payload starts
        val codeStarts = ArrayList<Int>()
        var i = off
        while (i + 2 < end) {
            if (b[i].toInt() == 0 && b[i + 1].toInt() == 0 && b[i + 2].toInt() == 1) {
                codeStarts += if (i > off && b[i - 1].toInt() == 0) i - 1 else i
                starts += i + 3
                i += 3
            } else i++
        }
        return starts.indices.map { k -> starts[k] until (if (k + 1 < starts.size) codeStarts[k + 1] else end) }
    }

    /** SPS (csd-0) and PPS (csd-1) of a key frame, each with a 4-byte start code; null when absent. */
    fun parameterSets(b: ByteArray, off: Int = 0, end: Int = b.size): Pair<ByteArray?, ByteArray?> {
        var sps: ByteArray? = null
        var pps: ByteArray? = null
        for (r in nals(b, off, end)) {
            if (r.isEmpty()) continue
            val unit = byteArrayOf(0, 0, 0, 1) + b.copyOfRange(r.first, r.last + 1)
            when (b[r.first].toInt() and 0x1F) {
                7 -> if (sps == null) sps = unit
                8 -> if (pps == null) pps = unit
            }
        }
        return sps to pps
    }
}

/**
 * Events waiting for `POST /api/screen/input` (PROTOCOL 20.6): input in order ([Screen.coalesce] on take: moves keep
 * the last, rel/scroll add up, text merges, repeated idr/rate/fit/target keep the last) and only the newest ack,
 * which rides at the end of every batch. With [control] off (a view-only session) input is dropped but the control
 * events (ack, idr, rate, target, fit) still go.
 */
class InputQueue(@Volatile var control: Boolean = true, private val max: Int = 200) {
    private val lock = Any()
    private var queue = ArrayList<InputEvent>()
    private var ack: InputEvent? = null

    /** True when something was queued. */
    fun push(vararg events: InputEvent): Boolean = synchronized(lock) {
        var any = false
        for (e in events) {
            when {
                e.t == Screen.ACK -> ack = e
                control || Screen.isControl(e) -> queue += e
                else -> continue
            }
            any = true
        }
        any
    }

    /** The next batch (empty when nothing waits). */
    fun take(): List<InputEvent> = synchronized(lock) {
        val n = minOf(max, queue.size)
        val out = ArrayList<InputEvent>(n + 1)
        out += Screen.coalesce(queue.subList(0, n))
        queue = ArrayList(queue.subList(n, queue.size))
        ack?.let { out += it; ack = null }
        out
    }

    fun clear() = synchronized(lock) { queue.clear(); ack = null }

    val isEmpty: Boolean get() = synchronized(lock) { queue.isEmpty() && ack == null }
}

/**
 * Sends [InputQueue] batches with [post], one request at a time: whatever arrives while one is out waits and is
 * merged into the next. After a batch with input (not only control events) it waits [gapMs], so a dragging finger
 * can't send more than ~1000/[gapMs] requests a second; acks alone never wait. [run] until [close].
 */
class ScreenSender(control: Boolean = true, private val gapMs: Long = 16, private val post: suspend (List<InputEvent>) -> Unit) {
    val queue = InputQueue(control)
    private val wake = Channel<Unit>(Channel.CONFLATED)

    fun send(vararg events: InputEvent) {
        if (queue.push(*events)) wake.trySend(Unit)
    }

    suspend fun run() {
        for (u in wake) {
            while (true) {
                val batch = queue.take()
                if (batch.isEmpty()) break
                post(batch)
                if (gapMs > 0 && batch.any { !Screen.isControl(it) }) delay(gapMs)
            }
        }
    }

    fun close() { wake.close() }
}
