// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import dev.orbit.app.data.SettingsData
import dev.orbit.shared.Actions
import dev.orbit.shared.AgentItem
import dev.orbit.shared.Device
import dev.orbit.shared.Format
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.sin

/**
 * What the glance home (GlanceScreen) shows, as plain functions so the choices are testable: the status line, the
 * hero PC and its big buttons, the devices list, the player cards and what needs the user. Every input is data Home
 * already has (HomeData, the agent inbox); nothing here asks a PC for more.
 */
object HomeGlance {
    /** Pseudo-action of the hero card: send this phone's clipboard (the Shortcut / device screen action, to all PCs). */
    const val CLIPBOARD = "clipboard"

    /** A battery at or under this (and not charging) is worth a line under "Needs you". */
    const val LOW_BATTERY = 15

    enum class Tone { Good, Warn, Quiet }

    class Status(val text: String, val tone: Tone)

    /** One card under "Needs you", newest kind of trouble first. [key] is stable for the list. */
    sealed interface Attention {
        val key: String

        /** Agents on the PCs asked something; [first] runs out first. */
        class Questions(val count: Int, val first: AgentItem) : Attention { override val key = "questions" }

        /** A delayed shutdown / restart / sleep runs on [device] soon (Cancel). */
        class Pending(val device: Device) : Attention { override val key = "pending:" + device.id }

        /** An accessory dropped off this phone while the user moved on (With me). */
        class LeftBehind(val device: Device) : Attention { override val key = "left:" + device.id }

        class LowBattery(val device: Device, val level: Int) : Attention { override val key = "battery:" + device.id }
    }

    /** Morning until noon, afternoon until six, evening after (a 2 a.m. "Good night" reads like a goodbye). */
    fun greeting(hour: Int): String = when (hour) {
        in 5..11 -> "Good morning"
        in 12..17 -> "Good afternoon"
        else -> "Good evening"
    }

    /**
     * The one line under the greeting. Accessories don't count (earbuds in their case are not "offline" news), nor
     * does this phone (it is always here).
     */
    fun status(visible: List<Device>, selfId: String, noPcs: Boolean, loading: Boolean): Status {
        if (noPcs) return Status("Pair a PC to get started", Tone.Quiet)
        if (loading) return Status("Checking your devices…", Tone.Quiet)
        val others = visible.filter { !it.hidden && !it.isAccessory && it.id != selfId }
        if (others.isEmpty()) return Status("No other devices yet", Tone.Quiet)
        val offline = others.filter { !it.online }
        return when {
            offline.isEmpty() && others.size == 1 -> Status("${others[0].name} is connected", Tone.Good)
            offline.isEmpty() -> Status("All ${others.size} devices connected", Tone.Good)
            offline.size == others.size && others.size > 1 -> Status("None of your devices answer", Tone.Warn)
            offline.size == 1 -> Status("${offline[0].name} is offline", Tone.Warn)
            offline.size == 2 -> Status("${offline[0].name} and ${offline[1].name} are offline", Tone.Warn)
            else -> Status("${offline.size} devices are offline", Tone.Warn)
        }
    }

    /** The PC the hero card is about: the first online one (list order is the user's), else the first PC. */
    fun hero(visible: List<Device>): Device? {
        val pcs = visible.filter { it.agent && !it.hidden && !it.isAccessory }
        return pcs.firstOrNull { it.online } ?: pcs.firstOrNull()
    }

    /**
     * The hero's big buttons, at most 4: offline → Wake (if it can); online → what people use most on a PC that it
     * can run now (lock, sleep, screen off, remote screen, ring), with Send clipboard last when it takes files/text.
     */
    fun heroActions(d: Device): List<String> {
        if (!d.online) return listOfNotNull(Actions.WAKE.takeIf { d.canWake })
        val clip = CLIPBOARD.takeIf { DeviceUi.hasCap(d, Caps.SEND) }
        val power = listOf(Actions.LOCK, Actions.SLEEP, Actions.SCREEN_OFF, Actions.SCREEN, Actions.RING).filter { DeviceUi.canRun(d, it) }
        return power.take(if (clip != null) 3 else 4) + listOfNotNull(clip)
    }

    /** Every visible device but the hero, in the user's order (the hero already has its card). */
    fun others(visible: List<Device>, heroId: String?): List<Device> = visible.filter { !it.hidden && it.id != heroId }

