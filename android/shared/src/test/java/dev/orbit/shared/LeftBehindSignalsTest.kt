// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import dev.orbit.shared.LeftBehindSignals.Decision
import dev.orbit.shared.LeftBehindSignals.Signals
import dev.orbit.shared.LeftBehindSignals.Wifi
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class LeftBehindSignalsTest {
    private val home = WifiPrint("192.168.1.0/24", "192.168.1.1", "192.168.1.1")
    private val office = WifiPrint("10.0.0.0/16", "10.0.0.1")

    private fun decide(s: Signals) = LeftBehindSignals.decide(s)

    @Test fun linksSettleItAtOnce() {
        for (s in listOf(Signals(linked = true), Signals(heldBy = "Desk PC"), Signals(sameLan = true))) {
            val a = decide(s.copy(wifi = Wifi.LEFT, distanceM = 900.0))
            assertEquals(Decision.TOGETHER, a.decision)
            assertTrue(a.definite)
        }
        assertEquals("Connected to Desk PC", decide(Signals(heldBy = "Desk PC")).reason)
    }

    @Test fun distanceAloneDecidesLikeBefore() {
        assertEquals(Decision.LEFT_BEHIND, decide(Signals(distanceM = 350.0, accuracyM = 20)).decision)
        assertEquals(Decision.UNSURE, decide(Signals(distanceM = 150.0)).decision)
        assertEquals(Decision.TOGETHER, decide(Signals(distanceM = 40.0)).decision)
        // A coarse fix: 270 m with 100 m (capped) accuracy is not enough.
        assertEquals(Decision.UNSURE, decide(Signals(distanceM = 270.0, accuracyM = 500)).decision)
        assertEquals("Buds stayed behind · 350 m away", decide(Signals(what = "Buds", distanceM = 350.0)).reason)
    }

    @Test fun sameWifiOutweighsGpsDrift() {
        val a = decide(Signals(wifi = Wifi.SAME, wifiLabel = "home Wi-Fi", distanceM = 260.0))
        assertEquals(Decision.UNSURE, a.decision)
        assertFalse(a.needsFix)
        val b = decide(Signals(wifi = Wifi.SAME, wifiLabel = "home Wi-Fi"))
        assertEquals(Decision.TOGETHER, b.decision)
        assertFalse(b.definite)
        assertEquals("Still on home Wi-Fi", b.reason)
    }

    @Test fun leftWifiNeedsAFixOrTime() {
        val early = decide(Signals(what = "your earbuds", wifi = Wifi.LEFT, wifiLabel = "home Wi-Fi", sinceMs = 2 * 60_000))
        assertEquals(Decision.UNSURE, early.decision)
        assertTrue(early.needsFix)
        val withFix = decide(Signals(what = "your earbuds", wifi = Wifi.LEFT, wifiLabel = "home Wi-Fi", distanceM = 350.0, accuracyM = 15))
        assertEquals(Decision.LEFT_BEHIND, withFix.decision)
        assertEquals("Left home Wi-Fi without your earbuds · 350 m away", withFix.reason)
        // Off the Wi-Fi but the fix says close by (next door, a Wi-Fi flap): not yet.
        assertEquals(Decision.UNSURE, decide(Signals(wifi = Wifi.LEFT, distanceM = 30.0)).decision)
        // No fix at all: 15 min off that Wi-Fi decides.
        val late = decide(Signals(what = "Watch", wifi = Wifi.LEFT, sinceMs = LeftBehindSignals.WIFI_ONLY_AFTER_MS))
        assertEquals(Decision.LEFT_BEHIND, late.decision)
        assertTrue(late.needsFix) // a fix, if one can be taken, still comes first
        assertEquals("Left Wi-Fi without Watch · 15 min ago", late.reason)
    }

    @Test fun wifiComparison() {
        val unknown = LeftBehindSignals.wifi(null, null, "aa:bb", home)
        assertEquals(Wifi.UNKNOWN, unknown)
        assertEquals(Wifi.SAME, LeftBehindSignals.wifi("AA:BB:CC:00:11:22", null, "aa:bb:cc:00:11:22", null))
        // Mesh: another access point of the same network.
        assertEquals(Wifi.SAME, LeftBehindSignals.wifi("aa:01", home, "aa:02", home.copy(dhcp = null)))
        assertEquals(Wifi.LEFT, LeftBehindSignals.wifi("aa:01", home, null, office))
        assertEquals(Wifi.LEFT, LeftBehindSignals.wifi(null, home, null, null)) // off Wi-Fi
        // Known only by its access point, on some Wi-Fi whose access point can't be read now: can't tell.
        assertEquals(Wifi.UNKNOWN, LeftBehindSignals.wifi("aa:01", null, null, office))
    }

    @Test fun away() {
        assertEquals("350 m", LeftBehindSignals.away(349.6))
        assertEquals("1.2 km", LeftBehindSignals.away(1234.0))
    }

    @Test fun style() {
        val s = LeftBehindStyle()
        assertEquals(30, s.soundEverySec)
        assertEquals(5, s.vibrateEverySec)
        assertEquals(3 * 60_000L, s.runMs)
        assertEquals(30_000L, s.nagMs)
        assertEquals(LeftBehindStyle.MAX_MS, s.copy(durationMin = LeftBehindStyle.UNTIL_ANSWERED).runMs)
        assertEquals(LeftBehindStyle.NAG_MS, s.copy(soundEverySec = LeftBehindStyle.OFF).nagMs)
        assertEquals(15_000L, s.copy(soundEverySec = 15).nagMs)
        assertEquals("Continuous", LeftBehindStyle.everyLabel(0))
        assertEquals("Every 15 s", LeftBehindStyle.everyLabel(15))
        assertEquals("Off", LeftBehindStyle.everyLabel(-1))
        assertEquals("Until answered (max 1 h)", LeftBehindStyle.durationLabel(0))
        assertEquals(30, LeftBehindStyle.pick(7, LeftBehindStyle.SOUND_OPTIONS, 30))
        assertEquals(60, LeftBehindStyle.pick(60, LeftBehindStyle.SOUND_OPTIONS, 30))
    }

    @Test fun phonesUseWifiToo() {
        val t0 = 1_000_000L
        val spot = Location(12.9716, 77.5946, 20)
        val m = PhoneApart.observe(PhoneApart.Memo(), t0, together = true, mine = spot, peer = spot, wifi = home)
        assertEquals(home, m.wifi)
        // Off the shared Wi-Fi, no fix yet: wait (take one); 15 min later without a fix: alert.
        assertEquals(PhoneApart.Verdict.WAIT, PhoneApart.verdict(m, t0 + 60_000, reachable = false, together = false, mine = null, wifi = Wifi.LEFT))
        val (v, a) = PhoneApart.assess(m.copy(spot = null, peerFix = null), t0 + 16 * 60_000, reachable = false, together = false,
            mine = null, wifi = Wifi.LEFT, what = "Pixel", wifiLabel = "home Wi-Fi")
        assertEquals(PhoneApart.Verdict.ALERT, v)
        assertEquals("Left home Wi-Fi without Pixel · 16 min ago", a?.reason)
        // Still on the shared Wi-Fi: GPS drift never alerts.
        val far = Location(12.9760, 77.5946, 20)
        assertEquals(PhoneApart.Verdict.WAIT, PhoneApart.verdict(m, t0 + 60_000, reachable = false, together = false, mine = far, wifi = Wifi.SAME))
        assertTrue(PhoneApart.together(sameLan = false, mine = null, peer = null, sameWifi = true))
    }

    @Test fun bothPhonesLeaveWifiTogether() {
        // B shares no location and still answers (Tailscale / mobile data): leaving the Wi-Fi together never alerts.
        val t0 = 1_000_000L
        val m = PhoneApart.observe(PhoneApart.Memo(), t0, together = true, mine = null, peer = null, wifi = home)
        assertEquals(PhoneApart.Verdict.NONE, PhoneApart.verdict(m, t0 + 16 * 60_000, reachable = true, together = false,
            mine = null, wifi = Wifi.LEFT))
        // B unreachable too: left behind as before.
        assertEquals(PhoneApart.Verdict.ALERT, PhoneApart.verdict(m, t0 + 16 * 60_000, reachable = false, together = false,
            mine = null, wifi = Wifi.LEFT))
    }
}
