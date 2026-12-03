// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import dev.orbit.shared.PermPlan.Item
import dev.orbit.shared.PermPlan.Kind
import dev.orbit.shared.PermPlan.Step
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class PermPlanTest {
    private fun items(fine: Boolean = false, bg: Boolean = false, sms: Boolean = false, notif: Boolean = false, listener: Boolean = false, battery: Boolean = false) = listOf(
        Item("notifications", Kind.RUNTIME, notif, listOf("POST_NOTIFICATIONS")),
        Item("battery", Kind.SPECIAL, battery),
        Item("sms", Kind.RUNTIME, sms, listOf("RECEIVE_SMS", "READ_SMS", "SEND_SMS")),
        Item("listener", Kind.SPECIAL, listener),
        Item("location", Kind.RUNTIME, fine, listOf("ACCESS_FINE_LOCATION", "ACCESS_COARSE_LOCATION")),
        Item("bg_location", Kind.RUNTIME, bg, listOf("ACCESS_BACKGROUND_LOCATION"), after = "location", alone = true),
        Item("contacts", Kind.RUNTIME, false, listOf("READ_CONTACTS", "READ_SMS")),
    )

    @Test fun runtimeFirstInOneBatch() {
        val s = PermPlan.next(items(), emptySet())
        assertEquals(Step.Runtime(
            listOf("notifications", "sms", "location", "contacts"),
            listOf("POST_NOTIFICATIONS", "RECEIVE_SMS", "READ_SMS", "SEND_SMS", "ACCESS_FINE_LOCATION", "ACCESS_COARSE_LOCATION", "READ_CONTACTS"),
        ), s)
    }

    @Test fun backgroundLocationAloneAndAfterForeground() {
        // foreground location refused: background is never asked, the pages come next
        val tried = setOf("notifications", "sms", "location", "contacts")
        assertEquals(Step.Special("battery"), PermPlan.next(items(), tried))
        // foreground granted: background on its own
        assertEquals(Step.Runtime(listOf("bg_location"), listOf("ACCESS_BACKGROUND_LOCATION")), PermPlan.next(items(fine = true), tried))
    }

    @Test fun specialPagesOneAtATime() {
        val tried = setOf("notifications", "sms", "location", "contacts", "bg_location")
        assertEquals(Step.Special("battery"), PermPlan.next(items(), tried))
        assertEquals(Step.Special("listener"), PermPlan.next(items(), tried + "battery"))
        assertNull(PermPlan.next(items(), tried + "battery" + "listener"))
        assertNull(PermPlan.next(items(true, true, true, true, true, true).map { it.copy(granted = true) }, emptySet()))
    }

    @Test fun countsAndRemaining() {
        assertEquals(7, PermPlan.missing(items()))
        // runtime batch, background location, battery, listener
        assertEquals(4, PermPlan.remaining(items(), emptySet()))
        assertEquals(2, PermPlan.remaining(items(fine = true, bg = true, sms = true, notif = true).map { if (it.id == "contacts") it.copy(granted = true) else it }, emptySet()))
        assertEquals(0, PermPlan.remaining(items().map { it.copy(granted = true) }, emptySet()))
    }

    @Test fun readyRespectsPrerequisites() {
        assertEquals(listOf("notifications", "battery", "sms", "listener", "location", "contacts"), PermPlan.ready(items()).map { it.id })
        assertEquals(listOf("notifications", "battery", "sms", "listener", "bg_location", "contacts"), PermPlan.ready(items(fine = true)).map { it.id })
    }

    @Test fun pcPermLabels() {
        assertEquals("Allowed", PermPlan.pcPermLabel("allow"))
        assertEquals("Asks first", PermPlan.pcPermLabel("ask"))
        assertEquals("Not allowed", PermPlan.pcPermLabel("deny"))
        assertEquals("Unknown", PermPlan.pcPermLabel(null))
    }
}
