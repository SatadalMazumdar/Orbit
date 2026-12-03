// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class HomeSectionsTest {
    private fun dev(
        id: String, kind: String = Kinds.PC, online: Boolean = true, agent: Boolean = false, battery: Battery? = null,
        parentId: String? = null, source: String = if (agent) "agent" else "report", lastSeen: String? = null,
        name: String = id, connected: Boolean? = null,
    ) = Device(
        id = id, name = name, kind = kind, online = online, agent = agent, battery = battery, parentId = parentId,
        source = if (parentId != null) "accessory" else source, lastSeen = lastSeen, connected = connected,
    )

    private val selfId = "android-me"
    private val me = dev(selfId, Kinds.PHONE, source = "self")
    private val desk = dev("desk", Kinds.PC, agent = true, name = "Desk PC")
    private val laptop = dev("laptop", Kinds.LAPTOP, agent = true, battery = Battery(64, charging = true, plugged = true), name = "Laptop")
    private val pixel = dev("android-pixel", Kinds.PHONE, battery = Battery(20, charging = true), name = "Pixel")
    private val tablet = dev("tab", Kinds.TABLET, battery = Battery(90), name = "Tab")
    private val buds = dev("acc:buds", Kinds.EARBUDS, battery = Battery(40, charging = true), parentId = selfId, name = "Buds", connected = true)
    private val watch = dev("acc:watch", Kinds.WATCH, battery = Battery(55), parentId = selfId, name = "Watch", connected = true)
    private val nas = dev("nas", Kinds.SERVER, online = false, source = "manual", lastSeen = "2026-11-01T08:00:00Z", name = "NAS")
    private val old = dev("old", Kinds.PC, online = false, agent = true, lastSeen = "2026-10-01T08:00:00Z", name = "Old PC")
    private val never = dev("never", Kinds.OTHER, online = false, source = "manual", name = "Never")
    private val peer = dev("ts:x", Kinds.SERVER, source = "tailscale", name = "Peer")

    private val all = listOf(me, buds, watch, nas, peer, tablet, old, pixel, never, desk, laptop)

    @Test fun chargingFirstLowestLevelIncludingAccessories() {
        val s = Devices.homeSections(all, selfId)
        assertEquals(listOf("android-pixel", "acc:buds", "laptop"), s.charging.map { it.id })
        // The charging earbuds stay under their host too.
        assertEquals(listOf("acc:watch", "acc:buds"), s.children[selfId]?.map { it.id })
    }

    @Test fun onlineByKindThisPhoneLast() {
        val s = Devices.homeSections(all, selfId)
        assertEquals(listOf("desk", "tab", selfId), s.online.map { it.id })
    }

    @Test fun offlineMostRecentlySeenFirst() {
        val s = Devices.homeSections(all, selfId)
        assertEquals(listOf("nas", "old", "never"), s.offline.map { it.id })
        assertEquals(listOf("ts:x"), s.others.map { it.id })
    }

    @Test fun stableForAnyInputOrder() {
        val a = Devices.homeSections(all, selfId)
        val b = Devices.homeSections(all.reversed(), selfId)
        val c = Devices.homeSections(all.shuffled(java.util.Random(7)), selfId)
        assertEquals(a, b)
        assertEquals(a, c)
    }

    @Test fun tiesBreakOnNameThenId() {
        val x = dev("b", Kinds.PC, agent = true, name = "Same")
        val y = dev("a", Kinds.PC, agent = true, name = "same")
        val z = dev("c", Kinds.PC, agent = false, name = "Alpha")
        assertEquals(listOf("a", "b", "c"), Devices.homeSections(listOf(z, x, y)).online.map { it.id })
    }

    @Test fun fullOfflineOrDisconnectedIsNotCharging() {
        assertFalse(Devices.chargingNow(laptop.copy(battery = Battery(100, charging = true, plugged = true))))
        assertFalse(Devices.chargingNow(laptop.copy(online = false)))
        assertFalse(Devices.chargingNow(buds.copy(connected = false)))
        assertTrue(Devices.chargingNow(buds))
        val s = Devices.homeSections(listOf(laptop.copy(online = false, lastSeen = "2026-11-01T08:00:00Z")))
        assertEquals(listOf("laptop"), s.offline.map { it.id })
        assertTrue(s.charging.isEmpty())
    }

    @Test fun parentLoopShowsBothTopLevel() {
        // Two accessories naming each other as parent: neither may vanish.
        val a = dev("acc:a", Kinds.EARBUDS, parentId = "acc:b", name = "A", connected = true)
        val b = dev("acc:b", Kinds.HEADPHONES, parentId = "acc:a", name = "B", connected = true)
        val s = Devices.homeSections(listOf(me, a, b), selfId)
        assertEquals(setOf("acc:a", "acc:b", selfId), (s.charging + s.online + s.offline).mapTo(HashSet()) { it.id })
        assertTrue(s.children.isEmpty())
        assertEquals(setOf("acc:a", "acc:b", selfId), Devices.sorted(listOf(me, a, b), selfId).mapTo(HashSet()) { it.id })
        // A self-parented one and a chain (child of a nested accessory) also stay visible.
        val selfLoop = dev("acc:s", Kinds.EARBUDS, parentId = "acc:s", name = "S")
        val grandChild = dev("acc:g", Kinds.EARBUDS, parentId = watch.id, name = "G")
        val t = Devices.homeSections(listOf(me, watch, selfLoop, grandChild), selfId)
        assertEquals(listOf(watch.id), t.children[selfId]?.map { it.id })
        assertTrue((t.online + t.offline).map { it.id }.containsAll(listOf("acc:s", "acc:g")))
        assertEquals(4, Devices.sorted(listOf(me, watch, selfLoop, grandChild), selfId).size)
    }

    @Test fun keysUniqueAndStableAcrossSections() {
        val s = Devices.homeSections(all, selfId)
        // The charging earbuds show twice (Charging row + under this phone): only the Charging row is listed, keyed apart.
        val keys = (s.charging + s.online + s.offline).map(s::key)
        assertEquals(keys.size, keys.toSet().size)
        assertEquals("charging-acc:acc:buds", s.key(buds))
        // Unplugging the laptop moves it from Charging to Online with the same key (the card is kept, not rebuilt).
        val unplugged = Devices.homeSections(all.map { if (it.id == "laptop") it.copy(battery = Battery(64)) else it }, selfId)
        assertTrue(unplugged.online.any { it.id == "laptop" })
        assertEquals(s.key(laptop), unplugged.key(laptop))
        val gone = Devices.homeSections(all.map { if (it.id == "laptop") it.copy(online = false) else it }, selfId)
        assertTrue(gone.offline.any { it.id == "laptop" })
        assertEquals(s.key(laptop), gone.key(laptop))
    }

    @Test fun selfFromSourceWithoutId() {
        val s = Devices.homeSections(listOf(me, desk, tablet))
        assertEquals(selfId, s.online.last().id)
    }

    @Test fun chargeStatus() {
        assertEquals("Charging · 64 %", Format.chargeStatus(Battery(64, charging = true, plugged = true)))
        assertEquals("Full", Format.chargeStatus(Battery(100, charging = false, plugged = true)))
        assertEquals("Full", Format.chargeStatus(Battery(100, charging = true, plugged = true)))
        assertEquals("Unplug — 80 %", Format.chargeStatus(Battery(80, charging = true, plugged = true), limit = 80))
        assertEquals("Charging · 79 %", Format.chargeStatus(Battery(79, charging = true, plugged = true), limit = 80))
        assertEquals("Plugged in · 70 %", Format.chargeStatus(Battery(70, plugged = true)))
        assertEquals("42 %", Format.chargeStatus(Battery(42), limit = 40))
        assertEquals("", Format.chargeStatus(null))
    }

    @Test fun homeSummary() {
        assertEquals("4 of 6 online · 2 charging", Format.homeSummary(4, 6, 2))
        assertEquals("4 of 6 online", Format.homeSummary(4, 6, 0))
    }

    @Test fun networkLineNamesTailscale() {
        val now = Instant.parse("2026-11-01T10:00:00Z")
        val d = desk.copy(network = NetInfo("wifi", ssid = "Home", latencyMs = 34))
        assertEquals("Wi-Fi · Home · Tailscale · 34 ms", Format.networkLine(d, now = now, via = Transport.TAILSCALE))
        assertEquals("Wi-Fi · Home network · 34 ms", Format.networkLine(d, now = now, via = Transport.LAN))
        assertEquals("Wi-Fi · Home · 34 ms", Format.networkLine(d, now = now))
        assertEquals("Offline · seen 2 h ago", Format.networkLine(d.copy(online = false, lastSeen = "2026-11-01T08:00:00Z"), now = now, via = Transport.TAILSCALE))
    }
}
