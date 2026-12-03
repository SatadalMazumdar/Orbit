// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class ContactsTest {
    private fun row(id: String, name: String, number: String, label: String = "Mobile", starred: Boolean = false) =
        Contacts.Row(id, name, starred, number, label)

    @Test fun mergeGroupsDedupesAndDropsEmpty() {
        val out = Contacts.merge(sequenceOf(
            row("1", "Ana", "+1 555-0100", starred = true),
            row("2", "Bob", " "),
            row("1", "Ana", "+15550100", "Work"),
            row("1", "Ana", "555 0199", "Work"),
            row("3", "", "123"),
        ))
        assertEquals(listOf("1", "3"), out.map { it.id })
        assertTrue(out[0].starred)
        assertEquals(listOf(ContactNumber("+1 555-0100", "Mobile"), ContactNumber("555 0199", "Work")), out[0].numbers)
        assertEquals("123", out[1].name) // nameless contact falls back to its number
    }

    @Test fun mergeCaps() {
        val out = Contacts.merge((0 until Contacts.MAX_CONTACTS + 10).asSequence().map { row("$it", "n$it", "$it") })
        assertEquals(Contacts.MAX_CONTACTS, out.size)
    }

    @Test fun syncBodyRoundTrip() {
        val b = ContactsSyncBody(
            listOf(Contact("1", "Ana", true, listOf(ContactNumber("+15550100", "Mobile")))),
            listOf(RecentCall("+15550100", "Ana", Msgs.RECENT_MISSED, "2026-11-01T10:00:00Z", 0), RecentCall("999", type = Msgs.RECENT_OUT, time = "2026-11-01T09:00:00Z", durationSec = 42)),
        )
        val m = Msgs.create(Msgs.CONTACTS_SYNC, "android-1", "Pixel", "a1", b)
        assertFalse("\"name\":null" in m.body.toString()) // nulls omitted
        assertEquals(b, m.bodyAs<ContactsSyncBody>())
        assertEquals(ContactsSyncBody(), Msgs.create(Msgs.CONTACTS_REQUEST, "a1", "", "p", ContactsSyncBody()).bodyAs<ContactsSyncBody>())
    }

    @Test fun pushThrottle() {
        assertEquals(Contacts.CALL_LOG_SETTLE_MS, Contacts.pushDelayMs(0, 1_000_000))
        assertEquals(50_000, Contacts.pushDelayMs(1_000_000, 1_010_000))
    }
}
