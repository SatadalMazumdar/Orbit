// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import android.graphics.BitmapFactory
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaCodecList
import android.media.MediaFormat
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import android.os.Process
import android.os.SystemClock
import android.view.Gravity
import android.view.Surface
import android.view.SurfaceHolder
import android.view.SurfaceView
import android.widget.FrameLayout
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathOperation
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import dev.orbit.app.R
import dev.orbit.shared.ApiResult
import dev.orbit.shared.H264
import dev.orbit.shared.ScreenMonitor
import dev.orbit.shared.ScreenWindow
import dev.orbit.shared.Video
import dev.orbit.shared.VideoConfig
import dev.orbit.shared.VideoCursor
import dev.orbit.shared.VideoInfo
import dev.orbit.shared.VideoRecord
import java.nio.ByteBuffer
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import kotlin.math.max

// H.264 viewer pieces (PROTOCOL 20.6): the MediaCodec decoder, the stream's UI state, the SurfaceView it renders
// into, the PC's pointer drawn over it, and the window picker.

/**
 * Decodes the H.264 stream into a [Surface] with [MediaCodec] (async callbacks). Every codec call runs on one
 * high-priority thread, so the network reader only posts records and never waits, and the UI thread is never touched.
 *
 * Latency: low-latency mode (API 30+ and the Qualcomm / Exynos vendor keys), realtime priority, the highest operating
 * rate, SPS/PPS given at configure time, every output buffer rendered the moment it is ready
 * (`releaseOutputBuffer(i, true)`, no timestamps or vsync queueing) and nothing buffered on our side but what waits
 * for a free input buffer. A codec that refuses the extra keys is configured again without them.
 *
 * Recovery: a codec is (re)created from the next key frame (after a size change, a new surface or an error); delta
 * frames before it are dropped and a key frame is asked for ([Events.requestIdr], at most every 2 s). After two errors
 * the software decoder is tried; more than [MAX_FAILURES] errors without a picture in between → [Events.onFatal].
 */
internal class VideoDecoder(private val events: Events) {
    interface Events {
        /** A picture went to the screen (decoder thread). */
        fun onRendered()
        /** Ask the PC for a key frame (decoder thread). */
        fun requestIdr()
        /** H.264 can't be decoded here: fall back (decoder thread). */
        fun onFatal()
    }

    private val thread = HandlerThread("orbit-h264", Process.THREAD_PRIORITY_DISPLAY).apply { start() }
    private val h = Handler(thread.looper)

    // Only touched on [thread].
    private var surface: Surface? = null
    private var codec: MediaCodec? = null
    private var cfg: VideoConfig? = null
    private val free = ArrayDeque<Int>()
    private val pending = ArrayDeque<VideoRecord.Frame>()
    private var needKey = true
    private var failures = 0
    private var software = false
    private var fatal = false
    private var idrAt = 0L
    private var pts = 0L

    /** Sets (or clears) the output surface; returns once the codec no longer uses the old one. */
    fun setSurface(s: Surface?) {
        val done = CountDownLatch(1)
        if (!h.post { try { onSurface(s) } finally { done.countDown() } }) return
        runCatching { done.await(2, TimeUnit.SECONDS) }
    }

    fun config(c: VideoConfig) { h.post { onConfig(c) } }

    fun frame(f: VideoRecord.Frame) { h.post { onFrame(f) } }

    fun release() {
        h.post { releaseCodec(); pending.clear(); surface = null }
        thread.quitSafely()
    }

    private fun onSurface(s: Surface?) {
        releaseCodec()
        surface = s?.takeIf { it.isValid }
        if (surface != null && cfg != null) { idrAt = 0; wantIdr() } // a new surface needs a key frame now
    }

    private fun onConfig(c: VideoConfig) {
        val old = cfg
        if (old == null || old.w != c.w || old.h != c.h) releaseCodec() // a new size: a new codec from its key frame
        cfg = c
    }

    private fun onFrame(f: VideoRecord.Frame) {
        if (fatal || surface == null || cfg == null) return
        if (codec == null || needKey) {
            if (!f.key) { wantIdr(); return }
            if (codec == null && !create(f)) return
            needKey = false
        }
        pending.addLast(f)
        if (pending.size > MAX_PENDING) { // the codec stopped taking input: start over from a key frame
            pending.clear()
            needKey = true
            wantIdr()
            return
        }
        drain()
    }

