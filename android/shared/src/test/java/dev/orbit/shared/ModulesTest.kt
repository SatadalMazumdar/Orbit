// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse

class ModulesTest {
    private fun legacy(paired: Boolean = true, tel: Boolean = true, telGranted: Boolean = true, notif: Boolean = true, listener: Boolean = true) =
        Modules.Legacy(paired, tel, telGranted, notif, listener)

    @Test fun freshInstallGetsDefaults() {
        assertEquals(mapOf("calls" to false, "notifications" to false, "remote" to true), Modules.migrate(null))
        assertEquals(Modules.DEFAULTS, Modules.migrate(legacy(paired = false))) // nothing paired yet = fresh
        assertEquals(setOf(Modules.REMOTE), Modules.enabled(emptyMap()))
    }

    @Test fun setUpModulesMigrateOn() {
        assertEquals(setOf(Modules.CALLS, Modules.NOTIFICATIONS, Modules.REMOTE), Modules.enabled(Modules.migrate(legacy())))
        // v2 switches default on: without the permissions / notification access the module was never set up
        val m = Modules.migrate(legacy(telGranted = false, listener = false))
        assertFalse(m.getValue(Modules.CALLS)); assertFalse(m.getValue(Modules.NOTIFICATIONS))
        // the user had turned sharing off: stays off
        val off = Modules.migrate(legacy(tel = false, notif = false))
        assertFalse(off.getValue(Modules.CALLS)); assertFalse(off.getValue(Modules.NOTIFICATIONS))
    }

    @Test fun storedFlagsWinAndUnknownIgnored() {
        assertEquals(setOf(Modules.CALLS), Modules.enabled(mapOf("calls" to true, "remote" to false, "screen" to true)))
    }
}
