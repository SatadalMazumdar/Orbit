// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class OtherDevicePopupsTest {
    private fun n(pkg: String, text: String = "hi", category: String? = null, app: String = "") =
        NotificationBody(key = "k", pkg = pkg, app = app, title = "t", text = text, category = category)

    @Test fun popUpShowsEverything() {
        assertTrue(OtherDevicePopups.notificationPopsUp(false, emptySet(), n("com.shop", "50% off", "promo")))
        assertTrue(OtherDevicePopups.alertPopsUp(false, emptySet(), AlertBody("Build", kind = Msgs.ALERT_APP, app = "Orbit")))
    }

    @Test fun inOrbitOnlyKeepsAppsInOrbit() {
        assertFalse(OtherDevicePopups.notificationPopsUp(true, emptySet(), n("com.whatsapp", "hi", "msg")))
        assertFalse(OtherDevicePopups.notificationPopsUp(true, emptySet(), n("com.clock", "7:00", "alarm")))
        assertFalse(OtherDevicePopups.alertPopsUp(true, emptySet(), AlertBody("Demo: done", kind = Msgs.ALERT_APP, app = "Demo")))
    }

    @Test fun textsCallsAndCodesAlwaysPopUp() {
        assertTrue(OtherDevicePopups.notificationPopsUp(true, emptySet(), n("com.google.android.apps.messaging", "Mum: hi", "msg")))
        assertTrue(OtherDevicePopups.notificationPopsUp(true, emptySet(), n("com.samsung.android.messaging")))
        assertTrue(OtherDevicePopups.notificationPopsUp(true, emptySet(), n("com.google.android.dialer", "Mum is calling", "call")))
        assertTrue(OtherDevicePopups.notificationPopsUp(true, emptySet(), n("com.bank", "Your verification code is 482913")))
    }

    @Test fun orbitsOwnAlertsAlwaysPopUp() {
        // an agent's question, leave prep, an older PC's alert: no kind
        assertTrue(OtherDevicePopups.alertPopsUp(true, emptySet(), AlertBody("Claude: asks: Deploy?")))
        assertTrue(OtherDevicePopups.alertPopsUp(true, emptySet(), AlertBody("Leave now", kind = "other")))
    }

    @Test fun allowedAppsPopUp() {
        val allowed = setOf("com.whatsapp", "Demo")
        assertTrue(OtherDevicePopups.notificationPopsUp(true, allowed, n("com.whatsapp", "hi", "msg")))
        assertFalse(OtherDevicePopups.notificationPopsUp(true, allowed, n("com.whatsapp.w4b", "hi", "msg")))
        assertTrue(OtherDevicePopups.alertPopsUp(true, allowed, AlertBody("Demo: done", kind = Msgs.ALERT_APP, app = "Demo")))
        assertFalse(OtherDevicePopups.alertPopsUp(true, allowed, AlertBody("Other: done", kind = Msgs.ALERT_APP, app = "Other")))
        // no package and no name: nothing to allow
        assertFalse(OtherDevicePopups.notificationPopsUp(true, setOf(""), n("")))
        assertFalse(OtherDevicePopups.alertPopsUp(true, setOf(""), AlertBody("x", kind = Msgs.ALERT_APP)))
    }

    @Test fun keyIsThePackageElseTheName() {
        assertEquals("com.whatsapp", OtherDevicePopups.key("com.whatsapp", "WhatsApp"))
        assertEquals("Demo", OtherDevicePopups.key("", " Demo "))
        assertEquals("", OtherDevicePopups.key(null, null))
        assertEquals(OtherDevicePopups.MAX_KEY, OtherDevicePopups.key("a".repeat(300), null).length)
    }
}
