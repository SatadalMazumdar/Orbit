// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** docs/SYNC.md §3: message shapes, ordering (newest `at`, skew clamp), echo suppression, play-starts, dedupe, picker. */
class SyncTest {
    private val t0 = 1_762_000_000_000L

    @Test
    fun typeStringsMatchTheSpec() {
        assertEquals("sync_settings", SyncMsgs.SYNC_SETTINGS)
        assertEquals("media_sync", SyncMsgs.MEDIA_SYNC)
        assertEquals("dnd_sync", SyncMsgs.DND_SYNC)
    }

    @Test
    fun bodiesRoundTripWithSpecFieldNames() {
        val m = Msgs.create(SyncMsgs.MEDIA_SYNC, "android-1", "Pixel", Msgs.ALL, MediaSyncBody("android-1", "Spotify", "Song", SyncMsgs.stamp(t0)))
        assertEquals(setOf("device", "app", "title", "at"), m.body.keys)
        assertEquals(MediaSyncBody("android-1", "Spotify", "Song", SyncMsgs.stamp(t0)), m.bodyAs<MediaSyncBody>())
        val wire = encodeJson(m)
        assertEquals(m, decodeJsonOrNull<Msg>(wire))

        val d = Msgs.create(SyncMsgs.DND_SYNC, "pc-1", "Desk", Msgs.ALL, DndSyncBody(true, "pc-1", SyncMsgs.stamp(t0)))
        assertTrue(d.body["on"]!!.jsonPrimitive.boolean)
        assertEquals(DndSyncBody(true, "pc-1", SyncMsgs.stamp(t0)), d.bodyAs<DndSyncBody>())

        val s = Msgs.create(SyncMsgs.SYNC_SETTINGS, "pc-1", "Desk", Msgs.ALL, SyncSettingsBody(media = true, dnd = false, at = SyncMsgs.stamp(t0)))
        assertEquals(setOf("media", "dnd", "at"), s.body.keys)
        assertEquals(SyncSettingsBody(true, false, SyncMsgs.stamp(t0)), s.bodyAs<SyncSettingsBody>())
    }

    @Test
    fun decodesWhatAGoAgentSends() {
        // Optional fields missing, whole-second RFC3339 with Z, unknown keys ignored.
        val b = decodeJsonOrNull<MediaSyncBody>("""{"device":"pc-1","at":"2026-11-04T10:00:00Z","extra":1}""")
        assertNotNull(b)
        assertNull(b.app)
        assertTrue(SyncMsgs.valid(b))
        assertEquals(Times.parse("2026-11-04T10:00:00Z")!!.toEpochMilli(), SyncMsgs.atMs(b.at, Long.MAX_VALUE / 2))
        assertFalse(SyncMsgs.valid(MediaSyncBody(device = "", at = "x")))
        assertFalse(SyncMsgs.valid(DndSyncBody(true, "pc", "")))
        assertFalse(SyncMsgs.valid(SyncSettingsBody(true, true, "")))
    }

    @Test
    fun stampKeepsMilliseconds() {
        val s = SyncMsgs.stamp(t0 + 123)
        assertEquals(t0 + 123, Times.parse(s)!!.toEpochMilli())
        assertTrue(s.endsWith("Z"))
    }

    @Test
    fun futureAtIsClampedBeyondSkew() {
        val now = t0
        assertEquals(now + 1_500, SyncMsgs.atMs(SyncMsgs.stamp(now + 1_500), now)) // within 2 s: kept
        assertEquals(now, SyncMsgs.atMs(SyncMsgs.stamp(now + 60_000), now)) // a fast clock can't win forever
        assertNull(SyncMsgs.atMs("not a time", now))
        assertNull(SyncMsgs.atMs(null, now))
    }

    @Test
    fun newestSettingsWin() {
        assertTrue(SyncMsgs.newer(0, t0))
        assertTrue(SyncMsgs.newer(t0, t0 + 1))
        assertFalse(SyncMsgs.newer(t0, t0)) // a replay of the same change does nothing
        assertFalse(SyncMsgs.newer(t0 + 1, t0))
    }

