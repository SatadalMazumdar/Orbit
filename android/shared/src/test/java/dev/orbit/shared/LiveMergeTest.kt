// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertSame
import kotlin.test.assertTrue

class LiveMergeTest {
    private val t0 = "2026-11-04T10:00:00Z"
    private val t1 = "2026-11-04T10:00:05Z"
    private val self = Device(id = "android-1", name = "Pixel", kind = "phone", source = "self", online = true, updatedAt = t1)
    private val buds = Device(id = "acc:bt:AA", name = "Buds", kind = "earbuds", source = "accessory", parentId = "android-1",
        connected = true, online = true, updatedAt = t1)
    private val nas = Device(id = "x:01", name = "NAS", kind = "server", source = "manual", online = true)
    private val desk = Device(id = "desk", name = "Desk", kind = "pc", source = "agent", agent = true, online = true,
        network = NetInfo("ethernet", latencyMs = 4), updatedAt = t0)
    private val lap = Device(id = "lap", name = "Laptop", kind = "laptop", source = "agent", agent = true, online = true, updatedAt = t0)

    @Test fun liveListFromOnePcMergesWithTheOthers() {
        val current = Devices.mergeForPhone(self, listOf(buds),
            listOf(Devices.AgentReply("desk", listOf(desk.copy(source = "self"), lap), 4), Devices.AgentReply("lap", listOf(lap.copy(source = "self")))),
            extras = listOf(nas))
        // Desk's stream says: desk is shutting down (offline now), the laptop is unchanged
        val live = Devices.AgentReply("desk", listOf(desk.copy(source = "self", online = false, updatedAt = t1), lap), 4)
        val out = LiveMerge.devices(current, "android-1", listOf(live, Devices.AgentReply("lap", listOf(lap.copy(source = "self")))),
            paired = mapOf("desk" to "Desk", "lap" to "Laptop"), hidden = setOf("lap"))
        assertEquals(setOf("android-1", "acc:bt:AA", "x:01", "desk", "lap"), out.map { it.id }.toSet())
        assertFalse(out.single { it.id == "desk" }.online)
        assertEquals("agent", out.single { it.id == "desk" }.source)
        assertEquals(4, out.single { it.id == "desk" }.network?.latencyMs) // phone-measured latency kept
        assertTrue(out.single { it.id == "lap" }.hidden)
        assertEquals(buds, out.single { it.id == "acc:bt:AA" }) // own accessories untouched
        assertEquals("Pixel", out.first().name)
    }

    @Test fun pairedPcWithoutAnyListStaysAsOfflinePlaceholder() {
        val current = listOf(self, desk)
        val out = LiveMerge.devices(current, "android-1", emptyList(), paired = mapOf("desk" to "Desk"), hidden = emptySet())
        val d = out.single { it.id == "desk" }
        assertFalse(d.online); assertEquals("Desk", d.name)
    }

    @Test fun noSelfRowYetKeepsCurrent() {
        val current = listOf(desk)
        assertSame(current, LiveMerge.devices(current, "android-1", emptyList(), emptyMap(), emptySet()))
    }
}