    private fun create(f: VideoRecord.Frame): Boolean {
        val c = cfg ?: return false
        val s = surface ?: return false
        val (sps, pps) = H264.parameterSets(f.bytes, f.offset)
        for (extras in listOf(true, false)) {
            var mc: MediaCodec? = null
            try {
                mc = newCodec()
                mc.setCallback(callback(), h)
                mc.configure(format(c, sps, pps, extras), s, null, 0)
                mc.setVideoScalingMode(MediaCodec.VIDEO_SCALING_MODE_SCALE_TO_FIT)
                free.clear()
                codec = mc
                mc.start()
                return true
            } catch (_: Exception) { // CodecException / IllegalArgument / IllegalState / IOException (no codec)
                if (codec === mc) codec = null
                runCatching { mc?.release() }
            }
        }
        fail()
        return false
    }

    private fun newCodec(): MediaCodec {
        val name = if (software) softwareDecoder() else null
        return if (name != null) MediaCodec.createByCodecName(name) else MediaCodec.createDecoderByType(MIME)
    }

    private fun format(c: VideoConfig, sps: ByteArray?, pps: ByteArray?, extras: Boolean): MediaFormat =
        MediaFormat.createVideoFormat(MIME, c.w, c.h).apply {
            sps?.let { setByteBuffer("csd-0", ByteBuffer.wrap(it)) }
            pps?.let { setByteBuffer("csd-1", ByteBuffer.wrap(it)) }
            setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, max(c.w * c.h, 512 * 1024)) // key frames of a sharp 4K desktop are big
            if (extras) {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) setInteger(MediaFormat.KEY_LOW_LATENCY, 1)
                setInteger(MediaFormat.KEY_PRIORITY, 0) // realtime
                setInteger(MediaFormat.KEY_OPERATING_RATE, Short.MAX_VALUE.toInt()) // "as fast as you can"
                setInteger("vendor.qti-ext-dec-low-latency.enable", 1)
                setInteger("vendor.qti-ext-dec-picture-order.enable", 1)
                setInteger("vendor.rtc-ext-dec-low-latency.enable", 1)
            }
        }

    private fun callback() = object : MediaCodec.Callback() {
        override fun onInputBufferAvailable(c: MediaCodec, index: Int) {
            if (c !== codec) return
            free.addLast(index)
            drain()
        }

        override fun onOutputBufferAvailable(c: MediaCodec, index: Int, info: MediaCodec.BufferInfo) {
            if (c !== codec) return
            try {
                c.releaseOutputBuffer(index, true) // render now
            } catch (_: IllegalStateException) {
                fail()
                return
            }
            failures = 0
            events.onRendered()
        }

        override fun onError(c: MediaCodec, e: MediaCodec.CodecException) { if (c === codec) fail() }

        override fun onOutputFormatChanged(c: MediaCodec, format: MediaFormat) = Unit
    }

    private fun drain() {
        val c = codec ?: return
        while (free.isNotEmpty() && pending.isNotEmpty()) {
            val f = pending.removeFirst()
            val i = free.removeFirst()
            try {
                val buf = c.getInputBuffer(i)
                if (buf == null || f.size > buf.capacity()) { fail(); return }
                buf.clear()
                buf.put(f.bytes, f.offset, f.size)
                pts += 16_667
                c.queueInputBuffer(i, 0, f.size, pts, 0)
            } catch (_: IllegalStateException) { // includes CodecException
                fail()
                return
            }
        }
    }

    private fun fail() {
        releaseCodec()
        if (++failures > MAX_FAILURES) {
            fatal = true
            events.onFatal()
            return
        }
        if (failures >= 2 && softwareDecoder() != null) software = true
        wantIdr()
    }

    private fun releaseCodec() {
        val c = codec ?: return
        codec = null
        free.clear()
        pending.clear()
        needKey = true
        runCatching { c.stop() }
        runCatching { c.release() }
    }

    private fun wantIdr() {
        val now = SystemClock.elapsedRealtime()
        if (idrAt != 0L && now - idrAt < IDR_EVERY_MS) return
        idrAt = now
        events.requestIdr()
    }

    companion object {
        private const val MIME = MediaFormat.MIMETYPE_VIDEO_AVC
        private const val MAX_PENDING = 30
        const val MAX_FAILURES = 5
        private const val IDR_EVERY_MS = 2000L

        /** The platform's software H.264 decoder (after hardware errors), or null. */
        private val softwareName: String? by lazy {
            runCatching {
                MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos.firstOrNull { info ->
                    !info.isEncoder && info.supportedTypes.any { it.equals(MIME, true) } && isSoftware(info)
                }?.name
            }.getOrNull()
        }

        private fun softwareDecoder(): String? = softwareName

        /** Size limits of the decoder [MediaCodec.createDecoderByType] picks (the first H.264 decoder listed). */
        private val caps: MediaCodecInfo.VideoCapabilities? by lazy {
            runCatching {
                MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos.firstOrNull { info ->
                    !info.isEncoder && info.supportedTypes.any { it.equals(MIME, true) }
                }?.getCapabilitiesForType(MIME)?.videoCapabilities
            }.getOrNull()
        }

        /**
         * The largest stream scale (0.25–1, two decimals) at which a [w]×[h] source still decodes here: many phones'
         * decoders stop at 1080p, so a 4K desktop on "Sharp" would never show.
         */
        fun maxScale(w: Int, h: Int): Float {
            val c = caps ?: return 1f
            if (w <= 0 || h <= 0) return 1f
            fun up(v: Float, a: Int) = ((v.toInt() + a - 1) / a) * a
            var f = 1f
            while (f > 0.25f && !runCatching { c.isSizeSupported(up(w * f, c.widthAlignment), up(h * f, c.heightAlignment)) }.getOrDefault(true)) f -= 0.05f
            return (Math.round(f * 100f) / 100f).coerceIn(0.25f, 1f)
        }

        private fun isSoftware(info: MediaCodecInfo): Boolean =
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) info.isSoftwareOnly
            else info.name.startsWith("OMX.google.") || info.name.startsWith("c2.android.")
    }
}

