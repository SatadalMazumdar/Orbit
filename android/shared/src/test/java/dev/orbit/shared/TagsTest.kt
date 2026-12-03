// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.UUID

class TagsTest {
    @Test fun uuids() {
        assertEquals(UUID.fromString("00001802-0000-1000-8000-00805f9b34fb"), TagGatt.IMMEDIATE_ALERT)
        assertEquals(UUID.fromString("00001803-0000-1000-8000-00805f9b34fb"), TagGatt.LINK_LOSS)
        assertEquals(UUID.fromString("0000180f-0000-1000-8000-00805f9b34fb"), TagGatt.BATTERY)
        assertEquals(UUID.fromString("00002a06-0000-1000-8000-00805f9b34fb"), TagGatt.ALERT_LEVEL)
        assertEquals(UUID.fromString("00002a19-0000-1000-8000-00805f9b34fb"), TagGatt.BATTERY_LEVEL)
        assertEquals(0x1802, TagGatt.shortOf(TagGatt.IMMEDIATE_ALERT))
        assertEquals(0x180F, TagGatt.shortOf(UUID.fromString("0000180F-0000-1000-8000-00805F9B34FB"))) // case-insensitive
        assertNull(TagGatt.shortOf(UUID.fromString("0000fe2c-1234-1000-8000-00805f9b34fb"))) // vendor base
        assertThrows(IllegalArgumentException::class.java) { TagGatt.uuid16(0x10000) }
    }

    @Test fun alertLevelEncoding() {
        assertArrayEquals(byteArrayOf(2), TagGatt.alertLevel(TagGatt.ALERT_HIGH)) // ring
        assertArrayEquals(byteArrayOf(0), TagGatt.alertLevel(TagGatt.ALERT_NONE)) // stop
        assertArrayEquals(byteArrayOf(1), TagGatt.alertLevel(TagGatt.ALERT_MILD))
        assertThrows(IllegalArgumentException::class.java) { TagGatt.alertLevel(3) }
        assertThrows(IllegalArgumentException::class.java) { TagGatt.alertLevel(-1) }
    }

    @Test fun alertLevelParsing() {
        assertEquals(2, TagGatt.parseAlertLevel(byteArrayOf(2)))
        assertEquals(0, TagGatt.parseAlertLevel(byteArrayOf(0)))
        assertNull(TagGatt.parseAlertLevel(byteArrayOf(3)))
        assertNull(TagGatt.parseAlertLevel(byteArrayOf(1, 0)))
        assertNull(TagGatt.parseAlertLevel(byteArrayOf()))
        assertNull(TagGatt.parseAlertLevel(null))
    }

    @Test fun batteryParsing() {
        assertEquals(87, TagGatt.parseBattery(byteArrayOf(87)))
        assertEquals(100, TagGatt.parseBattery(byteArrayOf(100)))
        assertEquals(0, TagGatt.parseBattery(byteArrayOf(0, 9))) // extra bytes ignored
        assertNull(TagGatt.parseBattery(byteArrayOf(101)))
        assertNull(TagGatt.parseBattery(byteArrayOf(0xFF.toByte()))) // unsigned 255, not -1
        assertNull(TagGatt.parseBattery(byteArrayOf()))
        assertNull(TagGatt.parseBattery(null))
    }

    @Test fun features() {
        val iTag = TagGatt.features(listOf(TagGatt.IMMEDIATE_ALERT, TagGatt.LINK_LOSS, TagGatt.BATTERY, TagGatt.uuid16(0xFFE0)))
        assertEquals(TagGatt.Features(ring = true, linkLoss = true, battery = true), iTag)
        val jioThings = TagGatt.features(listOf(TagGatt.uuid16(0xFEAA), UUID.fromString("6e400001-b5a3-f393-e0a9-e50e24dcca9e")))
        assertFalse(jioThings.ring) // proprietary only → "uses its own app"
        assertEquals(TagGatt.Features(ring = true, linkLoss = false, battery = false), TagGatt.features(listOf(TagGatt.IMMEDIATE_ALERT)))
    }

    @Test fun ids() {
        assertEquals("bt:140000006A21", TagGatt.accessoryId("14:00:00:00:6a:21"))
        assertEquals("bt:140000006A21", TagGatt.accessoryId("140000006A21"))
        assertNull(TagGatt.accessoryId("C4:7D:4F:10:6A"))
        assertNull(TagGatt.accessoryId("ZZ:7D:4F:10:6A:21"))
        assertEquals("14:00:00:00:6A:21", TagGatt.macOf("bt:140000006A21"))
        assertEquals("14:00:00:00:6A:21", TagGatt.macOf("acc:bt:140000006a21"))
        assertNull(TagGatt.macOf("fh:0a1b2c3d"))
        assertNull(TagGatt.macOf(null))

        assertEquals("fh:0a1b2c3d", Tags.findHubId("0A1B2C3D"))
        assertThrows(IllegalArgumentException::class.java) { Tags.findHubId("xyz") }
        assertTrue(Tags.isFindHubId("fh:0a1b2c3d"))
        assertTrue(Tags.isFindHubId("acc:fh:0a1b2c3d"))
        assertFalse(Tags.isFindHubId("bt:140000006A21"))
        assertTrue(Tags.isFindHub(Device(id = "acc:x", caps = listOf("findhub"))))
        assertFalse(Tags.isFindHub(Device(id = "acc:bt:140000006A21", kind = "tag", caps = listOf("ring"))))
    }

    @Test fun accessoryWire() {
        val fh = Accessory(id = "fh:0a1b2c3d", name = "JioTag Go", kind = Kinds.TAG, source = Tags.SOURCE_FIND_HUB)
        val json = encodeJson(fh)
        assertTrue(json, "\"source\":\"findhub\"" in json)
        assertFalse(json, "\"ring\"" in json) // omitted when unknown
        assertEquals(fh, decodeJsonOrNull<Accessory>(json))
        val plain = encodeJson(Accessory(id = "bt:140000006A21", kind = Kinds.TAG, connected = true, ring = true))
        assertTrue(plain, "\"ring\":true" in plain)
        assertFalse(plain, "source" in plain)
    }
}
