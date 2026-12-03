// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.util.Locale

/** Battery color bucket (DESIGN): text normally, warn < 30, bad < 15, ok bolt while charging. */
enum class BatteryLevel(val colorRes: Int, val argbDark: Int, val argbLight: Int) {
    NORMAL(R.color.orbit_text, Palette.Dark.TEXT, Palette.Light.TEXT),
    WARN(R.color.orbit_warn, Palette.Dark.WARN, Palette.Light.WARN),
    BAD(R.color.orbit_bad, Palette.Dark.BAD, Palette.Light.BAD),
    CHARGING(R.color.orbit_ok, Palette.Dark.OK, Palette.Light.OK);

    companion object {
        fun of(b: Battery?): BatteryLevel = when {
            b == null -> NORMAL
            b.charging -> CHARGING
            b.level < 15 -> BAD
            b.level < 30 -> WARN
            else -> NORMAL
        }
    }
}

/** Display strings shared by phone UI and widgets. */
object Format {
    private const val SEP = " · "

    fun relativeTime(then: Instant?, now: Instant = Instant.now()): String {
        if (then == null) return ""
        val s = Duration.between(then, now).seconds
        return when {
            s < 60 -> "just now"
            s < 3600 -> "${s / 60} min ago"
            s < 86_400 -> "${s / 3600} h ago"
            else -> "${s / 86_400} d ago"
        }
    }

    fun relativeTime(rfc3339: String?, now: Instant = Instant.now()): String = relativeTime(Times.parse(rfc3339), now)

    /** "83%", or "" when unknown. */
    fun batteryText(b: Battery?): String = b?.let { "${it.level.coerceIn(0, 100)}%" } ?: ""

    /** Like [batteryText] but "AC" for an online computer without a battery (DESIGN: plug glyph + "AC"). */
    fun batteryLabel(d: Device): String = when {
        d.battery != null -> batteryText(d.battery)
        d.online && !d.isAccessory && d.kind in setOf(Kinds.PC, Kinds.LAPTOP, Kinds.SERVER) && d.agent -> "AC"
        else -> ""
    }

    fun networkLabel(type: String?): String = when (type) {
        "wifi" -> "Wi-Fi"
        "ethernet" -> "Ethernet"
        "cellular" -> "Cellular"
        "vpn" -> "VPN"
        "none" -> "No network"
        else -> "Online"
    }

    /**
     * Meta line under a device name (DESIGN): "Wi-Fi · Home · 34 ms", "Ethernet · 12 ms", "Cellular",
     * "Offline · seen 3 h ago". Self rows without latency show their LAN IP ("Ethernet · 192.168.1.20").
     * Accessories: "<parentName> · Connected" / "Not connected" / "Offline" (host offline).
     * [Device.note] is NOT included — show it separately. [via] (PROTOCOL 20.4): an agent reached off the tailnet
     * shows "Wi-Fi · Home network · 34 ms" / "Bluetooth · 120 ms".
     */
    fun metaLine(d: Device, parentName: String? = null, now: Instant = Instant.now(), via: Transport? = null): String {
        if (d.isAccessory) {
            val state = when {
                d.online -> "Connected"
                d.connected == false -> "Not connected"
                else -> "Offline"
            }
            return listOfNotNull(parentName, state).joinToString(SEP)
        }
        if (!d.online) {
            val seen = relativeTime(d.lastSeenAt, now)
            return if (seen.isEmpty()) "Offline" else "Offline${SEP}seen $seen"
        }
        val latency = d.network?.latencyMs?.let { "$it ms" }
        if (via == Transport.BLUETOOTH) return listOfNotNull(via.label, latency).joinToString(SEP)
        if (via == Transport.LAN) return listOfNotNull(d.network?.type?.let(::networkLabel), via.label, latency).joinToString(SEP)
        val net = d.network ?: return d.dns?.substringBefore('.') ?: d.host ?: "Online"
        val tail = net.latencyMs?.let { "$it ms" } ?: net.lanIp?.takeIf { d.isSelf }
        return listOfNotNull(networkLabel(net.type), net.ssid?.takeIf { it.isNotBlank() }, tail).joinToString(SEP)
    }

    /** "512 B", "1.4 MB", "2.1 GB". */
    fun bytes(n: Long): String = when {
        n < 1024 -> "$n B"
        n < 1024L * 1024 -> String.format(Locale.US, "%.0f KB", n / 1024.0)
        n < 1024L * 1024 * 1024 -> String.format(Locale.US, "%.1f MB", n / 1048576.0)
        else -> String.format(Locale.US, "%.1f GB", n / 1073741824.0)
    }

    /** "10:42" today, "Mon 10:42" within a week, else "3 Nov". */
    fun clock(then: Instant, now: Instant = Instant.now(), zone: ZoneId = ZoneId.systemDefault()): String {
        val t = then.atZone(zone)
        val days = ChronoUnit.DAYS.between(t.toLocalDate(), now.atZone(zone).toLocalDate())
        val pattern = when {
            days == 0L -> "HH:mm"
            days in 1..6 -> "EEE HH:mm"
            else -> "d MMM"
        }
        return t.format(DateTimeFormatter.ofPattern(pattern, Locale.getDefault()))
    }