/** What the H.264 stream told us, for the UI (written on the main thread; counters from any thread). */
@Stable
internal class VideoState {
    var config by mutableStateOf<VideoConfig?>(null)
    var cursor by mutableStateOf<VideoCursor?>(null)
    var info by mutableStateOf<VideoInfo?>(null)
    /** A picture has been rendered since the stream started. */
    var live by mutableStateOf(false)
    /** The shared window ("" = a whole monitor) and its title / app, from the latest config and info. */
    var window by mutableStateOf("")
    var title by mutableStateOf("")
    var app by mutableStateOf("")
    /** The monitor shown (-1 = the session's until a config says). */
    var monitor by mutableIntStateOf(-1)
    /** The `scale` last asked for. */
    var scale by mutableFloatStateOf(1f)
    /** Stats line: rendered fps and received kbps over the last second. */
    var fps by mutableIntStateOf(0)
    var kbps by mutableIntStateOf(0)
    val rendered = AtomicInteger()
    val bytes = AtomicLong()

    /** A new stream: the picture and pointer start over; what is shared and the scale stay (reconnects keep them). */
    fun reset() {
        config = null
        cursor = null
        info = null
        live = false
        fps = 0
        kbps = 0
    }

    /** The source's size in physical pixels, from a config streamed at [scale]. */
    fun source(c: VideoConfig): IntSize = scale.coerceAtLeast(0.1f).let { s -> IntSize((c.w / s).toInt(), (c.h / s).toInt()) }
}

private val main = Handler(Looper.getMainLooper())

internal fun onMain(block: () -> Unit) { main.post(block) }

/**
 * The decoded picture: a [SurfaceView] (composited by the system, no extra copy or frame of delay) laid out at the
 * contain-fit rect [topLeft]/[size] of its box, then scaled by [zoom] around the box's center and moved by [pan] —
 * the same mapping the gesture code uses. The box clips it; `setSecure` keeps the PC's screen out of screenshots.
 */
