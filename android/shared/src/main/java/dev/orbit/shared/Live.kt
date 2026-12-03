// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.longOrNull

// v3 live models (docs/V3-API.md sections 1, 2, 4). Parsed leniently by hand: the wire uses RFC3339 strings and a
// nested `error` object, the app wants epoch millis and flat fields.

/** V3-API 2: one state change of an action. [state]: pending | done | failed. [undoUntil]: epoch ms or null. */
data class ActionEvent(
    val actionId: String,
    val device: String,
    val action: String,
    val state: String,
    val message: String?,
    val error: String?,
    val undoUntil: Long?,
) {
    val pending: Boolean get() = state == STATE_PENDING
    val done: Boolean get() = state == STATE_DONE
    val failed: Boolean get() = state == STATE_FAILED

    companion object {
        const val STATE_PENDING = "pending"
        const val STATE_DONE = "done"
        const val STATE_FAILED = "failed"

        fun parse(json: String?): ActionEvent? = LiveJson.obj(json)?.let(::fromJson)

        fun fromJson(o: JsonObject): ActionEvent? {
            val id = o.str("actionId") ?: return null
            return ActionEvent(
                actionId = id,
                device = o.str("device").orEmpty(),
                action = o.str("action").orEmpty(),
                state = o.str("state") ?: STATE_PENDING,
                message = o.str("message"),
                error = o.str("error"),
                undoUntil = Times.parse(o.str("undoUntil"))?.toEpochMilli(),
            )
        }
    }
}

/** V3-API 4 `Call`. [state]: ringing | answering | active | ended. [since]: epoch ms (0 when absent). */
data class CallInfo(
    val phoneId: String,
    val phoneName: String,
    val callId: String,
    val name: String?,
    val number: String?,
    val incoming: Boolean,
    val state: String,
    val since: Long,
) {
    val ringing: Boolean get() = state == STATE_RINGING
    val active: Boolean get() = state == STATE_ACTIVE
    val ended: Boolean get() = state == STATE_ENDED
    /** Best label for the other side: contact name, else number, else "Unknown". */
    val label: String get() = name?.takeIf { it.isNotBlank() } ?: number?.takeIf { it.isNotBlank() } ?: "Unknown"
    /** Stable identity across events: one phone has at most one call surfaced at a time, callId disambiguates. */
    val key: String get() = "$phoneId/$callId"

    companion object {
        const val STATE_RINGING = "ringing"
        const val STATE_ANSWERING = "answering"
        const val STATE_ACTIVE = "active"
        const val STATE_ENDED = "ended"

        fun parse(json: String?): CallInfo? = LiveJson.obj(json)?.let(::fromJson)

        fun fromJson(o: JsonObject): CallInfo? {
            val phoneId = o.str("phoneId") ?: return null
            return CallInfo(
                phoneId = phoneId,
                phoneName = o.str("phoneName").orEmpty(),
                callId = o.str("callId").orEmpty(),
                name = o.str("name"),
                number = o.str("number"),
                incoming = o.bool("incoming") ?: false,
                state = o.str("state") ?: STATE_RINGING,
                since = Times.parse(o.str("since"))?.toEpochMilli() ?: 0L,
            )
        }

        /** `{calls:[Call]}` or a bare array. */
        fun parseList(el: JsonElement?): List<CallInfo> {
            val arr = when (el) {
                is JsonArray -> el
                is JsonObject -> el["calls"] as? JsonArray
                else -> null
            } ?: return emptyList()
            return arr.mapNotNull { (it as? JsonObject)?.let(::fromJson) }
        }
    }
}

/** V3-API 5 `config` subset the phone cares about. Null fields = the server didn't say (keep local). */
data class LiveConfig(
    val labsScreen: Boolean? = null,
    val modules: Map<String, Boolean> = emptyMap(),
) {
    companion object {
        fun fromJson(o: JsonObject?): LiveConfig? {
            o ?: return null
            val labs = o["labs"] as? JsonObject
            val mods = o["modules"] as? JsonObject
            return LiveConfig(
                labsScreen = labs?.bool("screen"),
                modules = mods?.mapNotNull { (k, v) -> (v as? JsonPrimitive)?.booleanOrNull?.let { k to it } }
                    ?.toMap().orEmpty(),
            )
        }
    }
}

