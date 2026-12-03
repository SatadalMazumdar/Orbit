// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals

class FormatTest {
    private val now = Instant.parse("2026-11-01T12:00:00Z")
    private fun ago(sec: Long) = now.minusSeconds(sec)

    @Test fun relativeTime() {
        assertEquals("just now", Format.relativeTime(ago(5), now))
        assertEquals("just now", Format.relativeTime(now.plusSeconds(30), now)) // clock skew
        assertEquals("5 min ago", Format.relativeTime(ago(5 * 60 + 20), now))
        assertEquals("3 h ago", Format.relativeTime(ago(3 * 3600 + 100), now))
        assertEquals("2 d ago", Format.relativeTime(ago(2 * 86400 + 5), now))
        assertEquals("", Format.relativeTime(null as Instant?, now))
        assertEquals("1 min ago", Format.relativeTime("2026-11-01T11:59:00Z", now))
    }

    @Test fun metaLine() {
        val laptop = Device(id = "l", name = "Laptop", kind = "laptop", agent = true, online = true,
            network = NetInfo("wifi", ssid = "Home", latencyMs = 34))
        assertEquals("Wi-Fi · Home · 34 ms", Format.metaLine(laptop, now = now))
        assertEquals("Ethernet · 12 ms", Format.metaLine(laptop.copy(network = NetInfo("ethernet", latencyMs = 12)), now = now))
        assertEquals("Cellular", Format.metaLine(laptop.copy(network = NetInfo("cellular")), now = now))
        assertEquals("Ethernet · 192.168.1.20",
            Format.metaLine(laptop.copy(source = "self", network = NetInfo("ethernet", lanIp = "192.168.1.20")), now = now))
        assertEquals("Offline · seen 3 h ago",
            Format.metaLine(laptop.copy(online = false, lastSeen = "2026-11-01T09:00:00Z"), now = now))
        assertEquals("Offline", Format.metaLine(laptop.copy(online = false, lastSeen = null), now = now))
        val buds = Device(id = "acc:bt:1", name = "Buds", kind = "earbuds", source = "accessory", parentId = "p",
            online = true, connected = true)
        assertEquals("Pixel 8 · Connected", Format.metaLine(buds, "Pixel 8", now))
        assertEquals("Not connected", Format.metaLine(buds.copy(online = false, connected = false), now = now))
    }

    @Test fun pcAccessoryLine() {
        val utc = java.time.ZoneOffset.UTC
        val pad = Device(id = "acc:bt:3C000000A1F2", name = "Pad", kind = "controller", source = "accessory", parentId = "lap",
            online = true, connected = true)
        assertEquals("With Laptop", Format.pcAccessoryLine(pad, "Laptop", now, utc))
        val gone = pad.copy(online = false, connected = false, lastConnected = "2026-11-01T10:42:00Z")
        assertEquals("Last connected 10:42 · Laptop", Format.pcAccessoryLine(gone, "Laptop", now, utc))
        assertEquals("Not connected · its PC", Format.pcAccessoryLine(gone.copy(lastConnected = null), null, now, utc))
    }

    @Test fun battery() {
        assertEquals("83%", Format.batteryText(Battery(83)))
        assertEquals("", Format.batteryText(null))
        assertEquals("AC", Format.batteryLabel(Device(id = "p", kind = "pc", agent = true, online = true)))
        assertEquals(BatteryLevel.CHARGING, BatteryLevel.of(Battery(10, charging = true)))
        assertEquals(BatteryLevel.BAD, BatteryLevel.of(Battery(14)))
        assertEquals(BatteryLevel.WARN, BatteryLevel.of(Battery(29)))
        assertEquals(BatteryLevel.NORMAL, BatteryLevel.of(Battery(30)))
        assertEquals(R.drawable.ic_plug, Icons.battery(null))
        assertEquals(R.drawable.ic_battery_full, Icons.battery(Battery(80)))
        assertEquals(R.drawable.ic_battery_medium, Icons.battery(Battery(30)))
        assertEquals(R.drawable.ic_battery_low, Icons.battery(Battery(29)))
        assertEquals("4 of 6 online", Format.onlineSummary(4, 6))
        assertEquals("4/6 online", Format.onlineSummary(4, 6, short = true))
    }

