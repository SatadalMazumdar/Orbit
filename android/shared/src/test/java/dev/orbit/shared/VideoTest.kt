// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.yield
import java.io.IOException
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue

class VideoTest {
    private val config = """{"codec":"avc1.640028","w":1920,"h":1080,"fps":60,"kbps":8000,"encoder":"NVIDIA H.264 Encoder MFT","hw":true,"target":{"monitor":0,"window":"1a2b3c","title":"T3","area":"full"},"color":"bt709","new":1}"""
    private val au = byteArrayOf(0, 0, 0, 1, 0x67, 1, 2, 0, 0, 1, 0x68, 3, 0, 0, 0, 1, 0x65, 9, 9, 9)

    private fun frame(ms: Long, data: ByteArray, key: Boolean) =
        VideoParser.record(2, byteArrayOf((ms ushr 24).toByte(), (ms ushr 16).toByte(), (ms ushr 8).toByte(), ms.toByte()) + data, if (key) 1 else 0)

    private fun stream(): ByteArray =
        VideoParser.record(1, config.encodeToByteArray()) +
            frame(0xFFFF_FFF0L, au, key = true) +
            VideoParser.record(3, """{"x":0.41,"y":0.2,"on":true,"shape":"text"}""".encodeToByteArray()) +
            VideoParser.record(0, ByteArray(0)) +
            VideoParser.record(9, "future".encodeToByteArray()) + // unknown type: skipped
            VideoParser.record(4, "not json".encodeToByteArray()) + // unreadable: skipped
            VideoParser.record(4, """{"fps":58,"changes":70,"kbps":7400,"target":8000,"lat":38.5}""".encodeToByteArray()) +
            frame(17, byteArrayOf(0, 0, 0, 1, 0x41, 7), key = false)

    private fun check(recs: List<VideoRecord>) {
        assertEquals(6, recs.size)
        val c = assertIs<VideoRecord.Config>(recs[0]).config
        assertEquals(1920, c.w)
        assertEquals("1a2b3c", c.target?.window)
        assertEquals("NVIDIA H.264 Encoder MFT", c.encoder)
        val f = assertIs<VideoRecord.Frame>(recs[1])
        assertTrue(f.key)
        assertEquals(0xFFFF_FFF0L, f.captureMs)
        assertContentEquals(au, f.bytes.copyOfRange(f.offset, f.offset + f.size))
        assertEquals("text", assertIs<VideoRecord.Cursor>(recs[2]).cursor.shape)
        assertEquals(VideoRecord.KeepAlive, recs[3])
        assertEquals(38.5, assertIs<VideoRecord.Info>(recs[4]).info.lat)
        val d = assertIs<VideoRecord.Frame>(recs[5])
        assertFalse(d.key)
        assertEquals(17, d.captureMs)
        assertEquals(6, d.size)
    }

    @Test fun parsesWholeStream() {
        val recs = ArrayList<VideoRecord>()
        VideoParser { recs += it }.feed(stream())
        check(recs)
    }

    @Test fun parsesAnySplit() {
        val all = stream()
        for (chunk in listOf(1, 2, 3, 5, 7, 8, 9, 13, 64)) {
            val recs = ArrayList<VideoRecord>()
            val p = VideoParser { recs += it }
            var i = 0
            while (i < all.size) { val n = minOf(chunk, all.size - i); p.feed(all, i, n); i += n }
            check(recs)
            assertEquals(all.size.toLong(), p.bytes)
        }
        // Every two-way split point, through a copy (no shared buffer).
        for (cut in 1 until all.size) {
            val recs = ArrayList<VideoRecord>()
            val p = VideoParser { recs += it }
            p.feed(all.copyOfRange(0, cut))
            p.feed(all.copyOfRange(cut, all.size))
            check(recs)
        }
    }

    @Test fun rejectsBadMagicAndHugeRecords() {
        assertFailsWith<IOException> { VideoParser { }.feed("--frame\r\n".encodeToByteArray()) }
        val huge = byteArrayOf('O'.code.toByte(), 'V'.code.toByte(), 2, 0, 0x7F, 0, 0, 0)
        assertFailsWith<IOException> { VideoParser { }.feed(huge) }
        // A config without a size and a too-short frame are skipped.
        val recs = ArrayList<VideoRecord>()
        VideoParser { recs += it }.feed(VideoParser.record(1, """{"codec":""}""".encodeToByteArray()) + VideoParser.record(2, byteArrayOf(1, 2)))
        assertTrue(recs.isEmpty())
    }