    @Test
    fun pauseOnlyWhatStartedEarlier() {
        assertTrue(SyncMsgs.shouldPause(true, t0, t0 + 1))
        assertFalse(SyncMsgs.shouldPause(true, t0 + 1, t0)) // started after the other device: ignore the older one
        assertFalse(SyncMsgs.shouldPause(true, t0, t0)) // same instant: nobody wins, nobody pauses
        assertFalse(SyncMsgs.shouldPause(false, t0, t0 + 1)) // nothing plays here: nothing to do (never resumes)
        assertTrue(SyncMsgs.shouldPause(true, null, t0)) // was playing before Orbit watched
    }

    @Test
    fun playStarts() {
        val spotify = PlaySnap("com.spotify", true)
        assertTrue(PlayStarts.isStart(null, spotify))
        assertTrue(PlayStarts.isStart(PlaySnap("com.spotify", false), spotify))
        assertTrue(PlayStarts.isStart(PlaySnap(null, false), spotify))
        assertTrue(PlayStarts.isStart(PlaySnap("com.youtube", true), spotify)) // another app took over
        assertFalse(PlayStarts.isStart(spotify, spotify)) // next track, same app
        assertFalse(PlayStarts.isStart(spotify, PlaySnap("com.spotify", false))) // pauses never are
        assertFalse(PlayStarts.isStart(spotify, null))
    }

    @Test
    fun echoGuardWindow() {
        val g = EchoGuard()
        assertFalse(g.active("dnd", t0))
        g.mark("dnd", t0)
        assertTrue(g.active("dnd", t0 + 1))
        assertTrue(g.active("dnd", t0 + SyncMsgs.ECHO_MS - 1))
        assertFalse(g.active("media", t0 + 1)) // per key
        assertFalse(g.active("dnd", t0 + SyncMsgs.ECHO_MS))
        assertFalse(g.active("dnd", t0 + 1)) // expired entries are forgotten
        g.mark("dnd", t0 + 10)
        g.mark("dnd", t0 + 4_000) // a second change extends it
        assertTrue(g.active("dnd", t0 + 8_000))
    }

    @Test
    fun dedupeById() {
        val s = SeenIds(3, listOf("a", "", "b"))
        assertFalse(s.add("a")) // persisted ids survive a restart
        assertTrue(s.add("c"))
        assertFalse(s.add("c")) // the same Msg via the PC relay and the phone link: handled once
        assertTrue(s.add("d")) // over the cap: the oldest goes
        assertEquals(listOf("b", "c", "d"), s.ids())
        assertTrue(s.add("a"))
    }

    @Test
    fun phonesAcceptSyncMsgsFromFullAndControlOnly() {
        for (t in SyncMsgs.TYPES) assertEquals(PhonePerm.MEDIA, PhoneTrust.msgPerm(t))
        assertEquals(Decision.ALLOW, PhoneTrust.decideSync(PhoneTrust.FULL))
        assertEquals(Decision.ALLOW, PhoneTrust.decideSync(PhoneTrust.CONTROL))
        assertEquals(Decision.DENY, PhoneTrust.decideSync(PhoneTrust.ASK)) // never a prompt for background sync
    }

    private fun dev(id: String, state: String?, hidden: Boolean = false, parent: String? = null) =
        Device(id = id, name = id, hidden = hidden, parentId = parent, media = state?.let { Media(app = "App", title = "T-$id", state = it) })

