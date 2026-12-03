// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.net.InetAddress
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** PROTOCOL 19.3 / 20.2: which network carries tokens to a tailnet address, and the Bluetooth proxy's secret gate. */
class TailnetNetworkTest {
    private fun ip(s: String): InetAddress = InetAddress.getByName(s)

    @Test fun vpnWithTailnetAddressIsPicked() {
        val wifi = Tailnet.NetView("wifi", vpn = false, addresses = listOf(ip("192.168.1.5")))
        val ts = Tailnet.NetView("tun0", vpn = true, addresses = listOf(ip("100.64.103.2"), ip("fd7a:115c:a1e0::1")))
        assertEquals("tun0", Tailnet.vpnNetwork(listOf(wifi, ts))?.net)
        assertEquals("100.64.103.2", Tailnet.ownIpv4(Tailnet.vpnNetwork(listOf(wifi, ts))))
    }

    @Test fun carrierCgnatIsNotTailscale() {
        // A hostile hotspot / carrier hands out 100.64/10 on a normal network: never counts as the tailnet.
        val cgnat = Tailnet.NetView("cell", vpn = false, addresses = listOf(ip("100.64.100.4")))
        assertNull(Tailnet.vpnNetwork(listOf(cgnat)))
        assertNull(Tailnet.ownIpv4(Tailnet.vpnNetwork(listOf(cgnat))))
    }

    @Test fun otherVpnIsNotTailscale() {
        val corp = Tailnet.NetView("corp", vpn = true, addresses = listOf(ip("10.8.0.2")))
        val outside = Tailnet.NetView("odd", vpn = true, addresses = listOf(ip("100.128.0.1"))) // just past 100.64/10
        assertNull(Tailnet.vpnNetwork(listOf(corp, outside)))
    }

    @Test fun ipv6OnlyTailnetCounts() {
        val ts = Tailnet.NetView("tun0", vpn = true, addresses = listOf(ip("fd7a:115c:a1e0:ab12::1")))
        assertNotNull(Tailnet.vpnNetwork(listOf(ts)))
        assertNull(Tailnet.ownIpv4(ts))
    }

    @Test fun resolveUsesTheGivenLookup() {
        // MagicDNS names are looked up on the VPN network; whatever it returns must still be inside the tailnet.
        assertEquals(listOf(ip("100.64.104.1")), Tailnet.resolve("desk.tail.ts.net", lookup = { arrayOf(ip("100.64.104.1")) }))
        assertNull(Tailnet.resolve("desk.tail.ts.net", lookup = { arrayOf(ip("100.64.104.1"), ip("8.8.8.8")) }))
        assertNull(Tailnet.resolve("desk.tail.ts.net", lookup = { throw java.net.UnknownHostException() }))
    }

    private fun head(vararg headers: String) =
        ("GET /api/status HTTP/1.1\r\n" + headers.joinToString("") { "$it\r\n" } + "\r\n").toByteArray(Charsets.ISO_8859_1)

    @Test fun proxyAdmitsOnlyItsSecretAndStripsIt() {
        val secret = Bt.newProxySecret()
        assertEquals(43, secret.length)
        val ok = head("Host: 127.0.0.1", "${Bt.PROXY_HEADER}: $secret", "Authorization: Bearer t")
        val out = assertNotNull(Bt.admit(ok, secret)).toString(Charsets.ISO_8859_1)
        assertEquals("GET /api/status HTTP/1.1\r\nHost: 127.0.0.1\r\nAuthorization: Bearer t\r\n\r\n", out)
        assertTrue(Bt.PROXY_HEADER !in out)
        assertNotNull(Bt.admit(head("x-orbit-proxy:$secret"), secret)) // header names are case-insensitive
        assertNull(Bt.admit(head("Host: 127.0.0.1"), secret))
        assertNull(Bt.admit(head("${Bt.PROXY_HEADER}: ${Bt.newProxySecret()}"), secret))
        assertNull(Bt.admit(head("${Bt.PROXY_HEADER}: $secret", "${Bt.PROXY_HEADER}: $secret"), secret))
        assertNull(Bt.admit(head("${Bt.PROXY_HEADER}: "), secret))
    }

    @Test fun headLength() {
        val h = head("Host: x")
        val withBody = h + "{}".toByteArray()
        assertEquals(h.size, Bt.headLength(withBody, withBody.size))
        assertEquals(-1, Bt.headLength(h, h.size - 1))
    }
}
