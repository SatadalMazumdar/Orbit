// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import android.Manifest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Every permission Google Play treats as sensitive maps to a prominent disclosure (Disclosure.kt). */
class DisclosureTest {
    @Test fun sensitivePermissionsHaveADisclosure() {
        listOf(Manifest.permission.READ_SMS, Manifest.permission.SEND_SMS, Manifest.permission.RECEIVE_SMS)
            .forEach { assertEquals(it, Disclosure.SMS, Disclosure.of(it)) }
        listOf(
            Manifest.permission.READ_CALL_LOG, Manifest.permission.READ_PHONE_STATE, Manifest.permission.CALL_PHONE,
            Manifest.permission.ANSWER_PHONE_CALLS, Manifest.permission.READ_CONTACTS,
        ).forEach { assertEquals(it, Disclosure.CALLS, Disclosure.of(it)) }
        assertEquals(Disclosure.LOCATION, Disclosure.of(Manifest.permission.ACCESS_FINE_LOCATION))
        assertEquals(Disclosure.LOCATION, Disclosure.of(Manifest.permission.ACCESS_COARSE_LOCATION))
        assertEquals(Disclosure.BACKGROUND_LOCATION, Disclosure.of(Manifest.permission.ACCESS_BACKGROUND_LOCATION))
        assertEquals(Disclosure.NOTIFICATION_ACCESS, Disclosure.of(Disclosure.NOTIFICATION_ACCESS_PAGE))
    }

    @Test fun otherPermissionsAskDirectly() {
        listOf(Manifest.permission.RECORD_AUDIO, Manifest.permission.CAMERA, Manifest.permission.BLUETOOTH_CONNECT,
            Manifest.permission.POST_NOTIFICATIONS).forEach { assertNull(it, Disclosure.of(it)) }
    }

    @Test fun everyDisclosureSaysWhatWhyAndWhereToTurnItOff() {
        Disclosure.entries.forEach {
            assertTrue(it.name, it.data.isNotBlank() && it.why.isNotBlank() && it.off.isNotBlank())
        }
        // Play's background-location wording: "collects location data to enable … even when the app is closed or not in use".
        assertTrue("even when the app is closed or not in use" in Disclosure.BACKGROUND_LOCATION.why)
    }
}
