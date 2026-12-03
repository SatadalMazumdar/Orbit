// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.coroutines.runBlocking
import java.io.ByteArrayInputStream
import java.net.InetAddress
import java.security.KeyStore
import java.security.cert.CertificateException
import java.security.cert.CertificateFactory
import java.security.cert.X509Certificate
import java.util.Base64
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLServerSocket
import kotlin.concurrent.thread
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** PROTOCOL 20: pins, QR v3, private addresses, discovery replies, stored connection details, pinned HTTPS. */
class ConnectTest {
    // Self-signed ECDSA P-256, CN "Orbit a1b2c3d4e5f60718" (openssl); PIN = base64url(sha256(DER)) from openssl dgst.
    private val der = Base64.getDecoder().decode("MIIBlzCCAT2gAwIBAgIUV0XibOy6OsqCNhkRX7jNUPzbwAswCgYIKoZIzj0EAwIwITEfMB0GA1UEAwwWT3JiaXQgYTFiMmMzZDRlNWY2MDcxODAeFw0yNjExMDIxMzA5MTNaFw00NjEwMjgxMzA5MTNaMCExHzAdBgNVBAMMFk9yYml0IGExYjJjM2Q0ZTVmNjA3MTgwWTATBgcqhkjOPQIBBggqhkjOPQMBBwNCAARBjdSyOp7r0m6ajQ5KWT1YQ87ltIH4JsXjOPsAamz5W6Uxm6zMzFJr1YCErQXsup4VZyV2BOEE6rX9sQEYCrRao1MwUTAdBgNVHQ4EFgQUBuMhwV3tS+qfrO8Wg6BPv4mk7B4wHwYDVR0jBBgwFoAUBuMhwV3tS+qfrO8Wg6BPv4mk7B4wDwYDVR0TAQH/BAUwAwEB/zAKBggqhkjOPQQDAgNIADBFAiEAgGtJXN5EC8PGR8wccJAP6UYtqjDmjmWVS8fnJj8u8sICIChkeLgXnNwhmTNtaJC5QSf/HOPtBAbWehZ84lD/hKnY")
    private val pin = "jbrGZFtW7EwObdlxMWM1SSoSXWd3CUNaR8meiCrjL-Q"
    /** The same certificate with its key, PKCS#12, password "orbit". */
    private val p12 = Base64.getDecoder().decode("MIIEPAIBAzCCA/IGCSqGSIb3DQEHAaCCA+MEggPfMIID2zCCAooGCSqGSIb3DQEHBqCCAnswggJ3AgEAMIICcAYJKoZIhvcNAQcBMF8GCSqGSIb3DQEFDTBSMDEGCSqGSIb3DQEFDDAkBBAUxJYn10hNx7TbpSAMLDEMAgIIADAMBggqhkiG9w0CCQUAMB0GCWCGSAFlAwQBKgQQAsFnG5GW8faNQgcNiYyJ94CCAgDOUHvWdnv40lPS32lZ9//KPwaDvWMDCwnxaTo0p9QItU+86kh8+brk1YVSm5ypfVJI6H3tlzRpNBKCQQU9eLRA8FDKS4ENz+HlcCMfwSwbS2ew1rSNfrhRuZEV/qns20XWH5nYjZvwzoi7cOxaitPtFPiA0tHFRE+cNemaF4LNKjT7nnXm3WUtJc2i6oRTUc4j3oFNiCeMlc1in0/27pqJWUbd/NezcItHBdVGXHEwFT4Nv5I08guhHpRSftJyvvx+acUgMI1ubB51fgKStVtBoyTo8rPkJiaQ93qGEEW+bq0tI4YXK/fQHNwc+Zd6GQfEUlzHtBH+B5va9B73b3SfeGKxtzsXL+M8XsMmJfxuttQ/frVe/PpsV0KplNUEnF3mE58HGp8jHHY1O3/l0uF9GfoG8q8T+zcOoaGUGHL0gG7jqYRyRvZXK4lhg1KaqLRx/d5LtG2XaozS1gpA0CJwbPt3G/6pc0nT3cnfWbKpVQyoBsSZUbsB46Pd99VMqIDi6CPt4PLusr9k9oLeY91R5rmE7xAONePDXjBtS5qhmqRGkCg27gv7Yfji+7leFsSUnS2ORoUCMpWk1tLW4FIYJ1LNn5JTfQTsOcM6JPJADXLHFN2T4OyC/wnUxkpVv/KWUOT3jWRcDqL5eatZoUOaAHN9Atsq6kx0b+5L795QQzCCAUkGCSqGSIb3DQEHAaCCAToEggE2MIIBMjCCAS4GCyqGSIb3DQEMCgECoIH3MIH0MF8GCSqGSIb3DQEFDTBSMDEGCSqGSIb3DQEFDDAkBBA9xaWZoAbVwreCTGoqhKv3AgIIADAMBggqhkiG9w0CCQUAMB0GCWCGSAFlAwQBKgQQFo6VLYxeU9OUHua18cd52gSBkDpxlKrJ8OBhXBvVf/TWOJzJXIeXns2xpYS+0G6ue/KJORDQw6LJoGcLZhVYvaohDCGSYG7VA/CFtdHedmzuYqnFmPEgWbAl4rPyCbnK5iti1J+mpHb+Dwslq2BptTc0DQnGKM7aHCPAHuezyNsOHc8ugSCFQ7KitmBeq1AewOEo8yhFP8In/P+oztwOgBzaIDElMCMGCSqGSIb3DQEJFTEWBBQGsqtaylEqB502gSCELLPi8kfJ8TBBMDEwDQYJYIZIAWUDBAIBBQAEIDSNG9v/dSIafLiYxmvvgfAGa3opqLrB3VjHvlde4QOpBAjRHLaSID5fNgICCAA=")
    private val otherPin = "A".repeat(43)