internal object LiveJson {
    fun obj(text: String?): JsonObject? =
        if (text.isNullOrBlank()) null else runCatching { OrbitJson.parseToJsonElement(text).jsonObject }.getOrNull()
}

internal fun JsonObject.str(key: String): String? =
    (this[key] as? JsonPrimitive)?.contentOrNull?.takeIf { it.isNotEmpty() }

internal fun JsonObject.bool(key: String): Boolean? = (this[key] as? JsonPrimitive)?.booleanOrNull

internal fun JsonObject.long(key: String): Long? = (this[key] as? JsonPrimitive)?.longOrNull

/** A parsed `GET /api/events` event (V3-API 1). Unknown event types parse to null and are ignored. */
sealed interface LiveMsg {
    /** First event of every connection: a snapshot. Null parts = the agent didn't register that feature. */
    data class Hello(val devices: List<Device>?, val calls: List<CallInfo>?, val config: LiveConfig?) : LiveMsg
    data class DeviceList(val devices: List<Device>) : LiveMsg
    data class Action(val event: ActionEvent) : LiveMsg
    data class Call(val call: CallInfo) : LiveMsg
    data class Calls(val calls: List<CallInfo>) : LiveMsg
    data class Config(val config: LiveConfig) : LiveMsg
    /** Mirrored notification (PROTOCOL 13 FeedItem), raw JSON. */
    data class Notify(val json: String) : LiveMsg

    companion object {
        fun parse(ev: SseEvent): LiveMsg? {
            val o = LiveJson.obj(ev.data) ?: return null
            return when (ev.event) {
                "hello" -> Hello(
                    devices = o["devices"]?.let(::devicesOf),
                    calls = o["calls"]?.let { CallInfo.parseList(it) },
                    config = LiveConfig.fromJson(o["config"] as? JsonObject),
                )
                "devices" -> DeviceList(o["devices"]?.let(::devicesOf).orEmpty())
                "action" -> ActionEvent.fromJson(o)?.let(::Action)
                "call" -> CallInfo.fromJson(o)?.let(::Call)
                "calls" -> Calls(CallInfo.parseList(o))
                "config" -> LiveConfig.fromJson(o)?.let(::Config)
                "notify" -> Notify(ev.data)
                else -> null
            }
        }

        /** Devices of a JSON array; a malformed entry is skipped, not the whole list. */
        fun devicesOf(el: JsonElement): List<Device> = (el as? JsonArray).orEmpty().mapNotNull { d ->
            runCatching { OrbitJson.decodeFromJsonElement(Device.serializer(), d) }.getOrNull()
        }
    }
}

/**
 * Calls on the user's phones as reported by several sources (each PC's event stream, a phone's own `call` Msgs, this
 * phone's call watcher). One entry per phone: the newest report wins, except that a different source can't take the
 * same call back to ringing or revive an ended one (a lagging PC repeating "ringing" after another said "active"), and
 * an `ended` for an older call doesn't end a newer one. `ended` lingers for
 * [endedLingerMs] so UIs can show it, then disappears; entries without news expire (ringing 2 min, else 4 h).
 */
class CallBook(private val endedLingerMs: Long = ENDED_LINGER_MS) {
    private data class Entry(val call: CallInfo, val source: String, val at: Long)

    private val byPhone = LinkedHashMap<String, Entry>()

    /** Returns true when the visible list may have changed. */
    @Synchronized
    fun put(source: String, call: CallInfo, now: Long): Boolean {
        val cur = byPhone[call.phoneId]
        // Another source can't take the same call back to ringing, nor revive it once ended (a lagging report). It may
        // refine it otherwise.
        if (cur != null && cur.source != source && cur.call.callId == call.callId &&
            rank(call.state) < rank(cur.call.state) && (call.ringing || cur.call.ended)) return false
        if (cur != null && call.ended && cur.call.callId != call.callId && !cur.call.ended && call.callId.isNotEmpty()) return false
        byPhone[call.phoneId] = Entry(call, source, now)
        return cur?.call != call
    }

