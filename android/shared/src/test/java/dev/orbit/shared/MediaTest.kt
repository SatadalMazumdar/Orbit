// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.json.jsonObject
import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MediaTest {
    private val json = """
        { "app": "Spotify", "title": "Song", "artist": "Artist", "album": "Album", "state": "playing",
          "positionMs": 61000, "durationMs": 215000, "at": "2026-11-02T10:00:00Z",
          "canPrev": true, "canNext": true, "canSeek": true, "art": "data:image/jpeg;base64,AAEC",
          "output": "Headphones (WH-1000XM4)", "future": 1 }
    """
    private val at = Instant.parse("2026-11-02T10:00:00Z").toEpochMilli()

    @Test fun decodesFullMedia() {
        val m = OrbitJson.decodeFromString<Media>(json)
        assertEquals("Spotify", m.app)
        assertTrue(m.playing)
        assertEquals(61000L, m.positionMs)
        assertEquals(215000L, m.durationMs)
        assertTrue(m.canPrev && m.canNext && m.canSeek)
        assertEquals("Headphones (WH-1000XM4)", m.output)
        assertEquals("Song · Artist", m.line)
    }

    @Test fun mediaOnStatusDeviceAndReport() {
        val st = OrbitJson.decodeFromString<Status>("""{"id":"a","media":$json}""")
        assertEquals("Song", st.media?.title)
        val d = OrbitJson.decodeFromString<Device>("""{"id":"android-1","media":{"app":"YouTube","state":"paused"}}""")
        assertEquals(MediaControl.PAUSED, d.media?.state)
        assertNull(OrbitJson.decodeFromString<Device>("""{"id":"x"}""").media)
        val r = OrbitJson.parseToJsonElement(encodeJson(Report(id = "p", name = "P", media = Media(app = "Spotify", state = "playing"))))
        val m = r.jsonObject["media"]!!.jsonObject
        assertEquals("\"Spotify\"", m["app"].toString())
        // Optional fields are omitted, so "art" omitted = keep (PROTOCOL 22.1).
        assertFalse("art" in m)
        assertFalse("title" in m)
        assertFalse("media" in OrbitJson.parseToJsonElement(encodeJson(Report(id = "p", name = "P"))).jsonObject)
    }

    @Test fun offlineDropsMedia() {
        val d = Device(id = "a", online = true, media = Media(app = "x", state = "playing"))
        assertNull(Devices.offline(d).media)
    }

    @Test fun mediaControlBodyAndRequest() {
        val m = Msgs.create(Msgs.MEDIA_CONTROL, "agent", "Desk PC", "android-1", MediaControlBody(MediaControl.SEEK, positionMs = 1234))
        assertEquals(MediaControlBody("seek", 1234), m.bodyAs<MediaControlBody>())
        assertEquals("""{"action":"volume","value":40}""", encodeJson(MediaRequest(MediaControl.VOLUME, value = 40)))
        val outs = OrbitJson.decodeFromString<AudioOutputs>("""{"outputs":[{"id":"{0.0.0}","name":"Speakers","default":true},{"id":"b","name":"HDMI"}]}""")
        assertEquals(listOf(true, false), outs.outputs.map { it.default })
    }

    @Test fun extrapolatesWhilePlaying() {
        val m = OrbitJson.decodeFromString<Media>(json)
        assertEquals(61000L, MediaControl.position(m, at))
        assertEquals(66500L, MediaControl.position(m, at + 5500))
        // clamped to the duration and never before "at"
        assertEquals(215000L, MediaControl.position(m, at + 10 * 60_000))
        assertEquals(61000L, MediaControl.position(m, at - 5000))
        // paused: frozen
        assertEquals(61000L, MediaControl.position(m.copy(state = MediaControl.PAUSED), at + 5000))
        assertNull(MediaControl.position(m.copy(positionMs = null), at))
        assertEquals(0.5f, MediaControl.progress(m.copy(positionMs = 100_000, durationMs = 200_000, state = "paused"), at))
        assertNull(MediaControl.progress(m.copy(durationMs = null), at))
    }

    @Test fun sampledAtUsesWholeSeconds() {
        val (p, iso) = MediaControl.sampledAt(10_000, at + 400, playing = true)
        assertEquals(9_600L, p)
        assertEquals("2026-11-02T10:00:00Z", iso)
        assertEquals(10_000L, MediaControl.sampledAt(10_000, at + 400, playing = false).first)
    }

    @Test fun clockFormat() {
        assertEquals("0:00", MediaControl.clock(0))
        assertEquals("1:02", MediaControl.clock(62_400))
        assertEquals("1:00:05", MediaControl.clock(3_605_000))
    }

    @Test fun artSizeLimits() {
        assertEquals(96 to 96, MediaControl.artSize(1000, 1000))
        assertEquals(96 to 54, MediaControl.artSize(1920, 1080))
        assertEquals(27 to 96, MediaControl.artSize(300, 1080))
        assertEquals(64 to 48, MediaControl.artSize(64, 48)) // never upscaled
        assertEquals(1 to 96, MediaControl.artSize(1, 5000))
        assertEquals(0 to 0, MediaControl.artSize(0, 10))
    }

    @Test fun artUriPicksFirstQualityThatFits() {
        val tried = mutableListOf<Int>()
        val uri = MediaControl.artUri { q -> tried += q; ByteArray(if (q >= 70) 30_000 else 20_000) }
        assertNotNull(uri)
        assertEquals(listOf(85, 70, 55), tried)
        assertTrue(uri.startsWith(MediaControl.ART_PREFIX))
        assertEquals(20_000, MediaControl.artBytes(uri)?.size)
        assertNull(MediaControl.artUri { ByteArray(MediaControl.ART_MAX_BYTES + 1) })
        assertNull(MediaControl.artUri { null })
        assertEquals(MediaControl.ART_MAX_BYTES, MediaControl.artBytes(MediaControl.artUri { ByteArray(MediaControl.ART_MAX_BYTES) })?.size)
    }

    @Test fun artBytesRejectsOtherAndOversized() {
        assertNull(MediaControl.artBytes(null))
        assertNull(MediaControl.artBytes("data:image/png;base64,AAEC"))
        assertNull(MediaControl.artBytes("https://example.com/a.jpg"))
        assertNull(MediaControl.artBytes(MediaControl.ART_PREFIX + "!!!"))
        val big = MediaControl.ART_PREFIX + java.util.Base64.getEncoder().encodeToString(ByteArray(MediaControl.ART_MAX_BYTES + 10))
        assertNull(MediaControl.artBytes(big))
        assertEquals(3, MediaControl.artBytes(MediaControl.ART_PREFIX + "AAEC")?.size)
    }

    @Test fun changeDetection() {
        val m = OrbitJson.decodeFromString<Media>(json)
        val iso = { ms: Long -> Times.format(Instant.ofEpochMilli(ms)) }
        // the same track 10 s later, position moved on: not a change
        assertFalse(MediaControl.changed(m, m.copy(positionMs = 71_000, at = iso(at + 10_000)), at + 10_000))
        // seek
        assertTrue(MediaControl.changed(m, m.copy(positionMs = 150_000, at = iso(at + 10_000)), at + 10_000))
        assertTrue(MediaControl.changed(m, m.copy(state = MediaControl.PAUSED), at))
        assertTrue(MediaControl.changed(m, m.copy(title = "Other"), at))
        assertTrue(MediaControl.changed(m, m.copy(output = "Phone speaker"), at))
        assertTrue(MediaControl.changed(m, null, at))
        assertTrue(MediaControl.changed(null, m, at))
        assertFalse(MediaControl.changed(null, null, at))
    }
}