    private fun cert(): X509Certificate =
        CertificateFactory.getInstance("X.509").generateCertificate(ByteArrayInputStream(der)) as X509Certificate

    @Test
    fun pinOfDer() {
        assertEquals(pin, Pin.of(der))
        assertEquals(43, pin.length)
        assertTrue(Pin.isValid(pin))
        assertTrue(Pin.matches(der, pin))
        assertFalse(Pin.matches(der, otherPin))
        assertFalse(Pin.isValid(pin + "="))
        assertFalse(Pin.isValid(pin.dropLast(1) + "+"))
        assertFalse(Pin.isValid(null))
    }

    @Test
    fun trustManagerAcceptsOnlyThePinnedCert() {
        Pin.TrustManager(pin).checkServerTrusted(arrayOf(cert()), "ECDHE_ECDSA")
        assertFailsWith<CertificateException> { Pin.TrustManager(otherPin).checkServerTrusted(arrayOf(cert()), "ECDHE_ECDSA") }
        assertFailsWith<CertificateException> { Pin.TrustManager(pin).checkServerTrusted(emptyArray(), "ECDHE_ECDSA") }
        assertFailsWith<CertificateException> { Pin.TrustManager(pin).checkClientTrusted(arrayOf(cert()), "ECDHE_ECDSA") }
    }

