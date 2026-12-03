// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class AlertsTest {
    private val spot = Location(12.9716, 77.5946, accuracyM = 30)

    @Test fun leftBehindNeedsDistancePlusAccuracy() {
        assertFalse(Alerts.leftBehind(spot, Location(12.9725, 77.5946, accuracyM = 10))) // ~100 m
        assertTrue(Alerts.leftBehind(spot, Location(12.9760, 77.5946, accuracyM = 10))) // ~490 m
        assertFalse(Alerts.leftBehind(spot, Location(12.9740, 77.5946, accuracyM = 500))) // ~270 m, coarse fix
    }

    @Test fun fenceRadiusAddsCappedAccuracy() {
        assertEquals(230f, Alerts.fenceRadiusM(spot))
        assertEquals(300f, Alerts.fenceRadiusM(spot.copy(accuracyM = 900)))
        assertEquals(200f, Alerts.fenceRadiusM(spot.copy(accuracyM = null)))
    }

    @Test fun heldElsewhereFindsTheOtherHost() {
        val laptop = Device(id = "pc-1", name = "Laptop", agent = true)
        val buds = Device(id = "acc:bt:AA", parentId = "pc-1", connected = true, source = "accessory")
        assertEquals("Laptop", Alerts.heldElsewhere(listOf(laptop, buds), "bt:AA", "android-1")?.name)
        assertNull(Alerts.heldElsewhere(listOf(laptop, buds.copy(connected = false)), "bt:AA", "android-1"))
        assertNull(Alerts.heldElsewhere(listOf(laptop, buds.copy(parentId = "android-1")), "bt:AA", "android-1"))
        assertEquals("pc-2", Alerts.heldElsewhere(listOf(buds.copy(parentId = "pc-2")), "bt:AA", "android-1")?.id)
    }

    @Test fun sameAccessPoint() {
        assertTrue(Alerts.sameAccessPoint("aa:bb:cc:dd:ee:ff", "AA:BB:CC:DD:EE:FF"))
        assertFalse(Alerts.sameAccessPoint(null, null))
        assertFalse(Alerts.sameAccessPoint("aa:bb:cc:dd:ee:ff", null))
    }
}
