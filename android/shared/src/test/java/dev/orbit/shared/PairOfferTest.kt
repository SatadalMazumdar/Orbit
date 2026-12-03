// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNotNull
import kotlin.test.assertNull

/** ONBOARDING 3: pair offers from a PC over Tailscale. */
class PairOfferTest {
    private var now = 1_000_000L
    private val offers = PairOffers { now }
    private val pc = "100.64.100.16"
    private fun uri(host: String = pc) = "orbit://pair?v=3&id=a1b2c3d4&name=Desk&host=$host&port=17800&code=ABCD-EFGH"

    private fun raw(body: String, path: String = PAIR_OFFER_PATH, method: String = "POST"): String =
        "$method $path HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: ${body.toByteArray().size}\r\n\r\n$body"

    private fun req(body: String, path: String = PAIR_OFFER_PATH, method: String = "POST"): HttpRequest =
        PairOffers.read(raw(body, path, method).byteInputStream())!!

    private fun offer(from: String = pc, u: String = uri(from), name: String = "DESK") =
        offers.handle(req("""{"v":1,"uri":"$u","name":"$name","kind":"pc"}"""), from)

    @Test
    fun acceptsAValidOffer() {
        val r = offer()
        assertEquals(202, r.response.status)
        assertEquals("{\"ok\":true}", r.response.body.decodeToString())
        val o = assertNotNull(r.offer)
        assertEquals("Desk", o.name) // the code's name, not the body's free text
        assertEquals(pc, o.from)
        assertEquals("ABCDEFGH", o.info.code)
        assertEquals(o, offers.current())
    }

    @Test
    fun refusesWhatItCantTrust() {
        assertEquals(403, offer(from = "192.168.1.5", u = uri("100.64.100.16")).response.status) // source outside the tailnet
        assertEquals(403, offer(from = "100.64.100.17", u = uri("100.64.100.16")).response.status) // offers another node
        assertEquals(403, offer(from = pc, u = uri("desk.tail1234.ts.net")).response.status) // a name, not its address
        assertEquals(400, offers.handle(req("""{"v":1,"uri":"${uri()}"}""", path = "/other"), pc).response.status)
        assertEquals(400, offers.handle(req("", method = "GET"), pc).response.status)
        assertEquals(400, offers.handle(req("""{"v":2,"uri":"${uri()}"}"""), pc).response.status)
        assertEquals(400, offers.handle(req("not json"), pc).response.status)
        assertEquals(400, offers.handle(req("""{"v":1,"uri":"orbit://pair?v=3&id=x&host=$pc&code=BAD"}"""), pc).response.status)
        assertEquals(400, offers.handle(req("""{"v":1,"uri":"orbit://phone?v=1&id=x"}"""), pc).response.status)
        assertNull(offers.current())
        // Over 4 KB: the parser refuses it before anything is read.
        val big = """{"v":1,"uri":"${uri()}","name":"${"x".repeat(5000)}"}"""
        assertEquals(413, assertFailsWith<HttpError> { req(big) }.status)
    }

    @Test
    fun tailnetRange() {
        listOf("100.64.0.1", "100.127.255.254", "100.64.100.16").forEach { assertEquals(true, Tailnet.isTailscaleIpv4(it), it) }
        listOf("100.63.255.255", "100.128.0.1", "10.0.0.1", "fd7a:115c:a1e0::1", "").forEach { assertEquals(false, Tailnet.isTailscaleIpv4(it), it) }
    }

    @Test
    fun oneOfferAtATime() {
        assertEquals(202, offer().response.status)
        val other = "100.64.102.2"
        assertEquals(409, offer(from = other).response.status)
        // The same PC again (a fresh code) replaces its own offer.
        val again = offer(name = "DESK 2")
        assertEquals(202, again.response.status)
        assertEquals(again.offer, offers.current())
        // Answered → free for the next sender.
        assertNotNull(offers.answer(again.offer!!.id, pair = true))
        assertEquals(202, offer(from = other).response.status)
    }

    @Test
    fun ignoreWindow() {
        val o = offer().offer!!
        assertNull(offers.answer(o.id + 1, pair = false)) // not the one showing
        assertEquals(o, offers.answer(o.id, pair = false))
        assertNull(offers.current())
        assertEquals(429, offer().response.status)
        now += 59_999
        assertEquals(429, offer().response.status)
        now += 1
        assertEquals(202, offer().response.status)
        // Pair doesn't ignore.
        offers.answer(offers.current()!!.id, pair = true)
        assertEquals(202, offer().response.status)
    }

    @Test
    fun offersExpire() {
        offer()
        now += PairOffers.OFFER_TTL_MS
        assertNull(offers.current())
        assertEquals(202, offer(from = "100.64.102.2").response.status)
    }

    @Test
    fun theNameIsTheCodesNeverTheBodys() {
        assertEquals("Desk", offer(name = " \u0007 ").offer?.name)
        // A node can't present itself under another PC's name while its code says something else.
        assertEquals("Desk", offer(name = "Ayan's real PC").offer?.name)
    }
}
