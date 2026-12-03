// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import dev.orbit.shared.Actions
import dev.orbit.shared.AgentItem
import dev.orbit.shared.AgentMsg
import dev.orbit.shared.Battery
import dev.orbit.shared.Device
import dev.orbit.shared.Media
import dev.orbit.shared.MediaControl
import dev.orbit.shared.PendingAction
import dev.orbit.shared.WakeInfo
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The glance home's choices (HomeGlance): status line, hero PC and buttons, players, "Needs you". */
class HomeGlanceTest {
    private val self = Device("android-me", "Pixel", "phone", source = "self", online = true)
    private fun pc(id: String, name: String, online: Boolean = true, actions: List<String> = listOf(Actions.LOCK, Actions.SLEEP), caps: List<String> = emptyList()) =
        Device(id, name, "pc", agent = true, online = online, actions = actions, caps = caps)

    @Test fun greetingFollowsTheDay() {
        assertEquals("Good morning", HomeGlance.greeting(7))
        assertEquals("Good afternoon", HomeGlance.greeting(13))
        assertEquals("Good evening", HomeGlance.greeting(20))
        assertEquals("Good evening", HomeGlance.greeting(2))
    }

    @Test fun statusSaysWhatIsOffline() {
        val r = pc("r", "R")
        val desk = pc("d", "Desk")
        val tv = Device("tv", "TV", "tv", online = true)
        assertEquals("Pair a PC to get started", HomeGlance.status(listOf(self), self.id, noPcs = true, loading = false).text)
        assertEquals("Checking your devices…", HomeGlance.status(listOf(self), self.id, noPcs = false, loading = true).text)
        assertEquals("No other devices yet", HomeGlance.status(listOf(self), self.id, false, false).text)
        HomeGlance.status(listOf(self, r), self.id, false, false).let {
            assertEquals("R is connected", it.text); assertEquals(HomeGlance.Tone.Good, it.tone)
        }
        assertEquals("All 3 devices connected", HomeGlance.status(listOf(self, r, desk, tv), self.id, false, false).text)
        HomeGlance.status(listOf(self, r.copy(online = false), desk, tv), self.id, false, false).let {
            assertEquals("R is offline", it.text); assertEquals(HomeGlance.Tone.Warn, it.tone)
        }
        assertEquals("R and Desk are offline", HomeGlance.status(listOf(r.copy(online = false), desk.copy(online = false), tv), self.id, false, false).text)
        assertEquals("None of your devices answer", HomeGlance.status(listOf(r.copy(online = false), desk.copy(online = false)), self.id, false, false).text)
        val four = listOf("a", "b", "c").map { pc(it, it.uppercase(), online = false) } + tv
        assertEquals("3 devices are offline", HomeGlance.status(four, self.id, false, false).text)
    }

    @Test fun accessoriesAndHiddenDevicesDontMakeTheStatusWarn() {
        val buds = Device("acc:buds", "Buds", "earbuds", parentId = self.id, online = false)
        val hidden = pc("h", "Old", online = false).copy(hidden = true)
        assertEquals(HomeGlance.Tone.Good, HomeGlance.status(listOf(self, pc("r", "R"), buds, hidden), self.id, false, false).tone)
    }

    @Test fun heroIsTheFirstOnlinePcElseTheFirstPc() {
        val a = pc("a", "A", online = false)
        val b = pc("b", "B")
        assertEquals("b", HomeGlance.hero(listOf(self, a, b))?.id)
        assertEquals("a", HomeGlance.hero(listOf(self, a))?.id)
        assertNull(HomeGlance.hero(listOf(self)))
        assertNull(HomeGlance.hero(listOf(b.copy(hidden = true))))
        assertEquals(listOf(self.id, "a"), HomeGlance.others(listOf(self, a, b), "b").map { it.id })
    }

    @Test fun heroActionsAreWhatThePcCanRunNow() {
        // A PC that can't take files / text (caps without "send"): four power / screen buttons.
        val full = pc("r", "R", actions = listOf(Actions.SHUTDOWN, Actions.LOCK, Actions.SLEEP, Actions.SCREEN_OFF, Actions.SCREEN), caps = listOf(Caps.POWER, Caps.SCREEN))
        assertEquals(listOf(Actions.LOCK, Actions.SLEEP, Actions.SCREEN_OFF, Actions.SCREEN), HomeGlance.heroActions(full))
        val sends = full.copy(caps = listOf(Caps.POWER, Caps.SEND, Caps.SCREEN))
        assertEquals(listOf(Actions.LOCK, Actions.SLEEP, Actions.SCREEN_OFF, HomeGlance.CLIPBOARD), HomeGlance.heroActions(sends))
        assertEquals(listOf(Actions.WAKE), HomeGlance.heroActions(full.copy(online = false, wake = WakeInfo(mac = "aa:bb:cc:dd:ee:ff"))))
        assertEquals(emptyList<String>(), HomeGlance.heroActions(full.copy(online = false)))
    }