    @Test
    fun qrV3() {
        val p = PairUri.parse(
            "orbit://pair?v=3&id=a1b2c3d4e5f60718&name=Desk%20PC&host=100.64.100.16&port=17800&code=ABCD-EFGH" +
                "&lan=192.168.1.20,8.8.8.8,10.0.0.5&lport=17901&pin=$pin&bt=aa:bb:cc:dd:ee:ff",
        )
        assertNotNull(p)
        assertEquals("100.64.100.16", p.host)
        assertEquals(listOf("192.168.1.20", "10.0.0.5"), p.lanIps) // public addresses dropped
        assertEquals(17901, p.lanPort)
        assertEquals(pin, p.pin)
        assertEquals("AA:BB:CC:DD:EE:FF", p.btAddr)
        assertFalse(p.overLan)

        // Empty host: pairs over the home network; needs lan + a valid pin.
        val lan = PairUri.parse("orbit://pair?v=3&id=x1&name=PC&host=&port=17800&code=ABCDEFGH&lan=192.168.1.20&pin=$pin")
        assertNotNull(lan)
        assertTrue(lan.overLan)
        assertEquals("192.168.1.20", lan.address)
        assertEquals(Lan.DEFAULT_PORT, lan.lanPort)
        assertNull(PairUri.parse("orbit://pair?v=3&id=x1&host=&code=ABCDEFGH&lan=192.168.1.20"))
        assertNull(PairUri.parse("orbit://pair?v=3&id=x1&host=&code=ABCDEFGH&lan=192.168.1.20&pin=short"))
        assertNull(PairUri.parse("orbit://pair?v=3&id=x1&host=&code=ABCDEFGH&lan=8.8.8.8&pin=$pin"))
        assertNull(PairUri.parse("orbit://pair?v=3&id=x1&code=ABCDEFGH"))
        // A non-tailnet host is still refused.
        assertNull(PairUri.parse("orbit://pair?v=3&id=x1&host=192.168.1.20&code=ABCDEFGH&lan=192.168.1.20&pin=$pin"))
        // Bad bt is ignored, not fatal.
        assertNull(PairUri.parse("orbit://pair?v=3&id=x1&host=100.64.100.16&code=ABCDEFGH&bt=nope")!!.btAddr)
    }

    @Test
    fun qrV2StillWorksAndIgnoresV3Params() {
        val p = PairUri.parse("orbit://pair?v=2&id=a1&host=100.64.100.16&code=ABCDEFGH&lan=192.168.1.2&pin=$pin&bt=AA:BB:CC:DD:EE:FF")
        assertEquals(PairInfo("a1", "a1", "100.64.100.16", DEFAULT_PORT, "ABCDEFGH"), p)
        assertNull(PairUri.parse("orbit://pair?v=2&id=a1&host=&code=ABCDEFGH&lan=192.168.1.2&pin=$pin"))
    }

    @Test
    fun privateAddresses() {
        fun a(s: String) = InetAddress.getByName(s)
        listOf("10.0.0.1", "10.255.255.255", "172.16.0.1", "172.31.255.254", "192.168.1.20", "fc00::1", "fd12:3456::1", "fe80::1", "febf::1")
            .forEach { assertTrue(Lan.isPrivate(a(it)), it) }
        listOf("172.15.0.1", "172.32.0.1", "192.169.0.1", "11.0.0.1", "8.8.8.8", "100.64.100.16", "127.0.0.1", "169.254.1.1",
            "fe00::1", "fec0::1", "2001:db8::1", "::1", "fe7a::1")
            .forEach { assertFalse(Lan.isPrivate(a(it)), it) }
        assertTrue(Lan.isPrivateLiteral("192.168.1.20"))
        assertTrue(Lan.isPrivateLiteral("[fd00::5]"))
        assertFalse(Lan.isPrivateLiteral("192.168.1.256"))
        assertFalse(Lan.isPrivateLiteral("fe80::1%wlan0"))
        assertFalse(Lan.isPrivateLiteral("desk-pc.local")) // never looked up
        assertFalse(Lan.isPrivateLiteral(""))
        assertEquals(listOf("192.168.1.20", "10.0.0.5"), Lan.privateIps(listOf(" 192.168.1.20", "8.8.8.8", "10.0.0.5", "192.168.1.20")))
        assertEquals("192.168.1.255", Lan.broadcastOf(a("192.168.1.20"), 24)?.hostAddress)
        assertEquals("10.0.63.255", Lan.broadcastOf(a("10.0.12.7"), 18)?.hostAddress)
        assertNull(Lan.broadcastOf(a("fd00::1"), 64))
    }

