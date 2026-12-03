// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class RulesTest {
    private val homePrint = WifiPrint("192.168.1.0/24", "192.168.1.1", "192.168.1.1")
    private val home = HomeWifi(homePrint, "Wi-Fi 192.168.1.0/24")
    private val cafe = WifiPrint("10.0.0.0/22", "10.0.0.1", "10.0.0.2")
    private val t0 = 1_700_000_000_000L

    @Test fun fingerprintFromLinkProperties() {
        val p = WifiPrint.of("192.168.1.37", 24, "192.168.1.1", "192.168.1.1")
        assertEquals(homePrint, p)
        assertEquals("192.168.1.0/24 gw 192.168.1.1 dhcp 192.168.1.1", p!!.key)
        assertEquals("10.0.0.0/22", WifiPrint.of("10.0.3.200", 22, "10.0.0.1", null)!!.prefix)
        assertEquals("172.16.5.9/32", WifiPrint.of("172.16.5.9", 32, "172.16.5.1", null)!!.prefix)
        assertNull(WifiPrint.of("192.168.1.37", 24, null, null)) // no gateway: never home
        assertNull(WifiPrint.of("fe80::1", 64, "192.168.1.1", null))
        assertNull(WifiPrint.of("192.168.1.37", 0, "192.168.1.1", null))
        assertNull(WifiPrint.of("192.168.1.37", 24, "192.168.1.1", "nope")!!.dhcp)
    }

    @Test fun matchingIgnoresAnUnknownDhcpServer() {
        assertTrue(homePrint.matches(homePrint.copy(dhcp = null)))
        assertTrue(homePrint.copy(dhcp = null).matches(homePrint))
        assertFalse(homePrint.matches(homePrint.copy(dhcp = "192.168.1.2")))
        assertFalse(homePrint.matches(homePrint.copy(gateway = "192.168.1.254")))
        assertFalse(homePrint.matches(homePrint.copy(prefix = "192.168.1.0/25")))
        assertFalse(Rules.atHome(listOf(home), listOf(cafe)))
        assertTrue(Rules.atHome(listOf(home), listOf(cafe, homePrint)))
    }

    @Test fun noEntriesNoDecision() {
        val s = Rules.step(emptyList(), listOf(homePrint), HomePresence(), t0)
        assertNull(s.home)
        assertNull(s.awayAt)
        // A decision from before stays untouched (nothing is sent), a pending deadline is dropped.
        val prev = HomePresence(home = true, since = t0 - 5000, awayAt = t0 + 1000)
        assertEquals(prev.copy(awayAt = null), Rules.step(emptyList(), emptyList(), prev, t0))
    }

    @Test fun homeAtOnce() {
        val s = Rules.step(listOf(home), listOf(homePrint), HomePresence(), t0)
        assertEquals(true, s.home)
        assertEquals(t0, s.since)
        // Still home later: the same since.
        assertEquals(s, Rules.step(listOf(home), listOf(homePrint), s, t0 + 60_000))
        // Back from away: home at once.
        val back = Rules.step(listOf(home), listOf(homePrint), HomePresence(false, t0 - 100), t0)
        assertEquals(HomePresence(true, t0), back)
    }

    @Test fun awayOnlyAfterTwoMinutes() {
        val atHome = HomePresence(true, t0)
        val left = Rules.step(listOf(home), listOf(cafe), atHome, t0 + 1000)
        assertEquals(true, left.home)
        assertEquals(t0 + 1000 + Rules.AWAY_AFTER_MS, left.awayAt)
        // The deadline does not move with later callbacks.
        val later = Rules.step(listOf(home), emptyList(), left, t0 + 60_000)
        assertEquals(true, later.home)
        assertEquals(left.awayAt, later.awayAt)
        val away = Rules.step(listOf(home), emptyList(), later, left.awayAt!!)
        assertEquals(false, away.home)
        assertEquals(left.awayAt, away.since)
        assertNull(away.awayAt)
        // Away stays away, same since.
        assertEquals(away, Rules.step(listOf(home), listOf(cafe), away, left.awayAt!! + 600_000))
    }

    @Test fun flappingWithinTwoMinutesStaysHome() {
        var s = HomePresence(true, t0)
        s = Rules.step(listOf(home), emptyList(), s, t0 + 10_000) // Wi-Fi drops
        assertNotNull(s.awayAt)
        s = Rules.step(listOf(home), listOf(homePrint.copy(dhcp = null)), s, t0 + 70_000) // back (DHCP not reported yet)
        assertEquals(HomePresence(true, t0), s)
        s = Rules.step(listOf(home), emptyList(), s, t0 + 100_000) // drops again: a fresh 2 min
        assertEquals(t0 + 100_000 + Rules.AWAY_AFTER_MS, s.awayAt)
        s = Rules.step(listOf(home), emptyList(), s, t0 + 100_000 + Rules.AWAY_AFTER_MS - 1)
        assertEquals(true, s.home)
    }

    @Test fun undecidedNotHomeGoesAwayAfterTwoMinutes() {
        val s = Rules.step(listOf(home), listOf(cafe), HomePresence(), t0)
        assertNull(s.home)
        assertEquals(t0 + Rules.AWAY_AFTER_MS, s.awayAt)
        assertEquals(false, Rules.step(listOf(home), listOf(cafe), s, t0 + Rules.AWAY_AFTER_MS).home)
    }

    @Test fun pendingIsCarriedOver() {
        val s = Rules.step(listOf(home), listOf(homePrint), HomePresence(false, t0 - 1, pending = true), t0)
        assertTrue(s.pending)
    }

    @Test fun addHomeWifiDedupesAndCaps() {
        val a = Rules.addHomeWifi(HomeWifiSet(), home.copy(print = homePrint.copy(dhcp = null), auto = true, addedAt = 1))!!
        assertEquals(1, a.entries.size)
        // Learnt again with the DHCP server known: completed, label kept.
        val a2 = Rules.addHomeWifi(a, HomeWifi(homePrint, "other", auto = true, addedAt = 5))!!
        assertEquals(HomeWifi(homePrint, home.label, auto = true, addedAt = 1), a2.entries.single())
        // The same network added by hand (with its name now): manual from now on.
        val b = Rules.addHomeWifi(a2, HomeWifi(homePrint.copy(dhcp = null), "Home", auto = false, addedAt = 2))!!
        assertEquals(listOf(HomeWifi(homePrint, "Home", auto = false, addedAt = 1)), b.entries)
        assertEquals(b, Rules.addHomeWifi(b, HomeWifi(homePrint, "x", auto = true)))

        val full = HomeWifiSet((1..Rules.MAX_HOME_WIFI).map { i ->
            HomeWifi(WifiPrint("10.0.$i.0/24", "10.0.$i.1"), "n$i", auto = i != 3, addedAt = i.toLong())
        })
        val extra = HomeWifi(cafe, "cafe", auto = true, addedAt = 99)
        assertNull(Rules.addHomeWifi(full, extra)) // auto never evicts
        val manual = Rules.addHomeWifi(full, extra.copy(auto = false))!!.entries
        assertEquals(Rules.MAX_HOME_WIFI, manual.size)
        assertFalse(manual.any { it.label == "n1" }) // oldest auto entry went
        assertTrue(manual.any { it.label == "cafe" })
        assertNull(Rules.addHomeWifi(HomeWifiSet(full.entries.map { it.copy(auto = false) }), extra.copy(auto = false)))
    }

    @Test fun removedAutoEntryIsNotLearntAgain() {
        val learnt = Rules.addHomeWifi(HomeWifiSet(), home.copy(auto = true))!!
        val removed = Rules.removeHomeWifi(learnt, homePrint.key)
        assertTrue(removed.entries.isEmpty())
        assertEquals(listOf(homePrint), removed.ignored)
        assertNull(Rules.addHomeWifi(removed, home.copy(print = homePrint.copy(dhcp = null), auto = true)))
        // Added by hand: back, and no longer ignored.
        val again = Rules.addHomeWifi(removed, home.copy(auto = false))!!
        assertEquals(1, again.entries.size)
        assertTrue(again.ignored.isEmpty())
        // A manual entry removed is simply gone.
        assertEquals(HomeWifiSet(), Rules.removeHomeWifi(again, homePrint.key))
        assertEquals(again, Rules.removeHomeWifi(again, "nope"))
    }

    @Test fun listedAccessory() {
        assertTrue(Rules.listedAccessory("bt:AA", Kinds.EARBUDS, emptySet()))
        assertFalse(Rules.listedAccessory("bt:AA", Kinds.PC, emptySet()))
        assertTrue(Rules.listedAccessory("bt:AA", Kinds.OTHER, setOf("bt:AA")))
        assertFalse(Rules.listedAccessory("bt:BB", Kinds.EARBUDS, setOf("bt:AA")))
    }

    @Test fun bodiesSerializeAsInTheProtocol() {
        val m = Msgs.create(Msgs.HOME_STATE, "android-1", "Pixel", Msgs.ALL, HomeStateBody(true, "2026-11-05T08:00:00Z"))
        assertEquals("""{"home":true,"since":"2026-11-05T08:00:00Z"}""", m.body.toString())
        val a = Msgs.create(Msgs.ACCESSORY_STATE, "android-1", "Pixel", Msgs.ALL,
            AccessoryStateBody("bt:AABBCCDDEEFF", "Buds", Kinds.EARBUDS, false, "2026-11-05T08:00:00Z"))
        assertEquals("""{"id":"bt:AABBCCDDEEFF","name":"Buds","kind":"earbuds","connected":false,"at":"2026-11-05T08:00:00Z"}""", a.body.toString())
        val l = Msg("x", Msgs.LEFT_BEHIND_ALERTS, "pc-1", body = OrbitJson.parseToJsonElement("""{"on":false}""").let { it as kotlinx.serialization.json.JsonObject })
        assertEquals(LeftBehindAlertsBody(false), l.bodyAs<LeftBehindAlertsBody>())
    }
}