    @Test fun actions() {
        val d = Device(id = "a", name = "Desk PC", agent = true, online = true,
            actions = listOf("custom:steam", "lock", "shutdown", "wake", "mute"),
            customActions = listOf(CustomAction("steam", "Open Steam")),
            wake = WakeInfo("AA:BB:CC:DD:EE:FF"))
        assertEquals(listOf("shutdown", "lock", "mute", "custom:steam"), Actions.forDevice(d).map { it.id })
        assertEquals(listOf("shutdown", "lock"), Actions.primary(d).map { it.id })
        assertEquals("Open Steam", Actions.more(d).last().label)
        assertEquals(listOf("wake"), Actions.forDevice(d.copy(online = false)).map { it.id })
        assertEquals("Shut down Desk PC?", Actions.confirmText("shutdown", "Desk PC"))
        assertEquals(listOf("shutdown", "restart", "hibernate", "logoff"), Actions.all.filter { it.destructive }.map { it.id })
        assertEquals("Vol −", Actions.info("volume_down").label)
    }

    @Test fun kinds() {
        assertEquals("earbuds", Kinds.fromBluetooth("Galaxy Buds2 Pro", 0x0404))
        assertEquals("headphones", Kinds.fromBluetooth("WH-1000XM5", 0x0404))
        assertEquals("headphones", Kinds.fromBluetooth("Some cans", 0x0418))
        assertEquals("speaker", Kinds.fromBluetooth("Thing", 0x0414))
        assertEquals("keyboard", Kinds.fromBluetooth("K380", 0x0540))
        assertEquals("mouse", Kinds.fromBluetooth("M720", 0x0580))
        assertEquals("controller", Kinds.fromBluetooth("Pad", 0x0508))
        assertEquals("watch", Kinds.fromBluetooth("Galaxy Watch6 (ABCD)", 0x0704))
        assertEquals("other", Kinds.fromBluetooth(null, null))
        assertEquals(R.drawable.ic_headphones, Kinds.icon("earbuds"))
        assertEquals(R.drawable.ic_other, Kinds.icon("toaster"))
        assertEquals(R.drawable.ic_tag, Kinds.icon("tag"))
        assertEquals("Tag", Kinds.label("tag"))
    }

    @Test fun sorting() {
        fun dev(id: String, kind: String, online: Boolean = true, agent: Boolean = false, parent: String? = null, name: String = id) =
            Device(id = id, name = name, kind = kind, online = online, agent = agent, parentId = parent,
                source = if (parent != null) "accessory" else "")
        val list = listOf(
            dev("nas", "server"), dev("tv", "other"), dev("lap", "laptop", online = false, agent = true),
            dev("pc", "pc", agent = true), dev("me", "phone"), dev("buds", "earbuds", parent = "me"),
            dev("watch", "watch", parent = "me"), dev("tab", "tablet"), dev("orphan", "mouse", parent = "gone"),
        )
        assertEquals(listOf("me", "watch", "buds", "pc", "lap", "tab", "orphan", "nas", "tv"),
            Devices.sorted(list, "me").map { it.id })
    }

    @Test fun mergeNewest() {
        val old = Device(id = "a", name = "old", updatedAt = "2026-11-01T10:00:00Z")
        val new = Device(id = "a", name = "new", updatedAt = "2026-11-01T10:00:05Z")
        assertEquals("new", Devices.mergeNewest(listOf(listOf(old), listOf(new))).single().name)
        assertEquals("new", Devices.mergeNewest(listOf(listOf(new), listOf(old))).single().name)
        val connected = Device(id = "acc:bt:1", source = "accessory", parentId = "pc", connected = true, updatedAt = "2026-11-01T09:00:00Z")
        val newerDisc = connected.copy(parentId = "phone", connected = false, updatedAt = "2026-11-01T10:00:00Z")
        assertEquals("pc", Devices.mergeNewest(listOf(listOf(newerDisc), listOf(connected))).single().parentId)
    }
}