    @Test
    fun discoveryReplies() {
        val from = InetAddress.getByName("192.168.1.20")
        fun reply(json: String, src: InetAddress = from) = LanDiscovery.accept(json.encodeToByteArray(), src, "a1b2", pin)
        val ok = """{"orbit":"here","v":1,"id":"a1b2","port":17801,"pin":"$pin"}"""
        assertEquals(LanDiscovery.Hit("192.168.1.20", 17801), reply(ok))
        assertNull(reply(ok.replace("a1b2", "zzzz"))) // another agent
        assertNull(reply(ok.replace(pin, otherPin))) // key not the paired one
        assertNull(reply(ok.replace("\"here\"", "\"discover\"")))
        assertNull(reply(ok.replace("\"v\":1", "\"v\":2")))
        assertNull(reply(ok.replace("17801", "70000")))
        assertNull(reply(ok, InetAddress.getByName("8.8.8.8"))) // public source
        assertNull(reply("not json"))
        assertNull(LanDiscovery.accept(ByteArray(2000), from, "a1b2", pin))
        assertEquals("""{"orbit":"discover","v":1}""", LanDiscovery.REQUEST.decodeToString())
    }

    @Test
    fun storedLinksPinRule() {
        val info = ConnectInfo(LanConnect(true, 17801, listOf("192.168.1.20", "1.2.3.4"), pin), BtConnect(true, "aa-bb-cc-dd-ee-ff"))
        val first = PeerLinks().merge(info, trusted = false) // nothing stored yet: learned from any transport
        assertEquals(PeerLinks(listOf("192.168.1.20"), 17801, pin, "AA:BB:CC:DD:EE:FF", false, Bt.STATE_ON), first)
        assertTrue(first.lanUsable)
        val changed = ConnectInfo(LanConnect(true, 17801, listOf("192.168.1.21"), otherPin))
        assertEquals(pin, first.merge(changed, trusted = false).pin) // only over Tailscale
        assertEquals(listOf("192.168.1.21"), first.merge(changed, trusted = false).lanIps)
        assertEquals(otherPin, first.merge(changed, trusted = true).pin)
        // Transports off on the PC: addresses dropped, pin and Bluetooth address kept, Bluetooth marked off.
        val off = first.merge(ConnectInfo(), trusted = true)
        assertEquals(pin, off.pin)
        assertFalse(off.lanUsable)
        assertEquals("AA:BB:CC:DD:EE:FF", off.btAddr)
        assertTrue(off.btOff)
        assertNull(off.btState)
        assertEquals(first, first.merge(null, trusted = true)) // older agent: unchanged
        // QR is trusted.
        val qr = PairUri.parse("orbit://pair?v=3&id=x1&host=&code=ABCDEFGH&lan=10.0.0.9&pin=$otherPin")!!
        assertEquals(PeerLinks(listOf("10.0.0.9"), Lan.DEFAULT_PORT, otherPin, "AA:BB:CC:DD:EE:FF", false, Bt.STATE_ON), first.merge(qr))
    }