    @Test fun parameterSets() {
        val (sps, pps) = H264.parameterSets(au)
        assertContentEquals(byteArrayOf(0, 0, 0, 1, 0x67, 1, 2), sps)
        assertContentEquals(byteArrayOf(0, 0, 0, 1, 0x68, 3), pps)
        assertEquals(listOf(0x67, 0x68, 0x65), H264.nals(au).map { au[it.first].toInt() })
        val (s2, p2) = H264.parameterSets(byteArrayOf(0, 0, 1, 0x41, 5))
        assertNull(s2); assertNull(p2)
    }

    @Test fun controlEventJsonHasOnlyItsFields() {
        val p = Video.preset("auto")
        val evs = listOf(Screen.ack(4294967280L), Screen.idr(), Screen.rate(p, 0.63f), Screen.target(1), Screen.target(0, "1a2b3c", "work"), Screen.fit(600, 1096))
        assertEquals(
            """{"monitor":0,"events":[{"t":"ack","ms":4294967280},{"t":"idr"},{"t":"rate","fps":60,"kbps":4000,"auto":true,"scale":0.63},""" +
                """{"t":"target","monitor":1,"window":"","area":"full"},{"t":"target","monitor":0,"window":"1a2b3c","area":"work"},{"t":"fit","w":600,"h":1096}]}""",
            encodeJson(ScreenInput(0, evs)),
        )
        assertTrue(Screen.isControl(Screen.ack(1)) && Screen.isControl(Screen.fit(1, 1)) && !Screen.isControl(Screen.click()))
    }

    @Test fun screenInfoCapsAndUnknownKeys() {
        val info = OrbitJson.decodeFromString<ScreenInfo>("""{"enabled":true,"monitors":[{"index":0,"width":3840,"height":2160,"primary":true}],"video":["h264"],"windows":true,"pipe":true,"later":{"x":1}}""")
        assertTrue(info.h264 && info.windows && info.pipe)
        val old = OrbitJson.decodeFromString<ScreenInfo>("""{"enabled":true,"monitors":[]}""")
        assertFalse(old.h264 || old.windows || old.pipe)
    }

    @Test fun queueCoalescesMovesAndKeepsOnlyTheLatestAck() {
        val q = InputQueue()
        q.push(Screen.move(0.1f, 0.1f), Screen.ack(1), Screen.move(0.2f, 0.2f), Screen.ack(2), Screen.click(), Screen.idr(), Screen.idr(), Screen.ack(3))
        assertEquals(listOf(Screen.move(0.2f, 0.2f), Screen.click(), Screen.idr(), Screen.ack(3)), q.take())
        assertTrue(q.isEmpty)
        assertEquals(emptyList(), q.take())
        q.push(Screen.ack(9))
        assertEquals(listOf(Screen.ack(9)), q.take()) // an ack alone still goes
    }

    @Test fun viewOnlyQueueSendsControlEventsOnly() {
        val q = InputQueue(control = false)
        assertFalse(q.push(Screen.click(), Screen.move(0.5f, 0.5f)))
        assertTrue(q.push(Screen.ack(5), Screen.text("x"), Screen.rate(Video.preset("saver"), 0.5f), Screen.target(1)))
        assertEquals(listOf("rate", "target", "ack"), q.take().map { it.t })
    }

    @Test fun queueBatchesAtMostMaxAndAckRidesEveryBatch() {
        val q = InputQueue(max = 3)
        q.push(Screen.click(), Screen.key("a"), Screen.key("b"), Screen.key("c"), Screen.ack(7))
        assertEquals(listOf("click", "key", "key", "ack"), q.take().map { it.t })
        assertEquals(listOf(Screen.key("c")), q.take())
    }

