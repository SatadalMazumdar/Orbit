// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ModelTest {
    private val status = """
        { "id": "a1b2c3d4e5f60718", "name": "Desk PC", "hostname": "DESK", "kind": "pc", "os": "windows",
          "version": "1.0.0", "battery": { "level": 83, "charging": true, "plugged": true },
          "network": { "type": "wifi", "ssid": "Home", "signal": 78, "lanIp": "192.168.1.20",
                       "tailscaleIp": "100.64.100.16", "latencyMs": 34 },
          "wake": [ { "mac": "AA:BB:CC:DD:EE:FF", "broadcast": "192.168.1.255", "iface": "Ethernet" } ],
          "accessories": [ { "id": "bt:AABBCCDDEEFF", "name": "Galaxy Buds2 Pro", "kind": "earbuds",
                             "battery": { "level": 70, "charging": false, "plugged": false }, "connected": true } ],
          "uptimeSec": 5231,
          "actions": ["shutdown","restart","sleep","hibernate","lock","logoff","screen_off","cancel",
                      "mute","volume_down","volume_up","play_pause","next","previous","custom:steam"],
          "customActions": [ { "id": "steam", "label": "Open Steam" } ],
          "dryRun": false, "time": "2026-11-01T10:00:00Z", "futureField": {"x": 1} }
    """

    @Test fun statusFull() {
        val s = OrbitJson.decodeFromString<Status>(status)
        assertEquals("Desk PC", s.name)
        assertEquals(Battery(83, charging = true, plugged = true), s.battery)
        assertEquals(34, s.network?.latencyMs)
        assertEquals("192.168.1.255", s.wake.single().broadcast)
        assertEquals("earbuds", s.accessories.single().kind)
        assertEquals("Open Steam", s.customActions.single().label)
        assertEquals(5231L, s.uptimeSec)
        assertEquals(Instant.parse("2026-11-01T10:00:00Z"), Times.parse(s.time))
    }

    @Test fun deviceMinimalAndGoNulls() {
        // Go encodes a nil slice as null; omitempty drops the rest.
        val d = OrbitJson.decodeFromString<Device>(
            """{"id":"ts:n1","name":"NAS","kind":"server","source":"tailscale","agent":false,"online":true,
               "actions":null,"hidden":false,"updatedAt":"2026-11-01T09:59:40.123456789Z"}""",
        )
        assertEquals(emptyList(), d.actions)
        assertNull(d.battery); assertNull(d.network); assertNull(d.parentId); assertNull(d.wake)
        assertFalse(d.canWake); assertFalse(d.isAccessory)
        assertEquals(Instant.parse("2026-11-01T09:59:40.123456789Z"), d.updatedAtInstant)
    }

    @Test fun devicesResponse() {
        val r = OrbitJson.decodeFromString<DevicesResponse>(
            """{"self":"a1","devices":[
                {"id":"a1","name":"Desk PC","kind":"pc","source":"self","agent":true,"online":true,"port":47800,
                 "wake":{"mac":"AA:BB:CC:DD:EE:FF","broadcast":"192.168.1.255"},"actions":["shutdown","wake"],
                 "hidden":false,"updatedAt":"2026-11-01T09:59:40Z"},
                {"id":"acc:bt:AABBCCDDEEFF","name":"Buds","kind":"earbuds","source":"accessory","agent":false,
                 "online":true,"parentId":"android-3f2a","connected":true,"actions":[],"hidden":false,
                 "updatedAt":"2026-11-01T09:59:40Z"}],"time":"2026-11-01T10:00:00Z"}""",
        )
        assertEquals("a1", r.self)
        assertTrue(r.devices[0].canWake)
        assertEquals(47800, r.devices[0].port)
        assertTrue(r.devices[1].isAccessory)
        assertEquals(true, r.devices[1].connected)
    }

    @Test fun reportOmitsNulls() {
        val rep = Report(id = "android-0123456789abcdef", name = "Pixel 8", version = "1.0.0",
            network = NetInfo(type = "cellular", tailscaleIp = "100.64.104.2"), time = "2026-11-01T10:00:00Z")
        val json = encodeJson(rep)
        val obj: JsonObject = OrbitJson.parseToJsonElement(json).jsonObject
        assertFalse("battery" in obj)
        assertFalse("ssid" in obj.getValue("network").jsonObject)
        assertEquals(rep, OrbitJson.decodeFromString<Report>(json))
    }

    @Test fun times() {
        assertNotNull(Times.parse("2026-11-01T11:00:00+01:00"))
        assertEquals(Times.parse("2026-11-01T10:00:00Z"), Times.parse("2026-11-01T11:00:00+01:00"))
        assertNull(Times.parse("")); assertNull(Times.parse("yesterday"))
        assertEquals("2026-11-01T10:00:00Z", Times.format(Instant.parse("2026-11-01T10:00:00.987Z")))
    }
}