    @Test
    fun storedLinksBluetoothRules() {
        val addr = "AA:BB:CC:DD:EE:FF"
        val none = PeerLinks()
        // On: address stored (normalized), on; a different address replaces it (the PC's radio can change).
        val on = none.merge(ConnectInfo(bt = BtConnect(true, "aa:bb:cc:dd:ee:ff", "on")), trusted = true)
        assertEquals(addr, on.btAddr)
        assertFalse(on.btOff)
        assertEquals(Bt.STATE_ON, on.btState)
        val moved = on.merge(ConnectInfo(bt = BtConnect(true, "11-22-33-44-55-66")), trusted = false)
        assertEquals("11:22:33:44:55:66", moved.btAddr)
        assertEquals(Bt.STATE_ON, moved.btState) // older agent: no state while on
        assertEquals(addr, none.merge(ConnectInfo(bt = BtConnect(true, addr)), trusted = false).btAddr) // first over LAN
        assertEquals(addr, on.merge(ConnectInfo(bt = BtConnect(true, "nope")), trusted = true).btAddr) // bad: kept
        // Off with a state: address kept (or updated when a valid one is given), state remembered.
        val radioOff = on.merge(ConnectInfo(bt = BtConnect(false, null, "radio_off")), trusted = true)
        assertEquals(addr, radioOff.btAddr)
        assertTrue(radioOff.btOff)
        assertEquals(Bt.STATE_RADIO_OFF, radioOff.btState)
        val offNew = on.merge(ConnectInfo(bt = BtConnect(false, "11:22:33:44:55:66", "off")), trusted = true)
        assertEquals("11:22:33:44:55:66", offNew.btAddr)
        assertEquals(Bt.STATE_OFF, offNew.btState)
        val noRadio = none.merge(ConnectInfo(bt = BtConnect(false, null, "no_radio")), trusted = true)
        assertNull(noRadio.btAddr)
        assertTrue(noRadio.btOff)
        assertEquals(Bt.STATE_NO_RADIO, noRadio.btState)
        assertEquals(Bt.STATE_ERROR, on.merge(ConnectInfo(bt = BtConnect(false, addr, "ERROR")), trusted = true).btState)
        assertNull(on.merge(ConnectInfo(bt = BtConnect(false, addr, "weird")), trusted = true).btState) // unknown: not stored
        // Omitted: off, no state, address kept.
        val omitted = radioOff.merge(ConnectInfo(), trusted = true)
        assertEquals(addr, omitted.btAddr)
        assertTrue(omitted.btOff)
        assertNull(omitted.btState)
        // Back on.
        val back = omitted.merge(ConnectInfo(bt = BtConnect(true, addr, "on")), trusted = true)
        assertFalse(back.btOff)
        assertEquals(Bt.STATE_ON, back.btState)
        // Only statuses over Tailscale or the pinned home network count; never one that came over Bluetooth.
        val c = ConnectInfo(bt = BtConnect(true, "11:22:33:44:55:66", "on"))
        assertEquals("11:22:33:44:55:66", on.mergeStatus(c, Transport.TAILSCALE).btAddr)
        assertEquals("11:22:33:44:55:66", on.mergeStatus(c, Transport.LAN).btAddr)
        assertEquals(on, on.mergeStatus(c, Transport.BLUETOOTH))
        assertEquals(on, on.mergeStatus(c, null))
        assertEquals(none, none.mergeStatus(c, Transport.BLUETOOTH)) // a pre-Bluetooth pairing learns nothing over it
        assertEquals(addr, none.mergeStatus(ConnectInfo(bt = BtConnect(true, addr)), Transport.TAILSCALE).btAddr)
        // A new pin still needs Tailscale.
        val lan = ConnectInfo(LanConnect(true, 17801, listOf("192.168.1.20"), pin))
        val pinned = none.mergeStatus(lan, Transport.LAN)
        assertEquals(pin, pinned.mergeStatus(ConnectInfo(LanConnect(true, 17801, emptyList(), otherPin)), Transport.LAN).pin)
        assertEquals(otherPin, pinned.mergeStatus(ConnectInfo(LanConnect(true, 17801, emptyList(), otherPin)), Transport.TAILSCALE).pin)
        // A QR address clears the PC's off state.
        val qr = PairUri.parse("orbit://pair?v=3&id=x1&host=100.64.100.16&code=ABCDEFGH&bt=11:22:33:44:55:66")!!
        assertEquals(PeerLinks(btAddr = "11:22:33:44:55:66"), radioOff.copy(btAddr = null).merge(qr))
    }

    @Test
    fun statusConnectDecodes() {
        val st = decodeJsonOrNull<Status>(
            """{"id":"a","connect":{"lan":{"on":true,"port":17801,"ips":["192.168.1.20"],"pin":"$pin","x":1},"bt":{"on":true,"addr":"AA:BB:CC:DD:EE:FF"}}}""",
        )
        assertEquals(17801, st?.connect?.lan?.port)
        assertEquals("AA:BB:CC:DD:EE:FF", st?.connect?.bt?.addr)
        assertNull(st?.connect?.bt?.state)
        val v27 = decodeJsonOrNull<Status>("""{"id":"a","connect":{"bt":{"on":false,"addr":"AA:BB:CC:DD:EE:FF","state":"radio_off"}}}""")
        assertEquals(BtConnect(false, "AA:BB:CC:DD:EE:FF", "radio_off"), v27?.connect?.bt)
        assertNull(decodeJsonOrNull<Status>("""{"id":"a"}""")?.connect)
    }

