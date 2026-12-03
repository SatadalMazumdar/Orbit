// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MergeTest {
    private val t0 = "2026-11-01T10:00:00Z"
    private val t1 = "2026-11-01T10:00:10Z"
    private val self = Device(id = "android-1", name = "Pixel 8", kind = "phone", source = "self", online = true,
        network = NetInfo("wifi", tailscaleIp = "100.64.104.9"), updatedAt = t1)
    private val buds = Device(id = "acc:bt:AA", name = "Buds", kind = "earbuds", source = "accessory", parentId = "android-1",
        connected = false, online = false, updatedAt = t1)

    private val pcSelf = Device(id = "pc", name = "Desk PC", kind = "pc", source = "self", agent = true, online = true,
        network = NetInfo("ethernet"), updatedAt = t1)
    private val pcSeenByLaptop = pcSelf.copy(source = "agent", network = NetInfo("ethernet", latencyMs = 3), updatedAt = t0)
    private val laptop = Device(id = "lap", name = "Laptop", kind = "laptop", source = "agent", agent = true, online = true,
        network = NetInfo("wifi", latencyMs = 20), updatedAt = t0)
    private val stalePhone = self.copy(source = "report", name = "old", dns = "pixel.ts.net", updatedAt = t0)
    private val phoneAsPeer = Device(id = "ts:n9", name = "pixel", kind = "phone", source = "tailscale", host = "100.64.104.9", online = true)
    private val budsOnPc = buds.copy(parentId = "pc", connected = true, online = true, updatedAt = t0)
    private val staleWatch = Device(id = "acc:wear:n1", name = "Watch", kind = "watch", source = "accessory", parentId = "android-1", updatedAt = t0)

    @Test fun agentOwnRowKeepsScreenAndSendCaps() {
        // The PC's own row lacks peer caps; another PC's row for it has them. Whichever is newest, Screen stays.
        val own = pcSelf.copy(actions = listOf("lock", "screen"), caps = listOf("power"), updatedAt = t1)
        val viaLaptop = own.copy(source = "agent", caps = listOf("power", "send", "remote", "screen"), updatedAt = t0)
        val out = Devices.mergeForPhone(self, emptyList(), listOf(Devices.AgentReply("pc", listOf(own)), Devices.AgentReply("lap", listOf(viaLaptop))))
        val pc = out.first { it.id == "pc" }
        assertEquals("agent", pc.source)
        assertTrue("screen" in pc.caps && "send" in pc.caps)
        val noScreen = Devices.asPeer(pcSelf.copy(actions = listOf("lock"), caps = listOf("power")))
        assertEquals(listOf("power", "send"), noScreen.caps)
    }

    @Test fun mergesAgentsAndKeepsOwnLive() {
        val out = Devices.mergeForPhone(
            self = self,
            ownAccessories = listOf(buds),
            replies = listOf(
                Devices.AgentReply("pc", listOf(pcSelf, stalePhone, phoneAsPeer, budsOnPc, staleWatch, laptop), latencyMs = 42),
                Devices.AgentReply("lap", listOf(pcSeenByLaptop)),
            ),
            hiddenIds = setOf("lap"),
        )
        assertEquals(listOf("android-1", "pc", "acc:bt:AA", "lap"), out.map { it.id })
        val me = out[0]
        assertEquals("Pixel 8", me.name); assertEquals("pixel.ts.net", me.dns)
        val pc = out[1]
        assertEquals("agent", pc.source); assertEquals(42, pc.network?.latencyMs) // phone-observed latency
        assertEquals("pc", out[2].parentId) // connected copy on the PC beats our disconnected one
        assertTrue(out[3].hidden)
    }

    @Test fun ownAccessoryWinsWhenConnected() {
        val out = Devices.mergeForPhone(self, listOf(buds.copy(connected = true, online = true)),
            listOf(Devices.AgentReply("pc", listOf(pcSelf, budsOnPc))))
        assertEquals("android-1", out.single { it.id == "acc:bt:AA" }.parentId)
    }

    @Test fun knownAgentsAndCarryOver() {
        val placeholder = Device(id = "lap", name = "Laptop", kind = "pc", source = "agent", agent = true, note = "Wrong network key")
        val extra = Device(id = "x:01", name = "NAS", kind = "server", source = "manual", online = true)
        // one reply without the laptop → placeholder reuses the previous row, offline, with the note
        val out = Devices.mergeForPhone(self, emptyList(), listOf(Devices.AgentReply("pc", listOf(pcSelf))),
            knownAgents = listOf(placeholder), extras = listOf(extra), previous = listOf(laptop))
        val lap = out.single { it.id == "lap" }
        assertFalse(lap.online); assertEquals("laptop", lap.kind); assertNull(lap.network?.latencyMs)
        assertEquals("Wrong network key", lap.note)
        assertTrue(out.any { it.id == "x:01" })
        // no reply at all → everything previous stays, offline
        val none = Devices.mergeForPhone(self, emptyList(), emptyList(), knownAgents = listOf(placeholder.copy(note = null)),
            previous = listOf(pcSelf, laptop, budsOnPc, Device(id = "x:gone")))
        assertEquals(setOf("android-1", "pc", "acc:bt:AA", "lap"), none.map { it.id }.toSet())
        assertTrue(none.filter { it.id != "android-1" }.none { it.online })
    }
}
