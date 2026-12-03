// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable
import kotlin.math.pow

/** How often (and how recently) one action ran on one device; [lastAt] epoch ms. */
@Serializable
data class UsageStat(val count: Int = 0, val lastAt: Long = 0)

/**
 * v2 UX usage learning: every action the user runs is counted per device ("deviceId|action"); device cards show their
 * 3 best actions (pins first, then a recency-weighted count, then sensible defaults) and the "main PC" of the Quick
 * defaults and shortcuts is the PC used most.
 */
object Usage {
    const val MAX_ENTRIES = 300
    const val INLINE = 3
    /** A use counts half after two weeks, a quarter after four. */
    const val HALF_LIFE_MS = 14L * 24 * 3600 * 1000

    fun key(deviceId: String, action: String) = "$deviceId|$action"
    fun deviceOf(key: String) = key.substringBeforeLast('|')
    fun actionOf(key: String) = key.substringAfterLast('|')

    fun score(s: UsageStat?, now: Long): Double {
        if (s == null || s.count <= 0) return 0.0
        val age = (now - s.lastAt).coerceAtLeast(0)
        return s.count * 0.5.pow(age.toDouble() / HALF_LIFE_MS)
    }

    /** [stats] with one more use of [key]; beyond [MAX_ENTRIES] the lowest-scoring other entries are dropped. */
    fun record(stats: Map<String, UsageStat>, key: String, now: Long): Map<String, UsageStat> {
        val used = UsageStat((stats[key]?.count ?: 0) + 1, now)
        val next = stats + (key to used)
        if (next.size <= MAX_ENTRIES) return next
        return (stats - key).entries.sortedByDescending { score(it.value, now) }.take(MAX_ENTRIES - 1)
            .associate { it.key to it.value } + (key to used)
    }

    /** Fallback order of inline actions when nothing was used yet. */
    fun defaultsFor(d: Device): List<String> = when {
        d.agent -> listOf(Actions.LOCK, Actions.SLEEP, Actions.RING, Actions.SCREEN_OFF, Actions.PLAY_PAUSE, Actions.WAKE)
        else -> listOf(Actions.RING)
    }

    /**
     * The [n] actions shown inline on [d]'s card: [pinned] first (in order), then by usage score, then
     * [defaultsFor]; only ids in [available] (in its order as the last tie-break). Destructive actions appear only
     * when pinned or used.
     */
    fun topActions(
        d: Device, available: List<String>, stats: Map<String, UsageStat>, pinned: List<String>, now: Long, n: Int = INLINE,
    ): List<String> {
        val avail = available.toSet()
        val used = available.map { it to score(stats[key(d.id, it)], now) }.filter { it.second > 0 }
            .sortedByDescending { it.second }.map { it.first }
        val defaults = defaultsFor(d).filter { it in avail }
        val rest = available.filter { !Actions.isDestructive(it) }
        return (pinned.filter { it in avail } + used + defaults + rest).distinct().take(n)
    }

    /** Usage score of everything run on [deviceId]. */
    fun deviceScore(deviceId: String, stats: Map<String, UsageStat>, now: Long): Double =
        stats.entries.filter { deviceOf(it.key) == deviceId }.sumOf { score(it.value, now) }

    /**
     * The PC "Ring PC" / "Lock PC" mean: the most-used agent, ties broken by online first, then [agentOrder]
     * (pairing order). Null without agents.
     */
    fun mainPc(devices: List<Device>, stats: Map<String, UsageStat>, agentOrder: List<String>, now: Long): String? {
        val pcs = devices.filter { it.agent && !it.isAccessory && !it.hidden }
        if (pcs.isEmpty()) return null
        fun order(id: String) = agentOrder.indexOf(id).let { if (it < 0) Int.MAX_VALUE else it }
        return pcs.sortedWith(
            compareByDescending<Device> { deviceScore(it.id, stats, now) }.thenBy { !it.online }.thenBy { order(it.id) },
        ).first().id
    }
}