@Composable
internal fun VideoSurface(decoder: VideoDecoder, topLeft: Offset, size: IntSize, box: IntSize, zoom: Float, pan: Offset) {
    AndroidView(
        factory = { ctx ->
            FrameLayout(ctx).apply {
                clipChildren = true
                addView(SurfaceView(ctx).apply {
                    setSecure(true)
                    holder.addCallback(object : SurfaceHolder.Callback {
                        override fun surfaceCreated(holder: SurfaceHolder) = decoder.setSurface(holder.surface)
                        override fun surfaceChanged(holder: SurfaceHolder, format: Int, width: Int, height: Int) = Unit
                        override fun surfaceDestroyed(holder: SurfaceHolder) = decoder.setSurface(null)
                    })
                }, FrameLayout.LayoutParams(1, 1, Gravity.TOP or Gravity.START))
            }
        },
        update = { frame ->
            val v = frame.getChildAt(0)
            val lp = v.layoutParams as FrameLayout.LayoutParams
            val x = topLeft.x.toInt()
            val y = topLeft.y.toInt()
            if (lp.width != size.width || lp.height != size.height || lp.leftMargin != x || lp.topMargin != y) {
                lp.width = size.width.coerceAtLeast(1)
                lp.height = size.height.coerceAtLeast(1)
                lp.leftMargin = x
                lp.topMargin = y
                v.layoutParams = lp
            }
            v.pivotX = box.width / 2f - x
            v.pivotY = box.height / 2f - y
            v.scaleX = zoom
            v.scaleY = zoom
            v.translationX = pan.x
            v.translationY = pan.y
        },
    )
}

// --- the PC's pointer ---

/** A decoded image pointer (PNG data URL), decoded once per distinct image. */
@Composable
internal fun rememberPointerImage(png: String?): ImageBitmap? = remember(png) {
    Video.pngBytes(png)?.let { b -> BitmapFactory.decodeByteArray(b, 0, b.size)?.asImageBitmap() }
}

/**
 * Draws the PC's pointer at [at] (its hotspot): an arrow, an I-beam, a hand, a crosshair / move cross, resize
 * arrows, a not-allowed sign, or the app's own [image] (hotspot [hx]/[hy] in its pixels). About 22 dp tall.
 */