    /** [source]'s full list: its calls are put; phones it reported before but not now are dropped. */
    @Synchronized
    fun replaceFrom(source: String, calls: List<CallInfo>, now: Long): Boolean {
        val ids = calls.mapTo(HashSet()) { it.phoneId }
        var changed = byPhone.entries.removeIf { it.value.source == source && it.key !in ids }
        for (c in calls) changed = put(source, c, now) || changed
        return changed
    }

    /** [source] went away (stream closed): what only it said is forgotten. */
    @Synchronized
    fun dropSource(source: String): Boolean = byPhone.entries.removeIf { it.value.source == source }

    @Synchronized
    fun remove(phoneId: String): Boolean = byPhone.remove(phoneId) != null

    /** Current calls: ringing first, then newest. Prunes expired entries. */
    @Synchronized
    fun list(now: Long): List<CallInfo> {
        byPhone.entries.removeIf { (_, e) ->
            val age = now - e.at
            when {
                e.call.ended -> age > endedLingerMs
                e.call.ringing -> age > RINGING_TTL_MS
                else -> age > ACTIVE_TTL_MS
            }
        }
        return byPhone.values.sortedWith(compareBy<Entry>({ !it.call.ringing }, { -it.at })).map { it.call }
    }

    /** Millis until the next entry expires (for a timer), or null when nothing is pending. */
    @Synchronized
    fun nextExpiry(now: Long): Long? = byPhone.values.minOfOrNull { e ->
        e.at + when {
            e.call.ended -> endedLingerMs
            e.call.ringing -> RINGING_TTL_MS
            else -> ACTIVE_TTL_MS
        } - now
    }?.coerceAtLeast(0)

    companion object {
        const val ENDED_LINGER_MS = 2_500L
        const val RINGING_TTL_MS = 2 * 60_000L
        const val ACTIVE_TTL_MS = 4 * 3600_000L

        fun rank(state: String): Int = when (state) {
            CallInfo.STATE_RINGING -> 0
            CallInfo.STATE_ANSWERING -> 1
            CallInfo.STATE_ACTIVE -> 2
            CallInfo.STATE_ENDED -> 3
            else -> 0
        }

        /** A v2 `call` Msg (PROTOCOL 14: ringing | offhook | idle) as a [CallInfo]. Offhook = active. */
        fun fromMsg(phoneId: String, phoneName: String, b: CallBody, now: Long): CallInfo = CallInfo(
            phoneId = phoneId,
            phoneName = phoneName,
            callId = b.callId,
            name = b.name,
            number = b.number,
            incoming = b.incoming,
            state = when (b.state) {
                Msgs.CALL_RINGING -> CallInfo.STATE_RINGING
                Msgs.CALL_OFFHOOK -> CallInfo.STATE_ACTIVE
                else -> CallInfo.STATE_ENDED
            },
            since = Times.parse(b.time)?.toEpochMilli() ?: now,
        )
    }
}

/** Merging live `devices` lists into the phone's state (V3-API 1; same rules as a refresh, PROTOCOL 8). */
object LiveMerge {
    /**
     * [current] (the phone's merged list) with [replies] (latest device list of every agent, from refreshes or event
     * streams) merged again. This phone, its own accessories and the user's "other devices" stay as they are;
     * [paired] agents (id → name) and [knownPhones] (paired phones, PHONE-LINK 2) nobody listed are kept offline.
     * Returns [current] when it has no self row yet.
     */
    fun devices(
        current: List<Device>,
        selfId: String,
        replies: Collection<Devices.AgentReply>,
        paired: Map<String, String>,
        hidden: Set<String>,
        knownPhones: List<Device> = emptyList(),
    ): List<Device> {
        val self = current.firstOrNull { it.id == selfId } ?: return current
        val own = current.filter { it.parentId == selfId && it.source == "accessory" }
        val extras = current.filter { it.source == "manual" }
        val known = paired.map { (id, name) ->
            current.firstOrNull { it.id == id }?.let { it.copy(online = false) }
                ?: Device(id = id, name = name, kind = Kinds.PC, source = "agent", agent = true)
        } + knownPhones.filter { p -> p.id !in paired }.map { p -> current.firstOrNull { it.id == p.id }?.let { Devices.offline(it) } ?: p }
        return Devices.mergeForPhone(self, own, replies.toList(), known, extras, current, hidden)
    }
}
