// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable

// Smart triggers (PROTOCOL 26): what the phone tells its PCs so their rules can fire — home / away from the Wi-Fi
// network only (never a location), accessory connects / disconnects — and the PCs' switch for left-behind alerts.

/** `home_state` phone → "*": [since] = RFC 3339 UTC time the phone decided that state (kept when re-sent). */
@Serializable
data class HomeStateBody(val home: Boolean, val since: String)

/**
 * `accessory_state` phone → "*": [id] / [name] / [kind] as in the phone's `Report.accessories`; [at] RFC 3339 UTC.
 */
@Serializable
data class AccessoryStateBody(val id: String, val name: String, val kind: String, val connected: Boolean, val at: String)

/** `left_behind_alerts` PC → phone: the phone's master switch for left-behind alerts. */
@Serializable
data class LeftBehindAlertsBody(val on: Boolean)

/**
 * A Wi-Fi network identified without its name (Android only reveals the SSID with the location permission): the
 * IPv4 prefix of the phone's address on it ("192.168.1.0/24"), the default gateway and, when Android reports it
 * (API 30+), the DHCP server.
 */
@Serializable
data class WifiPrint(val prefix: String, val gateway: String, val dhcp: String? = null) {
    /** Stable key: "192.168.1.0/24 gw 192.168.1.1 dhcp 192.168.1.1". */
    val key: String get() = listOfNotNull(prefix, "gw $gateway", dhcp?.let { "dhcp $it" }).joinToString(" ")

    /** Same prefix and gateway; the DHCP server must agree only when both sides know it. */
    fun matches(o: WifiPrint): Boolean = prefix == o.prefix && gateway == o.gateway && (dhcp == null || o.dhcp == null || dhcp == o.dhcp)

    companion object {
        /**
         * From the phone's IPv4 [address] with [prefixLength] on the network, its default [gateway] and [dhcp]
         * server. Null without an IPv4 address or gateway (such a network is never "home").
         */
        fun of(address: String?, prefixLength: Int, gateway: String?, dhcp: String?): WifiPrint? {
            val ip = address?.let { ipv4(it) } ?: return null
            val gw = gateway?.takeIf { ipv4(it) != null } ?: return null
            if (prefixLength !in 1..32) return null
            val mask = if (prefixLength == 32) -1 else (-1 shl (32 - prefixLength))
            val net = ip and mask
            val prefix = "${(net ushr 24) and 255}.${(net ushr 16) and 255}.${(net ushr 8) and 255}.${net and 255}/$prefixLength"
            return WifiPrint(prefix, gw, dhcp?.takeIf { ipv4(it) != null })
        }

        private fun ipv4(s: String): Int? {
            val parts = s.split('.')
            if (parts.size != 4) return null
            var v = 0
            for (p in parts) {
                val n = p.toIntOrNull()?.takeIf { it in 0..255 && p.length in 1..3 } ?: return null
                v = (v shl 8) or n
            }
            return v
        }
    }
}

/** A "home Wi-Fi" entry: its fingerprint and a label (the SSID when readable, else "Wi-Fi 192.168.1.0/24"). */
@Serializable
data class HomeWifi(val print: WifiPrint, val label: String, val auto: Boolean = false, val addedAt: Long = 0)

/** Home Wi-Fi entries plus networks the user removed after they were learnt automatically (never learnt again). */
@Serializable
data class HomeWifiSet(val entries: List<HomeWifi> = emptyList(), val ignored: List<WifiPrint> = emptyList())

/**
 * The phone's home / away decision as persisted: [home] null = never decided; [since] epoch ms of that decision;
 * [awayAt] = pending-away deadline (no home network since a while, not decided yet); [pending] = the decided state
 * has not been accepted by any PC yet.
 */
@Serializable
data class HomePresence(val home: Boolean? = null, val since: Long = 0, val awayAt: Long? = null, val pending: Boolean = false)