    @Test fun senderPostsOneAtATimeAndMergesWhatWaits() = runBlocking {
        val batches = ArrayList<List<InputEvent>>()
        var inFlight = 0
        var maxInFlight = 0
        val gate = CompletableDeferred<Unit>()
        val s = ScreenSender(gapMs = 0) { b ->
            inFlight++; maxInFlight = maxOf(maxInFlight, inFlight)
            batches += b
            if (batches.size == 1) gate.await()
            inFlight--
        }
        val job = launch { s.run() }
        s.send(Screen.click())
        while (batches.isEmpty()) yield()
        // While the first POST is out: moves, acks and text pile up.
        s.send(Screen.move(0.1f, 0.1f), Screen.ack(1))
        s.send(Screen.move(0.3f, 0.4f), Screen.ack(2), Screen.text("a"), Screen.text("b"))
        yield()
        assertEquals(1, batches.size)
        gate.complete(Unit)
        while (batches.size < 2) yield()
        s.close()
        job.join()
        assertEquals(1, maxInFlight)
        assertEquals(listOf(Screen.click()), batches[0])
        assertEquals(listOf(Screen.move(0.3f, 0.4f), Screen.text("ab"), Screen.ack(2)), batches[1])
    }

    @Test fun presetsAndScale() {
        assertEquals("auto", Video.preset(null).id)
        assertEquals("auto", Video.preset("bogus").id)
        val saver = Video.preset("saver")
        assertEquals(listOf(15, 1000, false), listOf(saver.fps, saver.kbps, saver.auto))
        assertEquals(0.5f, saver.scaleFor(2400, 3840))
        assertEquals(1f, Video.preset("sharp").scaleFor(2400, 3840))
        val auto = Video.preset("auto")
        assertTrue(auto.auto && auto.kbps == 4000) // the agent starts at 3000 and may rise to 4000 × 1.5 = 6000
        assertEquals(0.63f, auto.scaleFor(2400, 3840)) // 4K monitor on a 2400 px phone
        assertEquals(1f, auto.scaleFor(2400, 2560)) // 1440p: every pixel (0.94 snaps to 1)
        assertEquals(0.67f, auto.scaleFor(720, 1920 * 1)) // small phone: at least 1280 px
        assertEquals(0.25f, auto.scaleFor(1280, 7680 * 2))
        assertEquals(1f, auto.scaleFor(2400, 0))
    }

    @Test fun streamPathAndFit() {
        val p = Video.preset("auto")
        assertEquals("/api/screen/stream?session=a%20b&fmt=h264&fps=60&kbps=4000&auto=1&scale=0.63&monitor=1&area=work",
            Video.streamPath("a b", p, 0.63f, monitor = 1, area = "work"))
        assertEquals("/api/screen/stream?session=s&fmt=h264&fps=15&kbps=1000&auto=0&scale=0.5&window=1a2b&fitw=600&fith=1000",
            Video.streamPath("s", Video.preset("saver"), 0.5f, monitor = 1, window = "1a2b", fitW = 600, fitH = 1000))
        assertEquals(588 to 1094, Video.fitSize(1080, 2006, 2.75f)) // portrait phone: ~393 × 729 dp
        assertEquals(320 to 240, Video.fitSize(100, 100, 3f))
    }

    @Test fun cursorMergeAndWindows() {
        val png = "data:image/png;base64,iVBORw0KGgo="
        val img = VideoCursor(0.5, 0.5, true, "image", png, 4.0, 5.0)
        val again = VideoCursor(1.4, -1.0, true, "image").merge(img)
        assertEquals(png, again.png)
        assertEquals(4.0, again.hx)
        assertEquals(1.0, again.x); assertEquals(0.0, again.y)
        assertNull(VideoCursor(shape = "image", png = "javascript:alert(1)").merge(null).png)
        assertEquals(8, Video.pngBytes(png)?.size)
        val list = Video.windows(OrbitJson.decodeFromString(
            """{"windows":[{"id":"1a2b3c","title":"orbit","app":"T3 Code","icon":"$png","w":1600,"h":1000},{"id":"../x","title":"bad"},{"id":"ff","icon":"http://x/y.png"}]}""",
        ))
        assertEquals(listOf("1a2b3c", "ff"), list.map { it.id })
        assertEquals(png, list[0].icon)
        assertEquals("", list[1].icon)
    }
}
