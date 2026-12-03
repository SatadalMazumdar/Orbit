// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import dev.orbit.app.R
import dev.orbit.shared.Actions
import dev.orbit.shared.Device
import dev.orbit.shared.Quick

/** V3-API 3 capability ids. */
object Caps {
    const val POWER = "power"
    const val WAKE = "wake"
    const val MEDIA = "media"
    const val VOLUME = "volume"
    const val RING = "ring"
    const val SEND = "send"
    const val REMOTE = "remote"
    const val SCREEN = "screen"
    const val CALLS = "calls"
    const val NOTIFY = "notify"
}

/** What a tile / device screen offers, from `caps` + `primary` (v3) with a v2 fallback on `actions`. */
object DeviceUi {
    private val POWER_ACTIONS = setOf(Actions.LOCK, Actions.SLEEP, Actions.SHUTDOWN, Actions.RESTART, Actions.LOGOFF, Actions.HIBERNATE, Actions.SCREEN_OFF)

    /** Older agents send no `caps`: derive them from the v2 action list. */
    fun hasCap(d: Device, cap: String): Boolean {
        if (d.caps.isNotEmpty()) return cap in d.caps
        return when (cap) {
            Caps.POWER -> d.actions.any { it in POWER_ACTIONS }
            Caps.WAKE -> d.canWake
            Caps.MEDIA -> d.media != null || Actions.PLAY_PAUSE in d.actions
            Caps.VOLUME -> d.volume != null || Actions.VOLUME_SET in d.actions
            Caps.RING -> Actions.RING in d.actions
            Caps.SEND -> !d.isAccessory && (d.agent || d.source == "report")
            Caps.REMOTE, Caps.SCREEN -> Actions.SCREEN in d.actions
            Caps.CALLS -> "call" in d.actions
            else -> false
        }
    }

    /** The tile's one button: the server's `primary` when it can run now, else offline → Wake, playing → Play/Pause, PC → Lock, else Ring. */
    fun primaryAction(d: Device): String? {
        d.primary?.takeIf { it.isNotBlank() && canRun(d, it) }?.let { return it }
        return when {
            !d.online -> Actions.WAKE.takeIf { d.canWake }
            d.media?.playing == true -> Actions.PLAY_PAUSE
            d.agent && Actions.LOCK in d.actions -> Actions.LOCK
            canRun(d, Actions.RING) -> Actions.RING
            d.media != null -> Actions.PLAY_PAUSE
            else -> null
        }
    }

    fun canRun(d: Device, action: String): Boolean = when (action) {
        Actions.WAKE -> d.canWake && !d.online
        Actions.PLAY_PAUSE -> d.online && (d.media != null || Actions.PLAY_PAUSE in d.actions)
        // V3-API 8: ring only where the host says it can play the tone now (`caps` has ring; v2 hosts: `actions`).
        Actions.RING, Actions.RING_STOP -> Quick.canRun(d, action) && hasCap(d, Caps.RING)
        else -> Quick.canRun(d, action)
    }

    /** 4–6 actions around the ring on long-press (radial menu), most useful first. */
    fun radialActions(d: Device): List<String> {
        if (!d.online) return listOfNotNull(Actions.WAKE.takeIf { d.canWake })
        val order = listOf(
            Actions.LOCK, Actions.SLEEP, Actions.SCREEN_OFF, Actions.PLAY_PAUSE, Actions.RING, Actions.SHUTDOWN, Actions.RESTART,
        )
        return order.filter { canRun(d, it) }.take(6)
    }

    /** Label shown on a button for [action] (state-aware for play/pause). */
    fun label(d: Device, action: String): String = when (action) {
        Actions.PLAY_PAUSE -> if (d.media?.playing == true) "Pause" else "Play"
        Actions.SCREEN_OFF -> "Screen off"
        else -> Actions.info(action, d.customActions).label
    }

    fun icon(d: Device, action: String): Int = when (action) {
        Actions.PLAY_PAUSE -> if (d.media?.playing == true) R.drawable.ic_pause else R.drawable.ic_play
        else -> Actions.info(action, d.customActions).iconRes
    }

    /** Accessories follow their host in [Devices.sorted]; Home shows everything visible except hidden. */
    fun tiles(visible: List<Device>): List<Device> = visible
}