    @Test
    fun pickerShowsTheNewestStartAndLingers() {
        val p = OtherMediaPicker()
        val self = "me"
        // This phone and hidden devices never show.
        assertNull(p.update(listOf(dev(self, MediaControl.PLAYING), dev("hid", MediaControl.PLAYING, hidden = true)), self, t0).first)
        // PC starts.
        assertEquals("pc", p.update(listOf(dev("pc", MediaControl.PLAYING)), self, t0 + 1).first?.device?.id)
        // Laptop starts later while PC still plays → laptop.
        assertEquals("lap", p.update(listOf(dev("pc", MediaControl.PLAYING), dev("lap", MediaControl.PLAYING)), self, t0 + 2).first?.device?.id)
        // Laptop pauses → PC is the one still playing.
        assertEquals("pc", p.update(listOf(dev("pc", MediaControl.PLAYING), dev("lap", MediaControl.PAUSED)), self, t0 + 3).first?.device?.id)
        // Everything paused: PC stays (paused) for 30 s, with a timer for the end.
        val (pick, end) = p.update(listOf(dev("pc", MediaControl.PAUSED), dev("lap", MediaControl.PAUSED)), self, t0 + 4)
        assertEquals("pc", pick?.device?.id)
        assertFalse(pick!!.media.playing)
        assertEquals(t0 + 4 + SyncMsgs.OTHER_MEDIA_LINGER_MS, end)
        assertEquals("pc", p.update(listOf(dev("pc", MediaControl.PAUSED)), self, t0 + 20_000).first?.device?.id)
        assertNull(p.update(listOf(dev("pc", MediaControl.PAUSED)), self, t0 + 4 + SyncMsgs.OTHER_MEDIA_LINGER_MS).first)
        // Resuming starts it over.
        assertEquals("lap", p.update(listOf(dev("pc", MediaControl.PAUSED), dev("lap", MediaControl.PLAYING)), self, t0 + 60_000).first?.device?.id)
    }

    @Test
    fun pickerDropsADeviceThatWentAway() {
        val p = OtherMediaPicker()
        p.update(listOf(dev("pc", MediaControl.PLAYING)), "me", t0)
        assertNull(p.update(listOf(dev("pc", null)), "me", t0 + 1).first)
        assertNull(p.update(emptyList(), "me", t0 + 2).first)
    }

    @Test
    fun dndIsFlatAndLenient() {
        val r = Report(id = "android-1", name = "Pixel", dnd = true, dndSettable = false)
        val wire = encodeJson(r)
        assertTrue(""""dnd":true""" in wire && """"dndSettable":false""" in wire, wire)
        assertEquals(r, decodeJsonOrNull<Report>(wire))
        assertFalse(""""dnd":""" in encodeJson(Report(id = "a", name = "b"))) // omitted when unknown
        val pc = decodeJsonOrNull<Device>("""{"id":"pc","dnd":true,"dndSettable":false,"dndFollowing":"Pixel"}""")!!
        assertEquals(true, pc.dnd)
        assertEquals(false, pc.dndSettable)
        assertEquals("Pixel", pc.dndFollowing)
        assertEquals(false, decodeJsonOrNull<Device>("""{"id":"p","dnd":false}""")!!.dnd)
        // An object from an interim agent build reads as its `on`.
        assertEquals(true, decodeJsonOrNull<Device>("""{"id":"p","dnd":{"on":true,"settable":true}}""")!!.dnd)
        assertEquals(false, decodeJsonOrNull<Status>("""{"id":"pc","dnd":{"on":false}}""")!!.dnd)
        assertNull(decodeJsonOrNull<Device>("""{"id":"p","dnd":null}""")!!.dnd)
        assertNull(decodeJsonOrNull<Device>("""{"id":"p"}""")!!.dnd)
        assertEquals(DndSetBody(true), Msgs.create(SyncMsgs.DND_SET, "pc", "Desk", "android-1", DndSetBody(true)).bodyAs<DndSetBody>())
        assertNull(PhoneTrust.msgPerm(SyncMsgs.DND_SET)) // PC dashboards only, never straight from a phone
    }

    @Test
    fun dndSyncOlderThanTheLastChangeIsIgnored() {
        assertTrue(SyncMsgs.dndApplies(null, t0))
        assertTrue(SyncMsgs.dndApplies(t0, t0))
        assertTrue(SyncMsgs.dndApplies(t0, t0 + 1))
        assertFalse(SyncMsgs.dndApplies(t0 + 1, t0))
    }
}
