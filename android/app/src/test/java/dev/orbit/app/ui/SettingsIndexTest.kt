// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class SettingsIndexTest {
    private fun labels(q: String) = SettingsCats.search(q).flatMap { (k, items) -> items.map { k.id to it.label } }

    @Test fun findsNotificationsFromOtherDevices() {
        assertEquals(listOf(SettingsCats.MODULES to "Notifications from other devices"), labels("in orbit only"))
        assertEquals(listOf(SettingsCats.MODULES to "Allowed to pop up"), labels("allowlist"))
        assertEquals(listOf(SettingsCats.MODULES to "Notifications in Orbit"), labels("inbox"))
    }
}