    /** Player cards: whatever plays now (at most two), else the one paused session so it can be resumed. */
    fun nowPlaying(players: List<Device>): List<Device> =
        players.filter { it.media?.playing == true }.take(2).ifEmpty { players.take(1) }

    /** An accessory of this phone that dropped off while the left-behind alert is on for it (same rule as the tiles). */
    fun isLeftBehind(d: Device, selfId: String, settings: SettingsData?): Boolean {
        val own = d.parentId != null && d.parentId == selfId
        if (!own || settings == null) return false
        val accId = d.id.removePrefix("acc:")
        val memo = settings.memos[accId]
        // ---- Smart triggers (PROTOCOL 26) ---- leftBehindActive: also the master switch
        return settings.leftBehindActive(accId, d.kind) &&
        // ---- end Smart triggers ----
            memo?.disconnectedAt != null && !memo.muted && d.connected != true
    }

    /**
     * What needs the user, most pressing first: agent questions, a power action about to run, an accessory left
     * behind, a low battery elsewhere (this phone's own battery is in the status bar already). Empty = no section.
     */
    fun attention(visible: List<Device>, selfId: String, waiting: List<AgentItem>, leftBehind: Set<String>): List<Attention> {
        val shown = visible.filter { !it.hidden }
        val out = mutableListOf<Attention>()
        waiting.firstOrNull()?.let { out += Attention.Questions(waiting.size, it) }
        shown.filter { d -> d.online && d.pending?.action?.isNotBlank() == true }.forEach { out += Attention.Pending(it) }
        shown.filter { it.id in leftBehind }.forEach { out += Attention.LeftBehind(it) }
        shown.forEach { d -> lowBattery(d, selfId, leftBehind)?.let { out += Attention.LowBattery(d, it) } }
        return out
    }

    /** [d]'s battery level when it is low enough to mention, else null (not this phone, not charging, not left behind). */
    fun lowBattery(d: Device, selfId: String, leftBehind: Set<String>): Int? {
        val b = d.battery ?: return null
        val here = d.online && d.connected != false
        return b.level.takeIf { d.id != selfId && here && !b.charging && it in 1..LOW_BATTERY && d.id !in leftBehind }
    }

    // ---- Home styles (Settings → Appearance → Home style): the Minimal and Ring top views ----

    /** Most devices a top view draws; past it the rest share one "+N" that scrolls to the full list below. */
    const val TOP_MAX = 10

    /** Past this font scale the ring's labels and centre don't fit: the Ring style draws the Minimal layout instead. */
    const val RING_MAX_FONT_SCALE = 1.5f

    /** Narrower than this (dp, split screen, small phones) the ring falls back to the Minimal layout too. */
    const val RING_MIN_WIDTH = 320f

    const val BUBBLE_MIN = 52f
    const val BUBBLE_MAX = 76f
    const val CENTRE_MIN = 96f
    const val CENTRE_MAX = 152f

    /**
     * The devices a top view shows: everything visible but this phone (its battery is in the status bar already),
     * accessories after the rest, the user's order kept within each group.
     */
    fun topDevices(visible: List<Device>, selfId: String): List<Device> =
        visible.filter { !it.hidden && it.id != selfId }.sortedBy { if (it.isAccessory) 1 else 0 }

    /**
     * The top views' summary. [count] / [online] follow [status]'s rule (no accessories, not this phone); accessories
     * get their own count in [detail]. [centre] is the ring's middle line.
     */
    class Summary(val count: Int, val online: Int, val accessories: Int, val headline: String, val detail: String, val centre: String)

    fun summary(visible: List<Device>, selfId: String, noPcs: Boolean, loading: Boolean): Summary {
        val top = topDevices(visible, selfId)
        val main = top.filter { !it.isAccessory }
        val online = main.count { it.online }
        val acc = top.size - main.size
        val accText = when (acc) { 0 -> null; 1 -> "1 accessory"; else -> "$acc accessories" }
        if (main.isEmpty()) {
            val text = status(visible, selfId, noPcs, loading).text
            return Summary(0, 0, acc, "No devices", listOfNotNull(text, accText).joinToString(" · "), text)
        }
        val onlineText = when {
            online == main.size && main.size > 1 -> "All online"
            online == 0 && main.size > 1 -> "All offline"
            main.size == 1 -> if (online == 1) "Online" else "Offline"
            else -> "$online online"
        }
        return Summary(
            main.size, online, acc, if (main.size == 1) "1 device" else "${main.size} devices",
            listOfNotNull(onlineText, accText).joinToString(" · "), "$online of ${main.size} online",
        )
    }