    /**
     * "Last seen 10:42" for a device that is not connected/online and has a [Device.location] or
     * [Device.lastConnected] (PROTOCOL 12); "" otherwise.
     */
    fun lastSeen(d: Device, now: Instant = Instant.now(), zone: ZoneId = ZoneId.systemDefault()): String {
        val here = if (d.isAccessory) d.connected == true && d.online else d.online
        if (here) return ""
        val at = Times.parse(d.lastConnected) ?: Times.parse(d.location?.time) ?: return if (d.location != null) "Last seen" else ""
        return "Last seen " + clock(at, now, zone)
    }

    /**
     * Meta line of a PC's Bluetooth accessory (V3-API 8): "With Desk PC" while connected, else
     * "Last connected 10:42 · Desk PC" ("Not connected · Desk PC" when the time is unknown).
     */
    fun pcAccessoryLine(d: Device, hostName: String?, now: Instant = Instant.now(), zone: ZoneId = ZoneId.systemDefault()): String {
        val host = hostName?.takeIf { it.isNotBlank() } ?: "its PC"
        if (d.connected == true) return "With $host"
        val at = Times.parse(d.lastConnected)?.let { "Last connected " + clock(it, now, zone) } ?: "Not connected"
        return at + SEP + host
    }

    /** "4 of 6 online" (header) / "4/6 online" (widgets) via [short]. */
    fun onlineSummary(online: Int, total: Int, short: Boolean = false): String =
        if (short) "$online/$total online" else "$online of $total online"

    /** Phone Home header: "4 of 6 online · 2 charging" ([charging] 0 → just the online part). */
    fun homeSummary(online: Int, total: Int, charging: Int): String =
        onlineSummary(online, total) + if (charging > 0) "$SEP$charging charging" else ""

    /**
     * Battery status on a device card: "Unplug — 80 %" (on power at or above the phone-side charge [limit]),
     * "Full" (on power at 100 %), "Charging · 64 %", "Plugged in · 64 %" (on power, not charging), "64 %";
     * "" without a battery.
     */
    fun chargeStatus(b: Battery?, limit: Int? = null): String {
        if (b == null) return ""
        val level = b.level.coerceIn(0, 100)
        val power = b.charging || b.plugged
        return when {
            power && limit != null && limit < 100 && level >= limit -> "Unplug — $level %"
            power && level >= 100 -> "Full"
            b.charging -> "Charging$SEP$level %"
            b.plugged -> "Plugged in$SEP$level %"
            else -> "$level %"
        }
    }

    /**
     * Network line of a device card: [metaLine], plus "Tailscale" for an agent reached over the tailnet
     * ("Wi-Fi · Home · Tailscale · 34 ms"), so every card says how the phone reaches it.
     */
    fun networkLine(d: Device, parentName: String? = null, now: Instant = Instant.now(), via: Transport? = null): String {
        if (via != Transport.TAILSCALE || !d.online || d.isAccessory) return metaLine(d, parentName, now, via)
        val net = d.network
        val latency = net?.latencyMs?.let { "$it ms" }
        return listOfNotNull(net?.type?.let(::networkLabel), net?.ssid?.takeIf { it.isNotBlank() }, via.label, latency).joinToString(SEP)
    }
}

/**
 * DESIGN.md tokens as ARGB ints (dark default, light). Same values as res/values/colors.xml, except `faint`, lifted
 * to ≥ 4.5:1 on `bg` and `panel` (WCAG AA for small text, v2 UX accessibility).
 */
object Palette {
    object Dark {
        const val BG = 0xFF09090B.toInt(); const val PANEL = 0xFF18181B.toInt(); const val PANEL_HOVER = 0xFF1F1F23.toInt()
        const val LINE = 0xFF27272A.toInt(); const val TEXT = 0xFFFAFAFA.toInt(); const val MUTED = 0xFFA1A1AA.toInt()
        const val FAINT = 0xFF808089.toInt(); const val OK = 0xFF22C55E.toInt(); const val WARN = 0xFFEAB308.toInt()
        const val BAD = 0xFFF97316.toInt(); const val DANGER = 0xFFEF4444.toInt(); const val ACCENT = 0xFFFAFAFA.toInt()
        const val ACCENT_TEXT = 0xFF09090B.toInt(); const val OFFLINE = 0xFF52525B.toInt()
        const val WIDGET_BG = 0xEB09090B.toInt()
    }
    object Light {
        const val BG = 0xFFFFFFFF.toInt(); const val PANEL = 0xFFF4F4F5.toInt(); const val PANEL_HOVER = 0xFFECECEE.toInt()
        const val LINE = 0xFFE4E4E7.toInt(); const val TEXT = 0xFF09090B.toInt(); const val MUTED = 0xFF52525B.toInt()
        const val FAINT = 0xFF6B6B74.toInt(); const val OK = 0xFF16A34A.toInt(); const val WARN = 0xFFCA8A04.toInt()
        const val BAD = 0xFFEA580C.toInt(); const val DANGER = 0xFFDC2626.toInt(); const val ACCENT = 0xFF18181B.toInt()
        const val ACCENT_TEXT = 0xFFFAFAFA.toInt(); const val OFFLINE = 0xFFA1A1AA.toInt()
    }
}
