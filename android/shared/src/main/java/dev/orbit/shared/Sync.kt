// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.JsonDecoder
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import java.time.Instant

// Cross-device sync (docs/SYNC.md §3): media sync, Do Not Disturb sync and the flags that switch them, plus the pure
// rules both sides implement identically (ordering, echo suppression, dedupe) and the "other devices' media" picker.

/** `sync_settings`: the two sync flags as one device's user set them at [at] (RFC3339). */
@Serializable
data class SyncSettingsBody(val media: Boolean = false, val dnd: Boolean = false, val at: String = "")

/** `media_sync`: a local, user-initiated play-start on [device] at [at]. */
@Serializable
data class MediaSyncBody(val device: String = "", val app: String? = null, val title: String? = null, val at: String = "")

/** `dnd_sync`: a local, user-initiated Do Not Disturb change on [device] at [at]. */
@Serializable
data class DndSyncBody(val on: Boolean = false, val device: String = "", val at: String = "")

/** `dnd_set` (PC dashboard → one phone, `to` = its id): switch this device's Do Not Disturb, as if the user did. */
@Serializable
data class DndSetBody(val on: Boolean = false)

/**
 * `dnd` on Status / Report / Device (SYNC §4 as built): a flat bool, with `dndSettable` / `dndFollowing` beside it.
 * Lenient on input: an object `{"on":…}` (an interim agent build) reads as its `on`; anything else as false.
 */
object DndFlagSerializer : KSerializer<Boolean> {
    override val descriptor: SerialDescriptor = PrimitiveSerialDescriptor("dev.orbit.shared.DndFlag", PrimitiveKind.BOOLEAN)

    override fun serialize(encoder: Encoder, value: Boolean) = encoder.encodeBoolean(value)

    override fun deserialize(decoder: Decoder): Boolean {
        val json = decoder as? JsonDecoder ?: return decoder.decodeBoolean()
        return when (val e = json.decodeJsonElement()) {
            is JsonPrimitive -> e.booleanOrNull ?: false
            is JsonObject -> (e["on"] as? JsonPrimitive)?.booleanOrNull ?: false
            else -> false
        }
    }
}

object SyncMsgs {
    const val SYNC_SETTINGS = "sync_settings"
    const val MEDIA_SYNC = "media_sync"
    const val DND_SYNC = "dnd_sync"
    /** Not a broadcast: one device's DND switched from a PC dashboard (SYNC §3 "Extra message"). */
    const val DND_SET = "dnd_set"
    val TYPES = setOf(SYNC_SETTINGS, MEDIA_SYNC, DND_SYNC)

    /** A change a device made because of a sync message is never re-broadcast for this long (`appliedFromSync`). */
    const val ECHO_MS = 5_000L
    /** Clock skew tolerance: an `at` further in the future than this is clamped to now. */
    const val SKEW_MS = 2_000L
    /** A play-start counts once the session is still playing this long later (skip / buffering blips aren't starts). */
    const val PLAY_CONFIRM_MS = 1_000L
    /** The other-devices media notification stays this long after everything stopped. */
    const val OTHER_MEDIA_LINGER_MS = 30_000L
    /** Notification action "Snooze 1 h". */
    const val SNOOZE_MS = 60 * 60_000L

    /** RFC3339 with milliseconds (ordering needs better than whole seconds). */
    fun stamp(epochMs: Long): String = Instant.ofEpochMilli(epochMs).toString()

    /** [at] as epoch ms, clamped to [nowMs] when it is more than [SKEW_MS] ahead; null when missing / malformed. */
    fun atMs(at: String?, nowMs: Long): Long? = Times.parse(at)?.toEpochMilli()?.let { if (it > nowMs + SKEW_MS) nowMs else it }

    /** Newest `at` wins: [incomingAt] replaces flags stored at [localAt] only when strictly newer. */
    fun newer(localAt: Long, incomingAt: Long): Boolean = incomingAt > localAt

    /**
     * `media_sync` receive rule: pause this device's media when it plays and started before [incomingAt]. A start time
     * that isn't known ([localStartAt] null: it was already playing when Orbit started watching) counts as earlier.
     */
    fun shouldPause(localPlaying: Boolean, localStartAt: Long?, incomingAt: Long): Boolean =
        localPlaying && (localStartAt == null || localStartAt < incomingAt)