internal fun DrawScope.drawPointer(shape: String, at: Offset, image: ImageBitmap?, hx: Double, hy: Double) {
    val u = 22.dp.toPx() // pointer height
    val outline = Stroke(1.3.dp.toPx(), join = StrokeJoin.Round)
    val black = Color(0xFF111111)
    when (shape) {
        "image" -> if (image != null) {
            val k = u / 32f // a 32 px pointer → 22 dp
            drawImage(
                image, dstOffset = IntOffset((at.x - hx.toFloat() * k).toInt(), (at.y - hy.toFloat() * k).toInt()),
                dstSize = IntSize((image.width * k).toInt(), (image.height * k).toInt()),
            )
        } else drawArrow(at, u, black, outline)
        "text" -> {
            val half = u * 0.42f
            val serif = u * 0.16f
            for ((c, w) in listOf(Color.White to 3.6.dp.toPx(), black to 1.6.dp.toPx())) {
                drawLine(c, Offset(at.x, at.y - half), Offset(at.x, at.y + half), w, StrokeCap.Round)
                drawLine(c, Offset(at.x - serif, at.y - half), Offset(at.x + serif, at.y - half), w, StrokeCap.Round)
                drawLine(c, Offset(at.x - serif, at.y + half), Offset(at.x + serif, at.y + half), w, StrokeCap.Round)
            }
        }
        "pointer" -> {
            // A hand: the index finger up from the palm, the hotspot at its tip.
            val fw = u * 0.2f
            val finger = Path().apply { addRoundRect(RoundRect(at.x - fw / 2, at.y, at.x + fw / 2, at.y + u * 0.62f, CornerRadius(fw / 2))) }
            val palm = Path().apply {
                addRoundRect(RoundRect(at.x - fw / 2 - u * 0.08f, at.y + u * 0.36f, at.x + u * 0.48f, at.y + u, CornerRadius(u * 0.14f)))
            }
            val hand = Path().apply { op(finger, palm, PathOperation.Union) }
            drawPath(hand, Color.White)
            drawPath(hand, black, style = outline)
            for (i in 1..2) {
                val x = at.x + fw / 2 + i * u * 0.12f
                drawLine(black, Offset(x, at.y + u * 0.42f), Offset(x, at.y + u * 0.58f), 1.dp.toPx(), StrokeCap.Round)
            }
        }
        "crosshair", "move" -> for ((c, w) in listOf(Color.White to 3.6.dp.toPx(), black to 1.6.dp.toPx())) {
            val r = u * 0.4f
            drawLine(c, Offset(at.x - r, at.y), Offset(at.x + r, at.y), w, StrokeCap.Round)
            drawLine(c, Offset(at.x, at.y - r), Offset(at.x, at.y + r), w, StrokeCap.Round)
        }
        "ns-resize", "ew-resize", "nwse-resize", "nesw-resize" -> {
            val deg = when (shape) { "ns-resize" -> 90f; "nwse-resize" -> 45f; "nesw-resize" -> -45f; else -> 0f }
            rotate(deg, at) {
                val r = u * 0.45f
                val a = u * 0.16f
                for ((c, w) in listOf(Color.White to 3.6.dp.toPx(), black to 1.6.dp.toPx())) {
                    drawLine(c, Offset(at.x - r, at.y), Offset(at.x + r, at.y), w, StrokeCap.Round)
                    for (s in listOf(-1f, 1f)) {
                        val tip = Offset(at.x + s * r, at.y)
                        drawLine(c, tip, Offset(tip.x - s * a, at.y - a), w, StrokeCap.Round)
                        drawLine(c, tip, Offset(tip.x - s * a, at.y + a), w, StrokeCap.Round)
                    }
                }
            }
        }
        "not-allowed" -> {
            val r = u * 0.32f
            drawCircle(Color.White, r + 1.dp.toPx(), at, style = Stroke(4.dp.toPx()))
            drawCircle(Color(0xFFDC2626), r, at, style = Stroke(2.dp.toPx()))
            drawLine(Color(0xFFDC2626), Offset(at.x - r * 0.7f, at.y + r * 0.7f), Offset(at.x + r * 0.7f, at.y - r * 0.7f), 2.dp.toPx())
        }
        else -> {
            drawArrow(at, u, black, outline)
            if (shape == "wait" || shape == "progress") {
                val c = at + Offset(u * 0.62f, u * 0.86f)
                drawCircle(Color.White, u * 0.17f, c, style = Stroke(3.2.dp.toPx()))
                drawCircle(black, u * 0.17f, c, style = Stroke(1.4.dp.toPx()))
            }
        }
    }
}

private fun DrawScope.drawArrow(at: Offset, u: Float, black: Color, outline: Stroke) {
    val pts = listOf(0f to 0f, 0f to 0.78f, 0.2f to 0.62f, 0.33f to 0.92f, 0.44f to 0.87f, 0.31f to 0.58f, 0.56f to 0.58f)
    val arrow = Path().apply {
        pts.forEachIndexed { i, (x, y) -> if (i == 0) moveTo(at.x + x * u, at.y + y * u) else lineTo(at.x + x * u, at.y + y * u) }
        close()
    }
    drawPath(arrow, Color.White)
    drawPath(arrow, black, style = outline)
}

// --- window picker ---

/**
 * Bottom sheet: the PC's whole screens and its windows (icon, app, title), newest first. Picking one switches the
 * stream without reconnecting. "Fit to phone" (when a window is shared) resizes it to suit this phone; the PC puts
 * it back when the session ends.
 */
