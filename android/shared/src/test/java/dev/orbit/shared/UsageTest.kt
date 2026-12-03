// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class UsageTest {
    private val day = 24 * 3600 * 1000L
    private val now = 100 * day
    private val desk = Device("a1", "Desk PC", "pc", source = "agent", agent = true, online = true)
    private val laptop = Device("a2", "Laptop", "laptop", source = "agent", agent = true, online = false)
    private val all = listOf(Actions.SHUTDOWN, Actions.RESTART, Actions.SLEEP, Actions.LOCK, Actions.SCREEN_OFF, Actions.MUTE, Actions.RING)

    @Test fun recordCountsAndKeys() {
        var s = emptyMap<String, UsageStat>()
        s = Usage.record(s, Usage.key("acc:bt:AA|x", "ring"), 5)
        s = Usage.record(s, Usage.key("acc:bt:AA|x", "ring"), 9)
        assertEquals(UsageStat(2, 9), s.getValue("acc:bt:AA|x|ring"))
        assertEquals("acc:bt:AA|x", Usage.deviceOf("acc:bt:AA|x|ring"))
        assertEquals("ring", Usage.actionOf("acc:bt:AA|x|ring"))
    }

    @Test fun recencyDecay() {
        assertEquals(4.0, Usage.score(UsageStat(4, now), now), 1e-9)
        assertEquals(2.0, Usage.score(UsageStat(4, now - 14 * day), now), 1e-9)
        assertEquals(0.0, Usage.score(null, now), 1e-9)
        // Future timestamps (clock change) count as now.
        assertEquals(1.0, Usage.score(UsageStat(1, now + day), now), 1e-9)
    }

    @Test fun pruneKeepsBest() {
        var s = (1..Usage.MAX_ENTRIES).associate { "d$it|lock" to UsageStat(it, now) }
        s = Usage.record(s, "new|lock", now)
        assertEquals(Usage.MAX_ENTRIES, s.size)
        assertNull(s["d1|lock"], "lowest score dropped")
        assertTrue("new|lock" in s || "d2|lock" in s)
    }

    @Test fun inlineDefaultsSkipDestructive() {
        assertEquals(listOf(Actions.LOCK, Actions.SLEEP, Actions.RING), Usage.topActions(desk, all, emptyMap(), emptyList(), now))
        assertEquals(listOf(Actions.LOCK), Usage.topActions(desk, listOf(Actions.SHUTDOWN, Actions.LOCK), emptyMap(), emptyList(), now))
    }

    @Test fun usageThenPinsWin() {
        val stats = mapOf(
            Usage.key("a1", Actions.MUTE) to UsageStat(5, now),
            Usage.key("a1", Actions.SHUTDOWN) to UsageStat(3, now),
            Usage.key("a1", Actions.SCREEN_OFF) to UsageStat(9, now - 60 * day), // old: ~0.5
            Usage.key("a2", Actions.RESTART) to UsageStat(50, now), // other device
        )
        assertEquals(listOf(Actions.MUTE, Actions.SHUTDOWN, Actions.SCREEN_OFF), Usage.topActions(desk, all, stats, emptyList(), now))
        assertEquals(listOf(Actions.RESTART, Actions.MUTE, Actions.SHUTDOWN), Usage.topActions(desk, all, stats, listOf(Actions.RESTART, "gone"), now))
        assertEquals(listOf(Actions.MUTE, Actions.SHUTDOWN), Usage.topActions(desk, all, stats, emptyList(), now, n = 2))
    }

    @Test fun mainPc() {
        assertEquals("a1", Usage.mainPc(listOf(laptop, desk), emptyMap(), listOf("a2", "a1"), now), "online first")
        val stats = mapOf(Usage.key("a2", Actions.LOCK) to UsageStat(3, now))
        assertEquals("a2", Usage.mainPc(listOf(desk, laptop), stats, listOf("a1", "a2"), now), "most used")
        assertEquals("a2", Usage.mainPc(listOf(desk.copy(online = false), laptop), emptyMap(), listOf("a2", "a1"), now), "pairing order")
        assertNull(Usage.mainPc(listOf(Device("android-1", "Pixel", "phone", source = "self", online = true)), emptyMap(), emptyList(), now))
    }
}
