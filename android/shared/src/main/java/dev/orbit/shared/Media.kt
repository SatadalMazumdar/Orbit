// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable
import java.time.Instant
import java.util.Base64

/**
 * PROTOCOL 22.1: what a device is playing. [positionMs] is as of [at] (RFC3339); while [state] is playing, clients
 * extrapolate it locally ([MediaControl.position]). [art]: `data:image/jpeg;base64,…`, ≤ 96×96 and ≤ 24 KB.
 */
@Serializable
data class Media(
    val app: String = "",
    val title: String? = null,
    val artist: String? = null,
    val album: String? = null,
    val state: String = MediaControl.STOPPED,
    val positionMs: Long? = null,
    val durationMs: Long? = null,
    val at: String? = null,
    val canPrev: Boolean = false,
    val canNext: Boolean = false,
    val canSeek: Boolean = false,
    val art: String? = null,
    val output: String? = null,
) {
    val playing: Boolean get() = state == MediaControl.PLAYING
    /** "Song · Artist" (or the app name when there is no title). */
    val line: String get() = listOfNotNull(title?.takeIf { it.isNotBlank() }, artist?.takeIf { it.isNotBlank() })
        .joinToString(" · ").ifEmpty { app.ifBlank { "Playing" } }
}

/** `POST /api/media` and `POST /api/devices/{id}/media` (PROTOCOL 22.2); [value] = volume 0..100 (phones). */
@Serializable
data class MediaRequest(val action: String, val positionMs: Long? = null, val value: Int? = null)

/** One `GET /api/audio/outputs` entry (PROTOCOL 22.3). */
@Serializable
data class AudioOutput(val id: String, val name: String = "", val default: Boolean = false)

@Serializable
data class AudioOutputs(val outputs: List<AudioOutput> = emptyList())

/** `PUT /api/audio/output`. */
@Serializable
data class AudioOutputRequest(val id: String)

/** PROTOCOL 22 constants and pure helpers (progress extrapolation, art limits, change detection). */
object MediaControl {
    const val PLAYING = "playing"
    const val PAUSED = "paused"
    const val STOPPED = "stopped"

    const val PLAY_PAUSE = "play_pause"
    const val PLAY = "play"
    const val PAUSE = "pause"
    const val NEXT = "next"
    const val PREVIOUS = "previous"
    const val SEEK = "seek"
    const val STOP = "stop"
    /** Phones only (`media_control`): STREAM_MUSIC to `value` 0..100. */
    const val VOLUME = "volume"
    /** Phones only (`media_control`): post a notification that opens the system output switcher. */
    const val OUTPUT_PICKER = "output_picker"

    val TRANSPORT = setOf(PLAY_PAUSE, PLAY, PAUSE, NEXT, PREVIOUS, SEEK, STOP)

    const val ART_MAX_PX = 96
    const val ART_MAX_BYTES = 24 * 1024
    const val ART_PREFIX = "data:image/jpeg;base64,"
    /** Phones report media changes at most this often. */
    const val REPORT_MIN_MS = 2_000L
    /** A position this far off the extrapolated one counts as a seek (re-reported). */
    const val SEEK_JUMP_MS = 3_000L

    /**
     * Position of [m] at [nowMs] (epoch ms): [Media.positionMs] plus the time since [Media.at] while playing,
     * clamped to 0..duration. Null when the position is unknown.
     */
    fun position(m: Media, nowMs: Long): Long? {
        val base = m.positionMs ?: return null
        val at = Times.parse(m.at)?.toEpochMilli()
        val p = if (m.playing && at != null) base + (nowMs - at).coerceAtLeast(0) else base
        val d = m.durationMs?.takeIf { it > 0 }
        return if (d != null) p.coerceIn(0, d) else p.coerceAtLeast(0)
    }

    /** 0..1 of the track at [nowMs]; null without a position or duration. */
    fun progress(m: Media, nowMs: Long): Float? {
        val d = m.durationMs?.takeIf { it > 0 } ?: return null
        val p = position(m, nowMs) ?: return null
        return (p.toFloat() / d).coerceIn(0f, 1f)
    }

    /** "1:02" / "1:02:03". */
    fun clock(ms: Long): String {
        val s = (ms / 1000).coerceAtLeast(0)
        val h = s / 3600
        return if (h > 0) "%d:%02d:%02d".format(h, s / 60 % 60, s % 60) else "%d:%02d".format(s / 60, s % 60)
    }

    /** Target size of [w]×[h] scaled down (never up) so the longer side is ≤ [max], aspect kept, each side ≥ 1. */
    fun artSize(w: Int, h: Int, max: Int = ART_MAX_PX): Pair<Int, Int> {
        if (w <= 0 || h <= 0) return 0 to 0
        if (w <= max && h <= max) return w to h
        val scale = max.toDouble() / maxOf(w, h)
        return maxOf(1, Math.round(w * scale).toInt()) to maxOf(1, Math.round(h * scale).toInt())
    }

    /** JPEG qualities tried in order until the art fits [ART_MAX_BYTES]. */
    val ART_QUALITIES = listOf(85, 70, 55, 40, 25)

    /**
     * The art as a data URI: [encode] gives the JPEG at a quality; the first that fits [ART_MAX_BYTES] wins. Null when
     * none fits (art is then left out).
     */
    fun artUri(encode: (quality: Int) -> ByteArray?): String? {
        for (q in ART_QUALITIES) {
            val bytes = encode(q) ?: return null
            if (bytes.isNotEmpty() && bytes.size <= ART_MAX_BYTES) return ART_PREFIX + Base64.getEncoder().encodeToString(bytes)
        }
        return null
    }

    /** Decoded JPEG bytes of [art] when it is a JPEG data URI within [ART_MAX_BYTES]; else null (never shown). */
    fun artBytes(art: String?): ByteArray? {
        if (art == null || !art.startsWith(ART_PREFIX)) return null
        val b64 = art.substring(ART_PREFIX.length)
        if (b64.length > (ART_MAX_BYTES + 2) / 3 * 4 + 4) return null
        return runCatching { Base64.getDecoder().decode(b64) }.getOrNull()?.takeIf { it.isNotEmpty() && it.size <= ART_MAX_BYTES }
    }

    /**
     * Whether [cur] must be reported again after [prev] (PROTOCOL 22.1: state, track, output; also controls, art and
     * a seek, i.e. a position more than [SEEK_JUMP_MS] off the extrapolated one). Plain progress is not a change.
     */
    fun changed(prev: Media?, cur: Media?, nowMs: Long): Boolean {
        if (prev == null || cur == null) return prev != cur
        if (prev.copy(positionMs = null, at = null) != cur.copy(positionMs = null, at = null)) return true
        val a = position(prev, nowMs) ?: return cur.positionMs != null
        val b = position(cur, nowMs) ?: return true
        return kotlin.math.abs(a - b) > SEEK_JUMP_MS
    }

    /** [Media.at] for a position sampled at [nowMs]: whole seconds, with the position moved back to match. */
    fun sampledAt(positionMs: Long?, nowMs: Long, playing: Boolean): Pair<Long?, String> {
        val sec = nowMs - Math.floorMod(nowMs, 1000L)
        val p = positionMs?.let { if (playing) (it - (nowMs - sec)).coerceAtLeast(0) else it }
        return p to Times.format(Instant.ofEpochMilli(sec))
    }
}