/** Message types: [Msgs.HOME_STATE], [Msgs.ACCESSORY_STATE], [Msgs.LEFT_BEHIND_ALERTS]. */
object Rules {
    /** Away only after no home Wi-Fi for this long (Wi-Fi flaps, a reboot of the router). */
    const val AWAY_AFTER_MS = 2 * 60_000L
    const val MAX_HOME_WIFI = 8

    /** Kinds the phone lists as accessories when the user picked none ([listedAccessory]). */
    val ACCESSORY_KINDS = setOf(
        Kinds.WATCH, Kinds.EARBUDS, Kinds.HEADPHONES, Kinds.SPEAKER, Kinds.MOUSE, Kinds.KEYBOARD, Kinds.CONTROLLER,
    )

    /**
     * Whether a bonded device would be one of the phone's listed accessories: with a picked set ([shown]) only those;
     * else (the list shows connected devices that report battery) the accessory kinds.
     */
    fun listedAccessory(id: String, kind: String, shown: Set<String>): Boolean =
        if (shown.isNotEmpty()) id in shown else kind in ACCESSORY_KINDS

    fun atHome(entries: List<HomeWifi>, current: List<WifiPrint>): Boolean =
        current.any { c -> entries.any { it.print.matches(c) } }

    /**
     * One step of the home / away state machine. HOME as soon as a connected Wi-Fi ([current]) matches an entry;
     * AWAY once none matched for [AWAY_AFTER_MS] (the deadline is kept in [HomePresence.awayAt]; a home network
     * returning clears it). No entries → no decision: [prev] stays as it is (minus a pending deadline).
     * [HomePresence.pending] is carried over; the caller sets it when [home] changed.
     */
    fun step(entries: List<HomeWifi>, current: List<WifiPrint>, prev: HomePresence, now: Long): HomePresence {
        if (entries.isEmpty()) return prev.copy(awayAt = null)
        if (atHome(entries, current)) {
            return if (prev.home == true) prev.copy(awayAt = null) else prev.copy(home = true, since = now, awayAt = null)
        }
        if (prev.home == false) return prev.copy(awayAt = null)
        val deadline = prev.awayAt ?: (now + AWAY_AFTER_MS)
        return if (now >= deadline) prev.copy(home = false, since = now, awayAt = null) else prev.copy(awayAt = deadline)
    }

    /**
     * [set] with [add]: an entry matching it is updated (fingerprint completed; a manual add also sets the label and
     * makes it manual), else it is appended. Auto adds skip networks the user removed ([HomeWifiSet.ignored]); a manual
     * add un-ignores. Full ([MAX_HOME_WIFI]): an auto entry is never added; a manual one replaces the oldest auto entry,
     * or is refused (null).
     */
    fun addHomeWifi(set: HomeWifiSet, add: HomeWifi): HomeWifiSet? {
        if (add.auto && set.ignored.any { it.matches(add.print) }) return null
        val ignored = if (add.auto) set.ignored else set.ignored.filterNot { it.matches(add.print) }
        val entries = set.entries
        val i = entries.indexOfFirst { it.print.matches(add.print) }
        val next = when {
            i >= 0 -> {
                val old = entries[i]
                val upd = old.copy(
                    print = if (add.print.dhcp != null) add.print else old.print,
                    label = if (add.auto) old.label else add.label,
                    auto = old.auto && add.auto,
                )
                entries.toMutableList().also { it[i] = upd }
            }
            entries.size < MAX_HOME_WIFI -> entries + add
            add.auto -> return null
            else -> {
                val oldestAuto = entries.filter { it.auto }.minByOrNull { it.addedAt } ?: return null
                entries - oldestAuto + add
            }
        }
        return HomeWifiSet(next, ignored)
    }

    /** [set] without the entry keyed [key]; an automatically added one is remembered so it is not learnt again. */
    fun removeHomeWifi(set: HomeWifiSet, key: String): HomeWifiSet {
        val gone = set.entries.firstOrNull { it.print.key == key } ?: return set
        val ignored = if (gone.auto) (set.ignored.filterNot { it.matches(gone.print) } + gone.print).takeLast(MAX_HOME_WIFI) else set.ignored
        return HomeWifiSet(set.entries - gone, ignored)
    }
}