    /** `dnd_sync` ordering: ignored when older than the newest DND change this device has seen (local or received). */
    fun dndApplies(lastChangeAt: Long?, incomingAt: Long): Boolean = lastChangeAt == null || incomingAt >= lastChangeAt

    /** Bodies that make sense: an id-like device, sane lengths. */
    fun valid(b: MediaSyncBody): Boolean = b.device.length in 1..128 && b.at.isNotEmpty() && (b.title?.length ?: 0) <= 300 && (b.app?.length ?: 0) <= 200
    fun valid(b: DndSyncBody): Boolean = b.device.length in 1..128 && b.at.isNotEmpty()
    fun valid(b: SyncSettingsBody): Boolean = b.at.isNotEmpty()
}

/** One device's local playback as the sync sees it: which app session, playing or not. */
data class PlaySnap(val pkg: String?, val playing: Boolean)

object PlayStarts {
    /**
     * A play-start: [cur] plays and [prev] didn't, or another app took over while playing (the user started it there).
     * A track change within the same app while playing is not a start; pauses never are.
     */
    fun isStart(prev: PlaySnap?, cur: PlaySnap?): Boolean {
        if (cur == null || !cur.playing) return false
        if (prev == null || !prev.playing) return true
        return prev.pkg != cur.pkg
    }
}

/** Echo suppression (SYNC §3): remembers per key until when a change is "ours" and must not be broadcast. */
class EchoGuard(private val windowMs: Long = SyncMsgs.ECHO_MS) {
    private val until = HashMap<String, Long>()

    @Synchronized
    fun mark(key: String, nowMs: Long) { until[key] = nowMs + windowMs }

    @Synchronized
    fun active(key: String, nowMs: Long): Boolean {
        val u = until[key] ?: return false
        if (nowMs < u) return true
        until.remove(key)
        return false
    }
}

/** Message-id dedupe (the same Msg may arrive via a PC relay and the phone link): the last [max] ids, oldest dropped. */
class SeenIds(private val max: Int, initial: Collection<String> = emptyList()) {
    private val set = LinkedHashSet<String>()

    init { initial.filter { it.isNotEmpty() }.forEach { add(it) } }

    /** True when [id] is new (and now remembered). */
    @Synchronized
    fun add(id: String): Boolean {
        if (!set.add(id)) return false
        while (set.size > max) set.remove(set.first())
        return true
    }

    @Synchronized
    fun ids(): List<String> = set.toList()
}

/**
 * "Media on other devices" (SYNC §2 for phones): which other device to show. The one that most recently started
 * playing; when nothing plays any more, the last one shown stays (paused) for [lingerMs], then nothing. Feed it each
 * device list ([update]); single-threaded.
 */
class OtherMediaPicker(private val lingerMs: Long = SyncMsgs.OTHER_MEDIA_LINGER_MS) {
    data class Pick(val device: Device, val media: Media)

    private val playingSince = HashMap<String, Long>()
    private var shown: String? = null
    private var idleSince: Long? = null

    /**
     * [devices] = the merged list; [selfId] (and hidden devices) never count. Returns what to show now (null = nothing)
     * and when to ask again for the linger to end (epoch ms, null = no timer needed).
     */
    fun update(devices: List<Device>, selfId: String, nowMs: Long): Pair<Pick?, Long?> {
        val candidates = devices.filter { it.id != selfId && !it.hidden && it.parentId != selfId && it.media != null }
        val byId = candidates.associateBy { it.id }
        val playing = candidates.filter { it.media?.playing == true }
        playingSince.keys.retainAll(playing.map { it.id }.toSet())
        for (d in playing) playingSince.getOrPut(d.id) { nowMs }
        val top = playing.maxWithOrNull(compareBy<Device> { playingSince[it.id] ?: 0L }.thenBy { it.id })
        if (top != null) {
            shown = top.id
            idleSince = null
            return Pick(top, top.media!!) to null
        }
        val last = shown?.let { byId[it] } ?: run { shown = null; idleSince = null; return null to null }
        val since = idleSince ?: nowMs.also { idleSince = it }
        val end = since + lingerMs
        if (nowMs >= end) {
            shown = null
            idleSince = null
            return null to null
        }
        return Pick(last, last.media!!) to end
    }
}
