// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.io.ByteArrayInputStream
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** PROTOCOL 43: resume offsets, SHA-256, folder paths. */
class TransfersTest {
    @Test fun rangeAndStart() {
        assertNull(Transfers.rangeHeader(0))
        assertEquals("bytes=1234-", Transfers.rangeHeader(1234))
        assertEquals(0L, Transfers.startOf(200, null)) // an older agent: the whole file again
        assertEquals(1234L, Transfers.startOf(206, "bytes 1234-9999/10000"))
        assertNull(Transfers.startOf(206, "bytes */10000"))
        assertNull(Transfers.startOf(416, null))
    }

    @Test fun backoffGrowsAndStops() {
        assertEquals(listOf(2000L, 4000L, 8000L, 60_000L), listOf(1, 2, 3, 12).map { Transfers.backoffMs(it) })
    }

    @Test fun hashOfPrefixThenRestIsTheWholeHash() {
        val data = ByteArray(200_000) { (it % 251).toByte() }
        val whole = Transfers.sha256Of(ByteArrayInputStream(data))
        val md = Transfers.sha256()
        val input = ByteArrayInputStream(data)
        assertTrue(Transfers.hashPrefix(input, 70_000, md))
        md.update(input.readBytes())
        assertEquals(whole, Transfers.hex(md.digest()))
        assertFalse(Transfers.hashPrefix(ByteArrayInputStream(data), 300_000, Transfers.sha256())) // shorter: the file changed
        assertTrue(Transfers.validSha(whole))
        assertFalse(Transfers.validSha(whole.uppercase()))
        assertFalse(Transfers.validSha("abc"))
    }

    @Test fun folderPathsStayInside() {
        assertEquals(listOf("Photos", "2026", "trip"), Transfers.folderParts("Photos", "2026/trip/a.jpg"))
        assertEquals(listOf("Photos"), Transfers.folderParts("Photos", "a.jpg"))
        assertEquals(listOf("evil"), Transfers.folderParts("../evil", "a.jpg")) // the folder name is cleaned
        for (bad in listOf("../a.jpg", "a/../../b", "/etc/passwd", "a//b", "a\\b", "C:\\x", "a/./b", "a/ . /b", "", "x\u0000y",
            "d/".repeat(40) + "f", "x".repeat(2000))) {
            assertNull(Transfers.folderParts("Photos", bad), bad)
        }
        assertNull(Transfers.folderParts(null, "a.jpg"))
        assertNull(Transfers.folderParts("..", "a.jpg"))
        assertEquals("ab", Transfers.safeDir("a\u202Eb"))
    }

    @Test fun partNamesAreStableAndPrivate() {
        val a = Transfers.partName("pc1", "0123456789abcdef")
        assertEquals(a, Transfers.partName("pc1", "0123456789abcdef"))
        assertTrue(a != Transfers.partName("pc2", "0123456789abcdef"))
        assertTrue(a.matches(Regex("[0-9a-f]{32}\\.part")))
    }

    @Test fun shareBodyCarriesFolderFields() {
        val b = OrbitJson.decodeFromString<ShareBody>("""{"kind":"file","fileId":"ff","via":"a1","sha256":"${"a".repeat(64)}","folder":"Trip","rel":"d/x.jpg","batch":"0123456789abcdef","count":3}""")
        assertEquals("Trip", b.folder)
        assertEquals("d/x.jpg", b.rel)
        assertEquals(3, b.count)
        assertEquals(8L shl 30, Msgs.MAX_FILE)
    }

    @Test fun backslashesAreTheSendersToMap() {
        assertEquals("a_b.txt", Transfers.senderRel("a\\b.txt"))
        assertNull(Transfers.folderParts("F", "a\\b.txt")) // as the PC's relParts
        assertEquals(listOf("F"), Transfers.folderParts("F", Transfers.senderRel("a\\b.txt")))
    }

    @Test fun bigFoldersWaitForOneSave() {
        assertFalse(Transfers.folderNeedsSave(50, 200L shl 20))
        assertTrue(Transfers.folderNeedsSave(51, 1))
        assertTrue(Transfers.folderNeedsSave(2, (200L shl 20) + 1))
        assertTrue(Transfers.fits(100, 200 + Transfers.SPARE_BYTES))
        assertFalse(Transfers.fits(100, 199 + Transfers.SPARE_BYTES))

        val g = FolderGate()
        fun file(id: String, batch: String = "0123456789abcdef", count: Int = 60) =
            PendingFile(ShareBody(kind = "file", fileId = id, via = "pc1", size = 1, folder = "F", rel = "$id.jpg", batch = batch, count = count, total = 60), "Desk")
        assertEquals(FolderGate.Step.Ask(true), g.offer(file("a"), 0))
        assertEquals(FolderGate.Step.Ask(false), g.offer(file("b"), 1))
        assertEquals(FolderGate.Step.Ask(false), g.offer(file("b"), 2)) // the same file again waits once
        assertEquals(listOf("a", "b"), g.approve("0123456789abcdef", 3).map { it.share.fileId })
        assertEquals(FolderGate.Step.Go(true), g.offer(file("c"), 4)) // after Save: straight, no per-file Save
        assertEquals(FolderGate.Step.Go(false), g.offer(file("d", batch = "fedcba9876543210", count = 3), 5)) // small
        // a day later the question is asked again
        assertEquals(FolderGate.Step.Ask(true), g.offer(file("e"), FolderGate.KEEP_MS + 10))
        // survives being written and read back
        val json = encodeJson(g.states.toMap())
        assertTrue(json.contains("\"pending\""))
    }
}
