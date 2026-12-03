// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class QuickTest {
    private val desk = Device("a1", "Desk PC", "pc", source = "agent", agent = true, online = true, powerSaver = true,
        actions = listOf("shutdown", "restart", "lock", "ring", "power_saver_on", "power_saver_off", "custom:steam", "screen"),
        customActions = listOf(CustomAction("steam", "Steam")))
    private val laptop = Device("a2", "Laptop", "laptop", source = "agent", agent = true, online = true, powerSaver = false,
        actions = listOf("lock", "logoff", "power_saver_on", "power_saver_off"))
    private val off = Device("a3", "Media PC", "pc", source = "agent", agent = true, online = false, wake = WakeInfo("AA:BB:CC:DD:EE:FF"), actions = listOf("lock"))
    private val buds = Device("acc:bt:AA:BB", "Buds", "earbuds", source = "accessory", parentId = "android-1", online = true, actions = listOf("ring", "ring_stop"))
    private val night = Scene("s:9", "Good night", "moon", listOf(SceneStep("a1", "shutdown")))
    private val devices = listOf(desk, laptop, off, buds)

    @Test fun roundTrip() {
        val all = listOf(
            QuickAction.OnDevice("acc:bt:AA:BB", Actions.RING), QuickAction.OnDevice("a1", "custom:steam"),
            QuickAction.AllPcs(Actions.LOCK), QuickAction.RunScene("s:9"), QuickAction.SendClipboard,
        )
        all.forEach { assertEquals(it, Quick.parse(it.id), it.id) }
        assertEquals("dev:ring:acc:bt:AA:BB", all[0].id)
        assertNull(Quick.parse("dev:ring:"))
        assertNull(Quick.parse("dev::a1"))
        assertNull(Quick.parse("all:"))
        assertNull(Quick.parse("bogus"))
        assertNull(Quick.parse(""))
    }

    @Test fun defaultsRingMainPcAndSkipMissingScene() {
        assertEquals(listOf("dev:ring:a1", "all:lock", "scene:s:9", "all:power_saver", "clip"), Quick.defaults(listOf(night), "a1"))
        assertEquals(listOf("all:lock", "all:power_saver", "clip"), Quick.defaults(emptyList(), null))
        // The user's own list wins, de-duplicated, unknown entries dropped.
        assertEquals(listOf(QuickAction.SendClipboard), Quick.effective(listOf("clip", "clip", "nope"), emptyList(), "a1"))
        assertEquals(emptyList(), Quick.effective(emptyList(), listOf(night), "a1"))
    }

    @Test fun targetsAndPowerSaverToggle() {
        assertEquals(listOf("a1" to "lock", "a2" to "lock"), Quick.targets(QuickAction.AllPcs(Actions.LOCK), devices))
        // Mixed state → turn on everywhere; all on → turn off.
        assertEquals(listOf("a1" to "power_saver_on", "a2" to "power_saver_on"), Quick.targets(QuickAction.AllPcs(Actions.POWER_SAVER), devices))
        val allOn = devices.map { it.copy(powerSaver = true) }
        assertEquals(listOf("a1" to "power_saver_off", "a2" to "power_saver_off"), Quick.targets(QuickAction.AllPcs(Actions.POWER_SAVER), allOn))
        assertEquals(listOf("a1" to "power_saver_off"), Quick.targets(QuickAction.OnDevice("a1", Actions.POWER_SAVER), devices))
        assertEquals(emptyList(), Quick.targets(QuickAction.OnDevice("gone", Actions.LOCK), devices))
        assertEquals(emptyList(), Quick.targets(QuickAction.RunScene("s:9"), devices))
    }

    @Test fun describeFlags() {
        val sd = Quick.describe(QuickAction.OnDevice("a1", Actions.SHUTDOWN), devices, emptyList())
        assertTrue(sd.undoable); assertFalse(sd.hold); assertEquals("Shut down Desk PC", sd.name)
        val lo = Quick.describe(QuickAction.OnDevice("a2", Actions.LOGOFF), devices, emptyList())
        assertTrue(lo.hold); assertFalse(lo.undoable)
        val sc = Quick.describe(QuickAction.RunScene("s:9"), devices, listOf(night))
        assertTrue(sc.hold); assertEquals("Good night", sc.title)
        assertFalse(Quick.describe(QuickAction.RunScene("s:x"), devices, listOf(night)).available)
        assertEquals("Steam", Quick.describe(QuickAction.OnDevice("a1", "custom:steam"), devices, emptyList()).title)
        assertTrue(Quick.describe(QuickAction.OnDevice("a1", Actions.SCREEN), devices, emptyList()).needsUi)
        assertFalse(Quick.describe(QuickAction.OnDevice("a3", Actions.LOCK), devices, emptyList()).available, "offline")
        assertTrue(Quick.describe(QuickAction.OnDevice("a3", Actions.WAKE), devices, emptyList()).available)
        assertEquals("Lock all PCs", Quick.describe(QuickAction.AllPcs(Actions.LOCK), devices, emptyList()).title)
        assertEquals("2 PCs", Quick.describe(QuickAction.AllPcs(Actions.LOCK), devices, emptyList()).subtitle)
    }

    @Test fun aliases() {
        assertEquals(QuickAction.OnDevice("a1", Actions.LOCK), Quick.alias(Quick.ALIAS_LOCK_PC, emptyList(), "a1"))
        assertEquals(QuickAction.RunScene("s:9"), Quick.alias(Quick.ALIAS_GOODNIGHT, listOf(night), "a1"))
        assertNull(Quick.alias(Quick.ALIAS_GOODNIGHT, emptyList(), "a1"))
        assertNull(Quick.alias(Quick.ALIAS_RING_PC, emptyList(), null))
        val other = Scene("s:2", "Movie")
        assertEquals(QuickAction.RunScene("s:2"), Quick.alias(Quick.ALIAS_FAVOURITE_SCENE, listOf(night, other), "a1", listOf(QuickAction.RunScene("s:2"))))
        assertEquals(QuickAction.RunScene("s:9"), Quick.alias(Quick.ALIAS_FAVOURITE_SCENE, listOf(other, night), "a1"))
        assertEquals(QuickAction.SendClipboard, Quick.alias(Quick.ALIAS_CLIP, emptyList(), null))
        assertEquals(QuickAction.AllPcs("lock"), Quick.alias("all:lock", emptyList(), null))
    }

    @Test fun candidatesAndDeviceActions() {
        assertEquals(listOf("shutdown", "restart", "lock", "ring", "screen", "touchpad", "power_saver", "custom:steam"), Quick.deviceActions(desk))
        assertEquals(listOf("lock", "wake"), Quick.deviceActions(off))
        val groups = Quick.candidates(devices, listOf(night)).toMap()
        assertEquals(listOf("clip", "all:lock", "all:power_saver"), groups.getValue("General").map { it.id })
        assertEquals(listOf("scene:s:9"), groups.getValue("Scenes").map { it.id })
        assertEquals(listOf("dev:ring:acc:bt:AA:BB"), groups.getValue("Buds").map { it.id })
    }
}
