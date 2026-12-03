// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** PROTOCOL 25.1: meeting links, the `calendar_sync` body, its limits and filters, and the phone-link permission. */
class CalendarTest {
    private val t0 = 1_762_336_800_000L // 2025-11-05T10:00:00Z

    private fun row(
        id: Long = 1, begin: Long = t0 + 60_000, end: Long = begin + 15 * 60_000, title: String? = "Standup",
        location: String? = null, description: String? = null, allDay: Boolean = false, busy: Boolean = true,
        cancelled: Boolean = false, declined: Boolean = false,
    ) = CalendarSync.Row(id, begin, end, title, location, description, allDay, busy, cancelled, declined)

    @Test
    fun knownServicesWin() {
        assertEquals("https://meet.google.com/abc-defg-hij", MeetingLinks.find(null, "Join: https://example.com/x and https://meet.google.com/abc-defg-hij"))
        assertEquals("https://us02web.zoom.us/j/123?pwd=x", MeetingLinks.find("https://us02web.zoom.us/j/123?pwd=x", null))
        assertEquals("https://zoom.us/j/1", MeetingLinks.find(null, "https://zoom.us/j/1"))
        assertEquals("https://teams.microsoft.com/l/meetup-join/19%3a", MeetingLinks.find(null, "Click https://teams.microsoft.com/l/meetup-join/19%3a"))
        assertEquals("https://teams.live.com/meet/9", MeetingLinks.find(null, "https://teams.live.com/meet/9"))
        assertEquals("https://acme.webex.com/meet/bob", MeetingLinks.find(null, "https://acme.webex.com/meet/bob"))
        assertEquals("Zoom", MeetingLinks.service("https://us02web.zoom.us/j/1"))
        assertEquals("Google Meet", MeetingLinks.service("https://meet.google.com/x"))
        assertNull(MeetingLinks.service("https://notzoom.us.evil.com/j/1"))
        assertNull(MeetingLinks.service("https://meet.google.com@evil.com/x"))
    }

    @Test
    fun locationBeforeDescription() {
        assertEquals("https://meet.google.com/loc", MeetingLinks.find("https://meet.google.com/loc", "https://zoom.us/j/desc"))
        // A known service in the description beats a generic link in the location.
        assertEquals("https://zoom.us/j/desc", MeetingLinks.find("https://example.com/room", "https://zoom.us/j/desc"))
    }

    @Test
    fun genericHttpsFallback() {
        assertEquals("https://example.com/room", MeetingLinks.find("Room 4 https://example.com/room", "https://other.org"))
        assertEquals("https://other.org", MeetingLinks.find("Room 4", "see https://other.org."))
        assertNull(MeetingLinks.find("Room 4", "no links here"))
        assertNull(MeetingLinks.find(null, null))
    }

    @Test
    fun trailingPunctuationTrimmed() {
        assertEquals("https://meet.google.com/abc", MeetingLinks.find(null, "(https://meet.google.com/abc)."))
        assertEquals("https://zoom.us/j/1", MeetingLinks.find(null, "<a href=\"https://zoom.us/j/1\">join</a>"))
        assertEquals("https://zoom.us/j/1", MeetingLinks.find(null, "'https://zoom.us/j/1';"))
        assertEquals("https://zoom.us/j/1", MeetingLinks.find(null, "[https://zoom.us/j/1]:,"))
    }

    @Test
    fun httpNeverUsed() {
        assertNull(MeetingLinks.find("http://meet.google.com/abc", "http://zoom.us/j/1"))
        assertEquals("https://example.com", MeetingLinks.find("http://meet.google.com/abc", "https://example.com"))
    }

    @Test
    fun overlongLinksSkipped() {
        val long = "https://zoom.us/j/" + "a".repeat(500)
        assertNull(MeetingLinks.find(long, null))
        val ok = "https://zoom.us/j/" + "a".repeat(500 - 18)
        assertEquals(500, ok.length)
        assertEquals(ok, MeetingLinks.find(ok, null))
        assertEquals("https://example.com", MeetingLinks.find(long, "https://example.com"))
    }

    @Test
    fun bodyFieldsAndShape() {
        val b = CalendarSync.build(sequenceOf(row(id = 812, location = "Room 4", description = "https://meet.google.com/abc-defg-hij")), t0)
        val e = b.events.single()
        assertEquals("812:${t0 + 60_000}", e.id)
        assertEquals("Standup", e.title)
        assertEquals("2025-11-05T10:01:00Z", e.start)
        assertEquals("2025-11-05T10:16:00Z", e.end)
        assertEquals("Room 4", e.location)
        assertEquals("https://meet.google.com/abc-defg-hij", e.url)
        assertTrue(e.busy)
        assertEquals(SyncMsgs.stamp(t0), b.at)
        val m = Msgs.create(Msgs.CALENDAR_SYNC, "android-1", "Pixel", Msgs.ALL, b)
        assertEquals("calendar_sync", m.type)
        assertEquals(setOf("events", "at"), m.body.keys)
        assertEquals(b, m.bodyAs<CalendarSyncBody>())
        // Absent location / url are omitted, not null.
        val plain = encodeJson(CalendarSync.build(sequenceOf(row()), t0).events.single())
        assertFalse(plain.contains("location") || plain.contains("url"))
    }

    @Test
    fun limitsApplied() {
        val b = CalendarSync.build(sequenceOf(row(title = "x".repeat(300), location = "y".repeat(300)), row(id = 2, title = "  ")), t0)
        assertEquals(200, b.events[0].title.length)
        assertEquals(200, b.events[0].location!!.length)
        assertEquals("Busy", b.events[1].title)
        assertTrue(CalendarSync.idOf(row(id = Long.MAX_VALUE, begin = Long.MAX_VALUE)).length <= 64)
        val many = (1..150L).asSequence().map { row(id = it, begin = t0 + it * 60_000) }
        val capped = CalendarSync.build(many, t0)
        assertEquals(100, capped.events.size)
        assertEquals("1:${t0 + 60_000}", capped.events.first().id)
    }

    @Test
    fun filtersAndOrder() {
        val rows = sequenceOf(
            row(id = 1, begin = t0 + 3_600_000),
            row(id = 2, allDay = true),
            row(id = 3, cancelled = true),
            row(id = 4, declined = true),
            row(id = 5, begin = t0 - 3_600_000, end = t0 - 60_000), // ended
            row(id = 6, begin = t0 - 60_000, end = t0 + 60_000), // in progress: kept
            row(id = 7, begin = t0 + 60_000, end = t0 + 60_000), // zero length
            row(id = 8, busy = false),
            row(id = 8, busy = false), // the same instance twice
        )
        val b = CalendarSync.build(rows, t0)
        assertEquals(listOf("6", "8", "1"), b.events.map { it.id.substringBefore(':') })
        assertFalse(b.events[1].busy)
    }

    @Test
    fun calendarIsNotAcceptedFromPhones() {
        assertNull(PhoneTrust.msgPerm(Msgs.CALENDAR_SYNC))
        assertEquals(PhonePerm.MEDIA, PhoneTrust.msgPerm(Msgs.TIMER))
        assertEquals(PhonePerm.MEDIA, PhoneTrust.msgPerm(Msgs.FOCUS))
    }
}
