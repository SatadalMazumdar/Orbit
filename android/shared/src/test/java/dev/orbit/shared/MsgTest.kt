// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.time.Instant
import java.time.ZoneOffset
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MsgTest {
    @Test fun envelopeRoundTripAndTypedBody() {
        val json = """{"id":"1a2b3c4d5e6f7081","type":"share","from":"a1","fromName":"Desk PC","to":"*",
            "time":"2026-11-01T10:00:00Z","body":{"kind":"file","name":"x.zip","size":12,"fileId":"ff","via":"a1","extra":1}}"""
        val m = OrbitJson.decodeFromString<Msg>(json)
        val b = m.bodyAs<ShareBody>()!!
        assertEquals(Msgs.SHARE_FILE, b.kind)
        assertEquals(12L, b.size)
        assertEquals("a1", b.via)
        assertNull(m.bodyAs<NotificationKeyBody>()) // missing required key
        assertEquals(m, OrbitJson.decodeFromString<Msg>(encodeJson(m)))
    }

    // PROTOCOL 19.3: an agent marks messages another PC relayed; such a `from` never gets PC trust on the phone.
    @Test fun relayedByMarksUnverifiedSender() {
        val relayed = OrbitJson.decodeFromString<Msg>(
            """{"id":"1","type":"sms_send","from":"pc-2","to":"p","origin":"local","relayedBy":"pc-1"}""")
        assertTrue(relayed.isRelayed)
        assertEquals("pc-1", relayed.relayedBy)
        assertFalse(OrbitJson.decodeFromString<Msg>("""{"id":"2","type":"sms_send","from":"pc-2","to":"p"}""").isRelayed)
        assertFalse(relayed.copy(relayedBy = "pc-2").isRelayed)
    }

    @Test fun createOmitsNullBodyFields() {
        val m = Msgs.create(Msgs.RING, "android-1", "Pixel", "a1", RingBody())
        assertEquals(16, m.id.length)
        assertEquals("{}", m.body.toString())
        assertEquals("acc:bt:AA", Msgs.create(Msgs.RING, "x", "", "*", RingBody("acc:bt:AA")).bodyAs<RingBody>()?.target)
    }

    @Test fun shareKind() {
        assertEquals(Msgs.SHARE_URL, Msgs.shareKindOf(" https://example.com/a?b=c "))
        assertEquals(Msgs.SHARE_TEXT, Msgs.shareKindOf("look https://example.com"))
        assertEquals(Msgs.SHARE_TEXT, Msgs.shareKindOf("hello"))
    }

    @Test fun dispositionAndSafeNames() {
        assertEquals("a b.txt", Msgs.fileNameFromDisposition("attachment; filename*=UTF-8''a%20b.txt"))
        assertEquals("plain.txt", Msgs.fileNameFromDisposition("attachment; filename=\"plain.txt\""))
        assertEquals("evil.txt", Msgs.fileNameFromDisposition("attachment; filename=\"../../evil.txt\""))
        assertNull(Msgs.fileNameFromDisposition(null))
        assertNull(Msgs.safeFileName("..."))
    }

    @Test fun clipLimitsBytes() {
        val big = "é".repeat(Msgs.MAX_CLIPBOARD)
        val c = Msgs.clip(big)
        assertTrue(c.encodeToByteArray().size <= Msgs.MAX_CLIPBOARD)
        assertEquals("short", Msgs.clip("short"))
    }

    @Test fun distanceAndLeftBehind() {
        val home = Location(12.9716, 77.5946)
        val near = Location(12.9726, 77.5946, accuracyM = 10)   // ~111 m north
        val far = Location(12.9756, 77.5946, accuracyM = 20)    // ~445 m
        assertEquals(111.0, Geo.distanceM(home, near), 2.0)
        assertFalse(Alerts.leftBehind(home, near))
        assertTrue(Alerts.leftBehind(home, far))
        assertFalse(Alerts.leftBehind(home, far.copy(accuracyM = 5000).copy(lat = 12.9737))) // 233 m but coarse fix
    }

    @Test fun batteryCrossings() {
        assertTrue(Alerts.lowBatteryCrossed(Battery(16), Battery(15)))
        assertFalse(Alerts.lowBatteryCrossed(Battery(15), Battery(14)))     // already low
        assertFalse(Alerts.lowBatteryCrossed(null, Battery(10)))            // unknown before
        assertFalse(Alerts.lowBatteryCrossed(Battery(20), Battery(10, charging = true)))
        assertTrue(Alerts.lowBatteryCrossed(Battery(14, charging = true), Battery(14)))
        assertTrue(Alerts.fullyCharged(Battery(99, true, true), Battery(100, false, true)))
        assertFalse(Alerts.fullyCharged(Battery(100, false, true), Battery(100, false, true)))
        assertFalse(Alerts.fullyCharged(Battery(99), Battery(100)))         // not plugged
    }

    @Test fun locationFieldsAreOptional() {
        val r = OrbitJson.decodeFromString<Report>("""{"id":"android-1","name":"P","location":{"lat":1.5,"lon":2.5,"source":"gps"},
            "accessories":[{"id":"bt:AA","lastConnected":"2026-11-01T10:00:00Z","location":{"lat":1,"lon":2,"source":"disconnect"}}]}""")
        assertEquals(1.5, r.location?.lat)
        assertEquals("disconnect", r.accessories.single().location?.source)
        assertFalse("location" in encodeJson(Report(id = "a", name = "b")))
        assertEquals("https://maps.google.com/?q=1.5,2.5", r.location?.mapsUrl)
    }

    @Test fun lastSeenLabel() {
        val now = Instant.parse("2026-11-01T12:00:00Z")
        val d = Device(id = "acc:bt:AA", source = "accessory", parentId = "p", connected = false,
            lastConnected = "2026-11-01T10:42:00Z", location = Location(1.0, 2.0))
        assertEquals("Last seen 10:42", Format.lastSeen(d, now, ZoneOffset.UTC))
        assertEquals("", Format.lastSeen(d.copy(connected = true, online = true), now, ZoneOffset.UTC))
        assertEquals("", Format.lastSeen(Device(id = "x"), now, ZoneOffset.UTC))
    }

    @Test fun byteSizes() {
        assertEquals("512 B", Format.bytes(512))
        assertEquals("2 KB", Format.bytes(2048))
        assertEquals("1.5 MB", Format.bytes(1572864))
    }

    @Test fun smsAndCallBodies() {
        val m = Msgs.create(Msgs.CALL, "android-1", "Pixel", Msgs.ALL, CallBody("c1", Msgs.CALL_RINGING, incoming = true, time = "2026-11-01T10:00:00Z"))
        assertEquals("""{"callId":"c1","state":"ringing","incoming":true,"time":"2026-11-01T10:00:00Z"}""", m.body.toString())
        val a = OrbitJson.decodeFromString<Msg>("""{"id":"x","type":"call_action","from":"a1","body":{"action":"dial","number":"+1555"}}""")
        assertEquals(CallActionBody(action = Msgs.CALL_DIAL, number = "+1555"), a.bodyAs<CallActionBody>())
        val s = OrbitJson.decodeFromString<Msg>("""{"id":"y","type":"sms_send","from":"a1","body":{"requestId":"r","address":"+1","body":"hi"}}""")
        assertEquals("hi", s.bodyAs<SmsSendBody>()?.body)
        val r = encodeJson(Report(id = "a", name = "b", btName = "Pixel 8", telephony = true))
        assertTrue("\"btName\":\"Pixel 8\"" in r && "\"telephony\":true" in r)
        assertFalse("telephony" in encodeJson(Report(id = "a", name = "b")))
    }
}