    @Test fun playersShowWhatPlaysElseThePausedOne() {
        val playing = Media(state = MediaControl.PLAYING)
        val paused = Media(state = MediaControl.PAUSED)
        val a = pc("a", "A").copy(media = paused)
        val b = pc("b", "B").copy(media = playing)
        assertEquals(listOf("b"), HomeGlance.nowPlaying(listOf(b, a)).map { it.id })
        assertEquals(listOf("a"), HomeGlance.nowPlaying(listOf(a)).map { it.id })
        assertTrue(HomeGlance.nowPlaying(emptyList()).isEmpty())
    }

    @Test fun attentionListsWhatNeedsTheUserInOrder() {
        val q = AgentItem("r", "R", AgentMsg("1", kind = AgentMsg.QUESTION, title = "Deploy?", state = AgentMsg.OPEN))
        val shutting = pc("r", "R").copy(pending = PendingAction(Actions.SHUTDOWN, "2026-11-28T22:00:00Z"))
        val buds = Device("acc:buds", "Buds", "earbuds", parentId = self.id, online = false)
        val watch = Device("watch", "Watch", "watch", online = true, battery = Battery(9))
        val charging = Device("tab", "Tab", "tablet", online = true, battery = Battery(5, charging = true))
        val selfLow = self.copy(battery = Battery(4))
        val items = HomeGlance.attention(listOf(selfLow, shutting, buds, watch, charging), self.id, listOf(q, q), setOf(buds.id))
        assertEquals(listOf("questions", "pending:r", "left:acc:buds", "battery:watch"), items.map { it.key })
        assertEquals(2, (items[0] as HomeGlance.Attention.Questions).count)
        assertTrue(HomeGlance.attention(listOf(self, pc("r", "R")), self.id, emptyList(), emptySet()).isEmpty())
    }

    @Test fun aPendingActionOnAnOfflinePcIsNotShown() {
        val gone = pc("r", "R", online = false).copy(pending = PendingAction(Actions.SHUTDOWN))
        assertTrue(HomeGlance.attention(listOf(gone), self.id, emptyList(), emptySet()).isEmpty())
    }

    // ---- Home styles ----

    @Test fun topDevicesLeaveOutThisPhoneAndPutAccessoriesLast() {
        val buds = Device("acc:buds", "Buds", "earbuds", parentId = self.id, online = true)
        val hidden = pc("h", "Old").copy(hidden = true)
        val list = HomeGlance.topDevices(listOf(buds, self, pc("r", "R"), hidden, pc("d", "Desk")), self.id)
        assertEquals(listOf("r", "d", "acc:buds"), list.map { it.id })
    }

    @Test fun summaryCountsDevicesAndOnlineLikeTheStatusLine() {
        val buds = Device("acc:buds", "Buds", "earbuds", parentId = self.id, online = true)
        val tv = Device("tv", "TV", "tv", online = false)
        HomeGlance.summary(listOf(self, pc("r", "R"), pc("d", "Desk"), tv, buds), self.id, false, false).let {
            assertEquals(3, it.count); assertEquals(2, it.online); assertEquals(1, it.accessories)
            assertEquals("3 devices", it.headline)
            assertEquals("2 online · 1 accessory", it.detail)
            assertEquals("2 of 3 online", it.centre)
        }
        assertEquals("All online", HomeGlance.summary(listOf(self, pc("r", "R"), pc("d", "Desk")), self.id, false, false).detail)
        assertEquals("All offline", HomeGlance.summary(listOf(pc("r", "R", false), pc("d", "Desk", false)), self.id, false, false).detail)
        HomeGlance.summary(listOf(self, pc("r", "R")), self.id, false, false).let {
            assertEquals("1 device", it.headline); assertEquals("Online", it.detail)
        }
        HomeGlance.summary(listOf(self), self.id, noPcs = true, loading = false).let {
            assertEquals(0, it.count); assertEquals("Pair a PC to get started", it.centre)
        }
        assertEquals("Checking your devices…", HomeGlance.summary(listOf(self), self.id, false, loading = true).detail)
    }

