// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

/**
 * Orbit 3 modules (docs/REDESIGN.md §3, V3-API 5): optional features that are off until the user turns them on, and
 * only then ask for their permissions. Core features (devices, power, media, ring/find, send) are always on.
 */
object Modules {
    /** Calls (+ SMS reply): this phone's calls and texts shared with the user's PCs and other phones. */
    const val CALLS = "calls"
    /** Notification mirror: this phone's notifications shown on the user's other devices. */
    const val NOTIFICATIONS = "notifications"
    /** Remote: trackpad + keyboard for a PC (screen view only with labs.screen). */
    const val REMOTE = "remote"

    val ALL: List<String> = listOf(CALLS, NOTIFICATIONS, REMOTE)

    /** Fresh install: calls and notifications off, remote on (it needs no permission on the phone). */
    val DEFAULTS: Map<String, Boolean> = mapOf(CALLS to false, NOTIFICATIONS to false, REMOTE to true)

    /**
     * What a v2 install had set up, read once on the first v3 start. [paired]: at least one PC paired (a fresh install
     * has none, so it gets [DEFAULTS]). [shareTelephony] / [sendNotifications]: the v2 switches (default on in v2, so
     * on their own they don't count). [telephonyGranted]: the phone permissions were granted (calls were set up).
     * [listenerEnabled]: notification access was given to Orbit.
     */
    data class Legacy(
        val paired: Boolean,
        val shareTelephony: Boolean,
        val telephonyGranted: Boolean,
        val sendNotifications: Boolean,
        val listenerEnabled: Boolean,
    )

    /** One-time migration: a module the user had actually set up in v2 turns on; everything else gets the default. */
    fun migrate(legacy: Legacy?): Map<String, Boolean> {
        if (legacy == null || !legacy.paired) return DEFAULTS
        return DEFAULTS + mapOf(
            CALLS to (legacy.shareTelephony && legacy.telephonyGranted),
            NOTIFICATIONS to (legacy.sendNotifications && legacy.listenerEnabled),
        )
    }

    /** Stored per-module flags (missing = default) → the set of modules that are on. Unknown ids are ignored. */
    fun enabled(stored: Map<String, Boolean>): Set<String> =
        ALL.filterTo(LinkedHashSet()) { stored[it] ?: DEFAULTS[it] ?: false }
}

/**
 * Features parked in Orbit 3 (docs/REDESIGN.md §3/§9): the code stays and compiles, nothing starts or surfaces it.
 * Flip a constant to bring one back for testing.
 */
object Parked {
    /** Bluetooth RFCOMM *data* transport (PROTOCOL 20.2). */
    const val BT_DATA_TRANSPORT = false
    /** "Unplug <device> at N %" charge-limit reminders (PROTOCOL 16). */
    const val CHARGE_LIMIT = false
    /** Windows power-saver plan switching from the phone (PROTOCOL 18). */
    const val POWER_SAVER = false
    /** Pushing the call log ("recents") after every call (PROTOCOL 17); contact lookup for dialing stays. */
    const val RECENTS_PUSH = false
}
