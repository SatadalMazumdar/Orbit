// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.coroutines.runBlocking
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

class WolTest {
    @Test fun magicPacket() {
        val p = Wol.magicPacket("aa-bb-cc-dd-ee-0f")
        assertEquals(102, p.size)
        assertTrue(p.take(6).all { it == 0xFF.toByte() })
        val mac = byteArrayOf(0xAA.toByte(), 0xBB.toByte(), 0xCC.toByte(), 0xDD.toByte(), 0xEE.toByte(), 0x0F)
        for (i in 0 until 16) assertContentEquals(mac, p.copyOfRange(6 + i * 6, 12 + i * 6))
        assertFailsWith<IllegalArgumentException> { Wol.magicPacket("AA:BB:CC") }
    }

    @Test fun normalizeMac() {
        assertEquals("AA:BB:CC:DD:EE:FF", Wol.normalizeMac("aabb.ccdd.eeff"))
        assertEquals("AA:BB:CC:DD:EE:FF", Wol.normalizeMac("AA:BB:CC:DD:EE:FF"))
        assertNull(Wol.normalizeMac("GG:BB:CC:DD:EE:FF"))
    }

    @Test fun targetsIncludeBroadcasts() {
        val t = Wol.targets("192.168.1.255")
        assertEquals("192.168.1.255", t.first())
        assertTrue(Wol.LIMITED_BROADCAST in t)
        assertEquals(t.distinct(), t)
    }

    @Test fun sendToLoopbackDoesNotThrow() = runBlocking {
        // Returns whatever could be sent; must never throw (e.g. no broadcast route in a sandbox).
        val sent = Wol.send("AA:BB:CC:DD:EE:FF", "127.255.255.255")
        assertTrue(sent.all { it in Wol.targets("127.255.255.255") })
    }
}