    /** [shown] devices, then one "+[more]" bubble when there are more than [max] ([slots] counts it). */
    class Overflow(val shown: Int, val more: Int) {
        val slots: Int get() = shown + if (more > 0) 1 else 0
    }

    fun overflow(n: Int, max: Int = TOP_MAX): Overflow = if (n <= max) Overflow(n, 0) else Overflow(max - 1, n - (max - 1))

    /** Unit offsets (x right, y down) of [slots] points evenly on a circle: the first at 12 o'clock, then clockwise. */
    fun ringPoints(slots: Int): List<Pair<Float, Float>> = List(slots) { i ->
        val a = -PI / 2 + 2 * PI * i / slots
        cos(a).toFloat() to sin(a).toFloat()
    }

    /**
     * Ring sizes in dp: [bubble] diameter, [radius] of the circle the bubble centres sit on, [centre] circle diameter.
     * [fits] = neighbours don't touch even at the smallest bubble and the centre has room for its text.
     */
    class RingGeometry(val bubble: Float, val radius: Float, val centre: Float, val fits: Boolean)

    /**
     * Lays [slots] bubbles (each a bubble over a [label]-dp name) on a circle in a [size]-dp square. Bubbles shrink as
     * slots grow so neighbours keep a gap: the chord between two centres must hold one bubble plus its label.
     */
    fun ringGeometry(size: Float, slots: Int, label: Float): RingGeometry {
        fun chord(radius: Float) = if (slots <= 1) Float.MAX_VALUE else 2 * radius * sin(PI / slots).toFloat()
        var bubble = BUBBLE_MAX
        var room = Float.MAX_VALUE
        // Bubble size and radius depend on each other; a few rounds settle it.
        repeat(4) {
            room = chord((size - bubble - label) / 2) - label - 4f
            bubble = room.coerceIn(BUBBLE_MIN, BUBBLE_MAX)
        }
        val radius = (size - bubble - label) / 2
        val centre = (2 * radius - bubble - label - 12f).coerceAtMost(CENTRE_MAX)
        return RingGeometry(bubble, radius, centre, fits = room >= BUBBLE_MIN && centre >= CENTRE_MIN)
    }

    /** Whether the ring fits the space ([width] × [height] dp) at this font scale; false = draw the Minimal layout. */
    fun ringFits(width: Float, height: Float, fontScale: Float, slots: Int): Boolean =
        fontScale <= RING_MAX_FONT_SCALE && width >= RING_MIN_WIDTH && ringGeometry(minOf(width - 32f, height), slots, ringLabel(fontScale)).fits

    /** Height (dp) of the name under a ring bubble at this font scale. */
    fun ringLabel(fontScale: Float): Float = 18f * fontScale

    /** What's on one device for its ring badge: [count] items and [labels] for TalkBack ("1 agent question", …). */
    class Badge(val count: Int, val labels: List<String>)

    /**
     * Per-device version of [attention]: open agent questions from [d], a power action about to run, left behind,
     * low battery. Same rules, so the badges and "Needs you" never disagree.
     */
    fun badge(d: Device, selfId: String, waiting: List<AgentItem>, leftBehind: Set<String>): Badge {
        val labels = mutableListOf<String>()
        var n = 0
        val questions = waiting.count { it.pcId == d.id }
        if (questions > 0) {
            n += questions
            labels += if (questions == 1) "1 agent question" else "$questions agent questions"
        }
        d.pending?.takeIf { d.online && it.action.isNotBlank() }?.let { n++; labels += Actions.pendingVerb(it.action) }
        if (d.id in leftBehind) { n++; labels += "Left behind" }
        lowBattery(d, selfId, leftBehind)?.let { n++; labels += "Low battery" }
        return Badge(n, labels)
    }

    /** Charging counts only while the device is here: a stale "charging" from an offline device would be a lie. */
    fun charging(d: Device): Boolean = d.battery?.charging == true && ringModel(d).online

    /** TalkBack line of a Minimal chip / ring bubble: name, online, battery, "Charging". */
    fun deviceDescription(d: Device): String {
        val battery = Format.batteryLabel(d).let { if (it == "AC") "plugged in" else it.replace("%", " percent") }
        return listOf(d.name, if (ringModel(d).online) "online" else "offline", battery, if (charging(d)) "Charging" else "")
            .filter { it.isNotBlank() }.joinToString(", ")
    }
}