    @Test fun overflowKeepsOneSlotForMore() {
        HomeGlance.overflow(3).let { assertEquals(3, it.shown); assertEquals(0, it.more); assertEquals(3, it.slots) }
        HomeGlance.overflow(10).let { assertEquals(10, it.shown); assertEquals(0, it.more) }
        HomeGlance.overflow(14).let { assertEquals(9, it.shown); assertEquals(5, it.more); assertEquals(10, it.slots) }
        assertEquals(0, HomeGlance.overflow(0).slots)
    }

    @Test fun ringPointsStartAtTheTopAndGoClockwise() {
        val four = HomeGlance.ringPoints(4)
        fun near(e: Pair<Float, Float>, a: Pair<Float, Float>) {
            assertEquals(e.first, a.first, 1e-4f); assertEquals(e.second, a.second, 1e-4f)
        }
        near(0f to -1f, four[0]) // 12 o'clock (y grows downward)
        near(1f to 0f, four[1]) // 3 o'clock
        near(0f to 1f, four[2])
        near(-1f to 0f, four[3])
        assertEquals(1, HomeGlance.ringPoints(1).size)
    }

    @Test fun ringBubblesShrinkWithMoreDevicesAndNeverTouch() {
        val one = HomeGlance.ringGeometry(340f, 1, 18f)
        val ten = HomeGlance.ringGeometry(340f, 10, 18f)
        assertEquals(HomeGlance.BUBBLE_MAX, one.bubble, 0.01f)
        assertTrue(ten.bubble < one.bubble && ten.bubble >= HomeGlance.BUBBLE_MIN)
        assertTrue(one.fits && ten.fits)
        // Neighbouring centres are at least one bubble + label apart.
        val chord = 2 * ten.radius * kotlin.math.sin(Math.PI / 10).toFloat()
        assertTrue(chord >= ten.bubble + 18f)
        // Everything stays inside the square.
        assertTrue(ten.radius + (ten.bubble + 18f) / 2 <= 170.01f)
        assertTrue(ten.centre <= HomeGlance.CENTRE_MAX)
    }

    @Test fun ringFallsBackWhenItCantFit() {
        assertTrue(HomeGlance.ringFits(392f, 520f, 1f, 6))
        assertFalse(HomeGlance.ringFits(392f, 520f, 1.6f, 6)) // big fonts
        assertFalse(HomeGlance.ringFits(300f, 520f, 1f, 6)) // narrow
        assertFalse(HomeGlance.ringFits(392f, 200f, 1f, 6)) // short (banners took the room)
        assertFalse(HomeGlance.ringFits(340f, 340f, 1.3f, 10)) // too many bubbles for the space
    }

    @Test fun badgeCountsWhatIsOnEachDevice() {
        val q = AgentItem("r", "R", AgentMsg("1", kind = AgentMsg.QUESTION, title = "Deploy?", state = AgentMsg.OPEN))
        val q2 = AgentItem("r", "R", AgentMsg("2", kind = AgentMsg.QUESTION, title = "Merge?", state = AgentMsg.OPEN))
        val other = AgentItem("d", "Desk", AgentMsg("3", kind = AgentMsg.QUESTION, title = "?", state = AgentMsg.OPEN))
        val r = pc("r", "R").copy(pending = PendingAction(Actions.SHUTDOWN), battery = Battery(9))
        HomeGlance.badge(r, self.id, listOf(q, q2, other), emptySet()).let {
            assertEquals(4, it.count)
            assertEquals(listOf("2 agent questions", "Shutting down", "Low battery"), it.labels)
        }
        val buds = Device("acc:buds", "Buds", "earbuds", parentId = self.id, online = false, battery = Battery(5))
        HomeGlance.badge(buds, self.id, emptyList(), setOf(buds.id)).let {
            assertEquals(1, it.count); assertEquals(listOf("Left behind"), it.labels)
        }
        assertEquals(0, HomeGlance.badge(pc("d", "Desk", online = false).copy(pending = PendingAction(Actions.SLEEP)), self.id, emptyList(), emptySet()).count)
        assertEquals(0, HomeGlance.badge(pc("t", "Tab").copy(battery = Battery(5, charging = true)), self.id, emptyList(), emptySet()).count)
    }

    @Test fun deviceDescriptionSaysChargingOnlyWhileHere() {
        val tab = Device("tab", "Tab", "tablet", online = true, battery = Battery(62, charging = true))
        assertEquals("Tab, online, 62 percent, Charging", HomeGlance.deviceDescription(tab))
        assertEquals("Tab, offline, 62 percent", HomeGlance.deviceDescription(tab.copy(online = false)))
        assertEquals("R, online, plugged in", HomeGlance.deviceDescription(pc("r", "R")))
    }
}
