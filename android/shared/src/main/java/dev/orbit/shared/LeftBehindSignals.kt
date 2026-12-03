// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.math.roundToInt

/**
 * Left-behind decision from every free signal at hand (accessories: find/LastSeen; phones: PhoneLeftBehind), pure.
 * Links settle it at once (Bluetooth back, held by another Orbit device, the other phone on the home network or over
 * Bluetooth); otherwise Wi-Fi and distance are weighed: still on the Wi-Fi where they were last together counts
 * strongly for "together" (GPS drifts indoors), having left that Wi-Fi counts a little for "left behind", a fix more
 * than [Alerts.LEFT_BEHIND_M] (+ accuracy) away counts for it, one within half of that against it. Without any fix,
 * having left that Wi-Fi for [WIFI_ONLY_AFTER_MS] decides.
 */
object LeftBehindSignals {
    /** Left the Wi-Fi without a fix to confirm: alert only after this long (a router reboot, a Wi-Fi flap). */
    const val WIFI_ONLY_AFTER_MS = 15 * 60_000L
    /** Score at or above which it is left behind; at or below minus this, together. */
    const val THRESHOLD = 2

    enum class Decision { TOGETHER, UNSURE, LEFT_BEHIND }

    /** The phone's Wi-Fi now against the one it was on when they were last together. */
    enum class Wifi { SAME, LEFT, UNKNOWN }

    /**
     * [what] names the item in the reason ("your earbuds"). [linked] = the accessory's Bluetooth link is up again (or
     * the other phone answered over Bluetooth); [heldBy] = another Orbit device has it connected; [sameLan] = the other
     * phone answered over the home network; [wifiLabel] = that Wi-Fi's name ("home Wi-Fi", "Office"); [distanceM] from
     * where they were last together, with this fix's [accuracyM]; [sinceMs] since they were last together.
     */
    data class Signals(
        val what: String = "it",
        val linked: Boolean = false,
        val heldBy: String? = null,
        val sameLan: Boolean = false,
        val wifi: Wifi = Wifi.UNKNOWN,
        val wifiLabel: String? = null,
        val distanceM: Double? = null,
        val accuracyM: Int? = null,
        val sinceMs: Long = 0,
    )

    /**
     * [definite] = a link settled it (stop watching); otherwise TOGETHER only means "not now". [needsFix] = a fix
     * could still decide it.
     */
    data class Assessment(val decision: Decision, val reason: String, val score: Int, val definite: Boolean = false, val needsFix: Boolean = false)

    fun decide(s: Signals): Assessment {
        if (s.linked) return Assessment(Decision.TOGETHER, "Connected again", -10, definite = true)
        s.heldBy?.let { return Assessment(Decision.TOGETHER, "Connected to $it", -10, definite = true) }
        if (s.sameLan) return Assessment(Decision.TOGETHER, "On the same home network", -10, definite = true)

        val wifiName = s.wifiLabel?.takeIf { it.isNotBlank() } ?: "Wi-Fi"
        var score = 0
        val why = mutableListOf<String>()
        when (s.wifi) {
            Wifi.SAME -> { score -= 3; why += "Still on $wifiName" }
            Wifi.LEFT -> { score += 1; why += "Left $wifiName without ${s.what}" }
            Wifi.UNKNOWN -> {}
        }
        val d = s.distanceM
        if (d != null) {
            val slack = (s.accuracyM ?: 0).coerceIn(0, 100)
            when {
                d > Alerts.LEFT_BEHIND_M + slack -> {
                    score += if (d > 2 * Alerts.LEFT_BEHIND_M + slack) 3 else 2
                    why += "${away(d)} away"
                }
                d <= Alerts.LEFT_BEHIND_M / 2 -> { score -= 2; why += "${away(d)} away" }
            }
        } else if (s.wifi == Wifi.LEFT && s.sinceMs >= WIFI_ONLY_AFTER_MS) {
            score += 1
            why += "${s.sinceMs / 60_000} min ago"
        }
        val decision = when {
            score >= THRESHOLD -> Decision.LEFT_BEHIND
            score <= -THRESHOLD -> Decision.TOGETHER
            else -> Decision.UNSURE
        }
        val reason = if (decision == Decision.LEFT_BEHIND && s.wifi != Wifi.LEFT) {
            listOf("${s.what.replaceFirstChar { it.uppercase() }} stayed behind") + why
        } else why.ifEmpty { listOf("Not sure yet") }
        return Assessment(decision, reason.joinToString(" · "), score, needsFix = d == null && decision != Decision.TOGETHER)
    }

    /**
     * Where the phone is now against where they were last together: [thenBssid] / [thenPrint] then, [nowBssid] /
     * [nowPrint] now (null print = not on Wi-Fi). UNKNOWN when nothing was known then.
     */
    fun wifi(thenBssid: String?, thenPrint: WifiPrint?, nowBssid: String?, nowPrint: WifiPrint?): Wifi = when {
        thenBssid == null && thenPrint == null -> Wifi.UNKNOWN
        Alerts.sameAccessPoint(thenBssid, nowBssid) -> Wifi.SAME
        thenPrint != null && nowPrint != null && thenPrint.matches(nowPrint) -> Wifi.SAME
        // Then known only by its access point, now on Wi-Fi with that one unreadable: can't tell.
        thenPrint == null && nowBssid == null && nowPrint != null -> Wifi.UNKNOWN
        else -> Wifi.LEFT
    }

    /** "350 m" / "1.2 km". */
    fun away(meters: Double): String = if (meters >= 1000) "%.1f km".format(java.util.Locale.ROOT, meters / 1000) else "${meters.roundToInt()} m"
}
