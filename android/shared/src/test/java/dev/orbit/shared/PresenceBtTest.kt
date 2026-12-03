// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PresenceBtTest {
    private val pc = "0C:00:00:00:CB:8B"

    @Test
    fun precheckReasons() {
        assertEquals("no Bluetooth address for this PC yet", PresenceBt.precheck(null, true, true, listOf(pc)))
        assertEquals("Nearby devices permission not granted", PresenceBt.precheck(pc, false, true, listOf(pc)))
        assertEquals("no Bluetooth adapter", PresenceBt.precheck(pc, true, null, null))
        assertEquals("Bluetooth is off on the phone", PresenceBt.precheck(pc, true, false, null))
        assertEquals("couldn't list paired devices", PresenceBt.precheck(pc, true, true, null))
        assertEquals("not paired with $pc (paired: AA:BB:CC:DD:EE:FF)", PresenceBt.precheck(pc, true, true, listOf("aa:bb:cc:dd:ee:ff")))
        assertEquals("not paired with $pc (paired: none)", PresenceBt.precheck(pc, true, true, emptyList()))
    }

    @Test
    fun precheckPassesWhenBondedAnyCase() {
        assertNull(PresenceBt.precheck(pc.lowercase(), true, true, listOf("11:22:33:44:55:66", pc)))
        assertNull(PresenceBt.precheck(pc, true, true, listOf(pc.lowercase())))
    }

    @Test
    fun verdict() {
        assertEquals(true to null, PresenceBt.verdict(listOf("secure" to null)))
        assertEquals(true to null, PresenceBt.verdict(listOf("secure" to "read failed", "insecure" to null)))
        val (ok, why) = PresenceBt.verdict(listOf("secure" to "read failed", "insecure" to "no answer in 6 s"))
        assertEquals(false, ok)
        assertEquals("secure: read failed; insecure: no answer in 6 s", why)
        assertTrue(PresenceBt.verdict(emptyList()).first.not())
    }

    @Test
    fun reportCarriesReason() {
        val json = OrbitJson.encodeToString(PresenceReport.serializer(), PresenceReport("p1", listOf(-40), bt = null, btWhy = "x"))
        assertTrue("\"btWhy\":\"x\"" in json, json)
    }
}