@Composable
internal fun WindowPicker(
    pc: String, note: String?, monitors: List<ScreenMonitor>, shownMonitor: Int, window: String, fit: Boolean,
    load: suspend () -> ApiResult<List<ScreenWindow>>,
    onWindow: (ScreenWindow) -> Unit, onMonitor: (Int) -> Unit, onFit: (Boolean) -> Unit, onDismiss: () -> Unit,
) {
    val c = Orbit.colors
    var list by remember { mutableStateOf<List<ScreenWindow>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) {
        when (val r = load()) {
            is ApiResult.Ok -> list = r.value
            is ApiResult.Err -> error = r.message
        }
    }
    OrbitSheet(onDismiss, toast = null) {
        Column(Modifier.fillMaxWidth().heightIn(max = 560.dp).verticalScroll(rememberScrollState()).padding(bottom = 16.dp)) {
            Text("Show on this phone", Modifier.padding(horizontal = 20.dp, vertical = 8.dp), style = MaterialTheme.typography.titleMedium, color = c.text)
            note?.let { Text(it, Modifier.padding(horizontal = 20.dp).padding(bottom = 8.dp), style = MaterialTheme.typography.bodySmall, color = c.warn) }
            if (window.isNotEmpty()) {
                PickRow(R.drawable.ic_search, "Fit to phone", "Resize the window to suit this screen (put back when you leave)", fit) { onFit(!fit) }
            }
            monitors.ifEmpty { listOf(ScreenMonitor(0, 0, 0, true)) }.forEach { m ->
                val size = if (m.width > 0) "${m.width} × ${m.height}" else ""
                PickRow(R.drawable.ic_pc, "Whole screen ${m.index + 1}" + if (m.primary && monitors.size > 1) " (main)" else "", size,
                    window.isEmpty() && m.index == shownMonitor) { onMonitor(m.index) }
            }
            SectionLabel("Windows on $pc", Modifier.padding(horizontal = 20.dp, vertical = 8.dp))
            val l = list
            when {
                error != null -> Text(error.orEmpty(), Modifier.padding(horizontal = 20.dp), style = MaterialTheme.typography.bodySmall, color = c.muted)
                l == null -> Box(Modifier.fillMaxWidth().padding(16.dp), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(Modifier.size(20.dp), color = c.muted, strokeWidth = 1.5.dp)
                }
                l.isEmpty() -> Text("No windows open", Modifier.padding(horizontal = 20.dp), style = MaterialTheme.typography.bodySmall, color = c.muted)
                else -> l.forEach { w -> WindowRow(w, w.id == window) { onWindow(w) } }
            }
        }
    }
}

@Composable
private fun PickRow(icon: Int, title: String, sub: String, on: Boolean, onClick: () -> Unit) {
    val c = Orbit.colors
    Row(
        Modifier.fillMaxWidth().heightIn(min = 56.dp).clickable(onClick = onClick).padding(horizontal = 20.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(32.dp), contentAlignment = Alignment.Center) { Glyph(icon, c.muted, 20.dp) }
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.bodyMedium, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (sub.isNotEmpty()) Text(sub, style = MaterialTheme.typography.bodySmall, color = c.muted, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        if (on) Glyph(R.drawable.ic_check, c.text, 18.dp)
    }
}

@Composable
private fun WindowRow(w: ScreenWindow, on: Boolean, onClick: () -> Unit) {
    val c = Orbit.colors
    val icon = rememberPointerImage(w.icon.ifEmpty { null })
    Row(
        Modifier.fillMaxWidth().heightIn(min = 56.dp).clickable(onClick = onClick).padding(horizontal = 20.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(32.dp).clip(MaterialTheme.shapes.small).background(c.raised), contentAlignment = Alignment.Center) {
            if (icon != null) Image(icon, null, Modifier.size(24.dp)) else Glyph(R.drawable.ic_laptop, c.muted, 18.dp)
        }
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.Center) {
            Text(w.app.ifEmpty { w.title.ifEmpty { "Window" } }, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium,
                color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val sub = listOfNotNull(w.title.takeIf { it.isNotEmpty() && it != w.app }, "minimised".takeIf { w.min }).joinToString(" · ")
            if (sub.isNotEmpty()) Text(sub, style = MaterialTheme.typography.bodySmall, color = c.muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        if (on) Glyph(R.drawable.ic_check, c.text, 18.dp)
    }
}

/** "58 fps · 3.4 Mbit/s · 38 ms · NVIDIA H.264 Encoder MFT (hw)". */
internal fun statsLine(v: VideoState): String {
    val c = v.config
    val parts = mutableListOf("${v.fps} fps", if (v.kbps >= 1000) "${v.kbps / 100 / 10.0} Mbit/s" else "${v.kbps} kbit/s")
    v.info?.lat?.let { parts += "${it.toInt()} ms" }
    if (c != null) {
        parts += "${c.w}×${c.h}"
        if (c.encoder.isNotEmpty()) parts += c.encoder + if (c.hw) " (hw)" else ""
    }
    return parts.joinToString(" · ")
}
