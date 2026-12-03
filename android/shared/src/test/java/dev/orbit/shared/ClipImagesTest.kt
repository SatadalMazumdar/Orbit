// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ClipImagesTest {
    private val sha = "0123456789abcdef".repeat(4)

    @Test fun pixelKeyMatchesThePcs() {
        // The same 2×2 image as TestClipImagePixelKeyVector (agent/internal/server/clipimages_test.go).
        val rows = arrayOf(intArrayOf(0xFFFF0000.toInt(), 0xFF00FF00.toInt()), intArrayOf(0xFF0000FF.toInt(), 0xFF0A141E.toInt()))
        assertEquals("px:c15fab167d9e81195297ee195e0a169a774efff87c545d8ecb57290650facae7",
            ClipImages.pixelKey(2, 2) { y, out -> rows[y].copyInto(out) })
        // Alpha doesn't count.
        val faded = arrayOf(intArrayOf(0x80FF0000.toInt(), 0x0000FF00), intArrayOf(0x110000FF, 0x7F0A141E))
        assertEquals(ClipImages.pixelKey(2, 2) { y, out -> rows[y].copyInto(out) }, ClipImages.pixelKey(2, 2) { y, out -> faded[y].copyInto(out) })
    }

    @Test fun bodyParsesWithAndWithoutAnImage() {
        val m = Msg("1", Msgs.CLIPBOARD, "pc-1", body = OrbitJson.parseToJsonElement(
            """{"text":"","auto":true,"hash":"px:ab","image":{"fileId":"a1b2c3","via":"pc-1","size":1234,"sha256":"$sha","width":1920,"height":1080,"future":1}}""") as JsonObject)
        val b = assertNotNull(m.bodyAs<ClipboardBody>())
        val ref = assertNotNull(b.image)
        assertEquals(1920, ref.width)
        assertTrue(ClipImages.valid(ref))
        val old = Msg("2", Msgs.CLIPBOARD, "pc-1", body = OrbitJson.parseToJsonElement("""{"text":"hi"}""") as JsonObject)
        assertNull(old.bodyAs<ClipboardBody>()?.image)
    }

    @Test fun referencesAreChecked() {
        val ok = ClipImageRef("a1b2c3", "pc-1", 10, sha)
        assertTrue(ClipImages.valid(ok))
        assertTrue(ClipImages.valid(ok.copy(sha256 = "")))
        assertFalse(ClipImages.valid(null))
        assertFalse(ClipImages.valid(ok.copy(fileId = "../../etc")))
        assertFalse(ClipImages.valid(ok.copy(fileId = "")))
        assertFalse(ClipImages.valid(ok.copy(via = " ")))
        assertFalse(ClipImages.valid(ok.copy(size = 0)))
        assertFalse(ClipImages.valid(ok.copy(size = ClipImages.MAX_BYTES + 1)))
        assertFalse(ClipImages.valid(ok.copy(sha256 = "xyz")))
    }

    @Test fun sizesAndSignature() {
        assertTrue(ClipImages.isPng(byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0)))
        assertFalse(ClipImages.isPng(byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte())))
        val ihdr = byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 13, 0x49, 0x48, 0x44, 0x52,
            0, 0, 0, 1, 0, 0, 0, 1, 16, 6, 0, 0, 0)
        assertTrue(ClipImages.png16(ihdr))
        assertFalse(ClipImages.png16(ihdr.copyOf().also { it[24] = 8 }))
        assertTrue(ClipImages.pixelsOk(3840, 2160))
        assertFalse(ClipImages.pixelsOk(6000, 5000))
        assertFalse(ClipImages.pixelsOk(0, 10))
        assertEquals(1, ClipImages.sampleFor(4000, 3000))
        assertTrue(ClipImages.pixelsOk(4096, 4096))
        assertFalse(ClipImages.pixelsOk(5000, 3500))
        assertEquals(2, ClipImages.sampleFor(8000, 6000)) // 48 MP → 12 MP
        assertEquals(4, ClipImages.sampleFor(16000, 12000))
        assertEquals("Image · 1920 × 1080", ClipImages.label(1920, 1080))
        assertEquals("Image", ClipImages.label(0, 0))
    }
}