    @Test
    fun macs() {
        assertEquals("AA:BB:CC:DD:EE:FF", Bt.normalizeMac("aa:bb:cc:dd:ee:ff"))
        assertEquals("AA:BB:CC:DD:EE:FF", Bt.normalizeMac("AABBCCDDEEFF"))
        assertNull(Bt.normalizeMac("AA:BB:CC:DD:EE"))
        assertNull(Bt.normalizeMac("GG:BB:CC:DD:EE:FF"))
    }

    @Test
    fun metaLineShowsTransport() {
        val d = Device("a", "Desk", kind = "pc", agent = true, online = true, network = NetInfo(type = "wifi", ssid = "Home", latencyMs = 34))
        assertEquals("Wi-Fi · Home network · 34 ms", Format.metaLine(d, via = Transport.LAN))
        assertEquals("Bluetooth · 34 ms", Format.metaLine(d, via = Transport.BLUETOOTH))
        assertEquals(Format.metaLine(d), Format.metaLine(d, via = Transport.TAILSCALE))
    }

    /** TLS 1.3 server with the fixture key on loopback; answers every request with a ping. */
    private fun tlsServer(): SSLServerSocket {
        val ks = KeyStore.getInstance("PKCS12").apply { load(p12.inputStream(), "orbit".toCharArray()) }
        val kmf = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm()).apply { init(ks, "orbit".toCharArray()) }
        val ctx = SSLContext.getInstance("TLS").apply { init(kmf.keyManagers, null, null) }
        val server = ctx.serverSocketFactory.createServerSocket(0, 10, InetAddress.getLoopbackAddress()) as SSLServerSocket
        server.enabledProtocols = arrayOf("TLSv1.3")
        thread(isDaemon = true) {
            while (!server.isClosed) {
                val s = runCatching { server.accept() }.getOrNull() ?: break
                thread(isDaemon = true) {
                    runCatching {
                        s.use { sock ->
                            val r = sock.getInputStream().bufferedReader()
                            while (r.readLine()?.isNotEmpty() == true) Unit
                            val body = """{"app":"orbit","proto":2,"id":"a1b2c3d4e5f60718","name":"Desk"}""".encodeToByteArray()
                            sock.getOutputStream().apply {
                                write("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: ${body.size}\r\nConnection: close\r\n\r\n".encodeToByteArray())
                                write(body); flush()
                            }
                        }
                    }
                }
            }
        }
        return server
    }

    @Test
    fun pinnedHttps(): Unit = runBlocking {
        tlsServer().use { server ->
            val loopback: (InetAddress) -> Boolean = { it.isLoopbackAddress }
            val ok = OrbitApi("127.0.0.1", server.localPort, null, 3000, loopback, Link(pin = pin)).ping()
            assertIs<ApiResult.Ok<Ping>>(ok)
            assertEquals("a1b2c3d4e5f60718", ok.value.id)

            val wrong = OrbitApi("127.0.0.1", server.localPort, "tok", 3000, loopback, Link(pin = otherPin)).ping()
            assertIs<ApiResult.Err>(wrong)
            assertTrue(wrong.unreachable) // nothing was sent: another transport may be tried
            assertEquals("The PC's key changed (pair it again)", wrong.message)

            // Without a pin the client speaks plain HTTP: no silent downgrade to an unpinned TLS session.
            assertIs<ApiResult.Err>(OrbitApi("127.0.0.1", server.localPort, null, 2000, loopback).ping())
        }
    }

    @Test
    fun connectFailureIsUnreachable(): Unit = runBlocking {
        val port = java.net.ServerSocket(0).use { it.localPort }
        val r = OrbitApi("127.0.0.1", port, null, 1000, { it.isLoopbackAddress }).ping()
        assertIs<ApiResult.Err>(r)
        assertTrue(r.unreachable)
        val denied = OrbitApi("192.168.1.20", 17801, null, 1000, Tailnet::isTailnet).ping()
        assertTrue((denied as ApiResult.Err).unreachable)
    }
}
