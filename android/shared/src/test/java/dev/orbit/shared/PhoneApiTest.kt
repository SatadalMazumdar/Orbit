// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import java.io.ByteArrayInputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.security.KeyStore
import java.util.Base64
import java.util.concurrent.CopyOnWriteArrayList
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLServerSocket
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** PHONE-LINK 1–3: the phone-side API — auth, limits, trust, actions + events, msg, pairing; over plain HTTP and TLS. */
class PhoneApiTest {
    private val goodToken = Tokens.newToken()

    private class Fake(token: String) : PhoneBackend {
        override val selfId = "android-self"
        override val selfName = "Pixel 8"
        override val version = "3.1.0"
        var trust = PhoneTrust.FULL
        var consentAnswer = true
        val consents = CopyOnWriteArrayList<String>()
        val msgs = CopyOnWriteArrayList<Msg>()
        val paired = CopyOnWriteArrayList<PhonePairRequest>()
        private val hash = Tokens.hash(token)

        override fun peerByHash(hash: String) = if (Tokens.sameHash(hash, this.hash)) PhonePeer("android-peer", "Galaxy", trust) else null
        override fun peers() = listOf(PhonePeer("android-peer", "Galaxy", trust))
        override fun devices(peer: PhonePeer) = listOf(Device(selfId, selfName, Kinds.PHONE, source = "self", online = true, torch = false))
        override fun status(peer: PhonePeer) = Status(selfId, selfName, kind = Kinds.PHONE)
        override fun owns(deviceId: String) = deviceId == selfId || deviceId == "acc:bt:01"
        override fun consent(peer: PhonePeer, what: String): Boolean { consents += what; return consentAnswer }
        override fun msg(peer: PhonePeer, m: Msg) { msgs += m }
        override fun pair(req: PhonePairRequest, remoteIp: String): PhonePairResponse { paired += req; return PhonePairResponse("t".repeat(43), selfId, selfName) }
        var receiveShots = true
        var approved: (Msg) -> Boolean = { false }
        override fun refusal(peer: PhonePeer, m: Msg) = if (m.type == Msgs.PHONE_SHOT && !receiveShots) HttpError(409, "Off on $selfName") else null
        override fun preApproved(peer: PhonePeer, m: Msg) = approved(m)
    }

    private val loop = InetAddress.getLoopbackAddress()
    private val conn get() = MiniHttpServer.Conn(loop, loop)

    private fun req(method: String, path: String, body: String = "", token: String? = goodToken, ip: String = "127.0.0.1"): Pair<HttpRequest, MiniHttpServer.Conn> {
        val auth = token?.let { "Authorization: Bearer $it\r\n" }.orEmpty()
        val raw = "$method $path HTTP/1.1\r\nHost: x\r\n${auth}Content-Length: ${body.toByteArray().size}\r\n\r\n$body"
        return HttpParser.read(ByteArrayInputStream(raw.toByteArray()))!! to MiniHttpServer.Conn(InetAddress.getByName(ip), loop)
    }

    private fun api(fake: Fake, clock: () -> Long = { 0L }) = PhoneApi(fake, clock = clock, sleep = {}, keepAliveMs = 200)

    private fun PhoneApi.call(method: String, path: String, body: String = "", token: String? = goodToken, ip: String = "127.0.0.1"): HttpResponse {
        val (r, c) = req(method, path, body, token, ip)
        return handle(r, c)
    }

    private var ids = 0
    /** Each call is a new action (its own actionId): a repeated id would get the first answer replayed. */
    private fun action(a: String, extra: String = "", id: String = "a${++ids}") = """{"action":"$a","actionId":"$id"$extra}"""

    @Test
    fun authAndBadTokenLimit() {
        val fake = Fake(goodToken)
        val api = api(fake)
        assertEquals(200, api.call("GET", "/api/ping", token = null).status)
        assertEquals(401, api.call("GET", "/api/devices", token = null).status)
        assertEquals(401, api.call("GET", "/api/devices", token = "short").status)
        val (r, c) = req("GET", "/api/devices")
        assertEquals(200, api.handle(r, c).status)
        assertTrue(c.authed)
        // 10 bad tokens from one address within a minute → 429 there, even with the right token; others unaffected.
        repeat(10) { assertEquals(401, api.call("GET", "/api/status", token = Tokens.newToken(), ip = "10.0.0.5").status) }
        assertEquals(429, api.call("GET", "/api/status", ip = "10.0.0.5").status)
        assertEquals(200, api.call("GET", "/api/status", ip = "10.0.0.6").status)
        assertEquals(404, api.call("GET", "/api/nothing").status)
        assertEquals(405, api.call("POST", "/api/devices", "{}").status)
    }

    /** Remote-control scope (PhoneScope): no action of one phone runs on another, whatever the trust level. */
    @Test
    fun noPhoneControlsAnother() {
        val fake = Fake(goodToken)
        val api = api(fake)
        for (trust in PhoneTrust.LEVELS) {
            fake.trust = trust
            for (a in PhoneActions.ALL) {
                val extra = when (a) {
                    PhoneActions.VOLUME_SET -> ",\"value\":50"
                    PhoneActions.SOUND_MODE -> ",\"mode\":\"silent\""
                    PhoneActions.DND, PhoneActions.TORCH, PhoneActions.MUTE -> ",\"on\":true"
                    PhoneActions.MEDIA_SEEK -> ",\"positionMs\":1"
                    else -> ""
                }
                for (target in listOf("android-self", "acc%3Abt%3A01")) {
                    val r = api.call("POST", "/api/devices/$target/action", action(a, extra))
                    assertEquals(403, r.status, "$trust $a $target")
                    assertTrue(r.body.decodeToString().contains(PhoneScope.NO_CONTROL))
                }
            }
            // ring as a message is refused too (only PCs ring a phone)
            for (type in listOf(Msgs.RING, Msgs.RING_STOP)) {
                assertEquals(403, api.call("POST", "/api/msg", encodeJson(Msgs.create(type, "x", "x", "x", RingBody()))).status)
            }
        }
        assertTrue(fake.msgs.isEmpty())
        assertTrue(fake.consents.isEmpty())
    }

    @Test
    fun replayCacheWaitsForTheFirstRunAndForgetsThrows() {
        var now = 0L
        val cache = ReplayCache<Int>(ttlMs = 1000, max = 2, clock = { now })
        val started = java.util.concurrent.CountDownLatch(1)
        val release = java.util.concurrent.CountDownLatch(1)
        var runs = 0
        val first = Thread { cache.run("k") { runs++; started.countDown(); release.await(); 7 } }.apply { start() }
        started.await()
        var second = 0
        val waiter = Thread { second = cache.run("k") { runs++; 8 } }.apply { start() }
        Thread.sleep(50)
        release.countDown()
        first.join(2000); waiter.join(2000)
        assertEquals(7, second)
        assertEquals(1, runs)
        kotlin.test.assertFailsWith<IllegalStateException> { cache.run("bad") { error("boom") } }
        assertEquals(9, cache.run("bad") { 9 }) // a throw is forgotten: the retry runs
        now = 1000
        assertEquals(10, cache.run("k") { 10 }) // expired
        cache.run("x") { 0 }; cache.run("y") { 0 }
        assertEquals(2, cache.size)
    }

    @Test
    fun eventsCarryHello() {
        val fake = Fake(goodToken)
        val api = api(fake)
        val resp = api.call("GET", "/api/events")
        val stream = assertNotNull(resp.stream)
        val out = java.io.PipedOutputStream()
        val input = java.io.PipedInputStream(out, 1 shl 16)
        val events = CopyOnWriteArrayList<SseEvent>()
        val reader = Thread { runCatching { SseParser.read(input) { events += it } } }.apply { start() }
        val writer = Thread { runCatching { stream(EventStream(out)) }; runCatching { out.close() } }.apply { start() }
        Thread.sleep(150)
        api.publishDevices()
        Thread.sleep(150)
        api.hub.closeAll()
        writer.join(2000); reader.join(2000)
        assertEquals("hello", events.first().event)
        val hello = assertIs<LiveMsg.Hello>(LiveMsg.parse(events.first()))
        assertEquals("android-self", hello.devices!!.single().id)
        assertTrue(events.any { it.event == "devices" })
    }

    @Test
    fun msgSetsTheSenderAndIsLimitedToSafeTypes() {
        val fake = Fake(goodToken)
        val api = api(fake)
        val m = Msgs.create(Msgs.SHARE, "android-forged", "Forged", "x", ShareBody(kind = Msgs.SHARE_URL, url = "https://example.com"))
        assertEquals(200, api.call("POST", "/api/msg", encodeJson(m)).status)
        assertEquals("android-peer", fake.msgs.single().from)
        assertEquals("Galaxy", fake.msgs.single().fromName)
        assertEquals(Msgs.ORIGIN_REMOTE, fake.msgs.single().origin)
        val sms = Msgs.create(Msgs.SMS_SEND, "x", "x", "x", SmsSendBody(address = "1", body = "hi"))
        assertEquals(403, api.call("POST", "/api/msg", encodeJson(sms)).status)
        fake.trust = PhoneTrust.CONTROL
        assertEquals(403, api.call("POST", "/api/msg", encodeJson(m)).status) // control: no sharing
        assertEquals(403, api.call("POST", "/api/msg", encodeJson(Msgs.create(Msgs.RING, "x", "x", "x", RingBody()))).status) // no phone rings another
    }

    @Test
    fun phoneShotNeedsSharingAsksOnceAndCanBeRefused() {
        val fake = Fake(goodToken)
        val api = api(fake)
        val shot = Msgs.create(Msgs.PHONE_SHOT, "x", "x", "x", PcShotBody("Screenshot.png", 10, "a".repeat(64), "image/png"))
        val file = Msgs.create(Msgs.SHARE, "x", "x", "x", ShareBody(kind = Msgs.SHARE_FILE, name = "Screenshot.png", size = 10, fileId = "f", via = "pc"))
        assertEquals(200, api.call("POST", "/api/msg", encodeJson(shot)).status)
        fake.trust = PhoneTrust.CONTROL
        assertEquals(403, api.call("POST", "/api/msg", encodeJson(shot)).status) // control: no sharing
        fake.trust = PhoneTrust.ASK
        assertEquals(200, api.call("POST", "/api/msg", encodeJson(shot)).status)
        assertEquals(listOf("send you a screenshot"), fake.consents)
        // Its file: no second prompt once the announcement was allowed.
        fake.approved = { it.type == Msgs.SHARE }
        assertEquals(200, api.call("POST", "/api/msg", encodeJson(file)).status)
        assertEquals(1, fake.consents.size)
        // "Receive screenshots" off: 409 before any prompt.
        fake.receiveShots = false
        val r = api.call("POST", "/api/msg", encodeJson(shot))
        assertEquals(409, r.status)
        assertTrue(r.body.decodeToString().contains("Off on Pixel 8"))
        assertEquals(1, fake.consents.size)
    }

    @Test
    fun pairingCodeRulesAndRateLimit() {
        var now = 0L
        val fake = Fake(goodToken)
        val api = api(fake) { now }
        fun pairBody(code: String, id: String = "android-b", pin: String = "P".repeat(43), token: String = Tokens.newToken()) =
            encodeJson(PhonePairRequest(code, id, "Galaxy", pin, token, tsIp = "100.64.1.2"))
        assertEquals(401, api.call("POST", "/api/pair", pairBody("ABCDEFGH"), token = null).status) // no code issued
        val code = api.codes.issue().code
        assertEquals(400, api.call("POST", "/api/pair", pairBody(code, id = "android-self"), token = null).status)
        assertEquals(400, api.call("POST", "/api/pair", pairBody(code, pin = "short"), token = null).status)
        assertEquals(400, api.call("POST", "/api/pair", encodeJson(PhonePairRequest(code, "android-b", "G", "P".repeat(43), Tokens.newToken(), tsIp = "8.8.8.8")), token = null).status)
        assertEquals(400, api.call("POST", "/api/pair", pairBody(code, token = "x"), token = null).status)
        // 5 attempts per minute per address.
        assertEquals(429, api.call("POST", "/api/pair", pairBody(code), token = null).status)
        now += 60_000
        assertEquals(200, api.call("POST", "/api/pair", pairBody(code.lowercase().chunked(4).joinToString("-")), token = null, ip = "10.0.0.9").status)
        assertEquals("android-b", fake.paired.single().id)
        assertEquals(401, api.call("POST", "/api/pair", pairBody(code), token = null, ip = "10.0.0.10").status) // single use
        // Wrong codes from other addresses don't burn it for the device being paired (5 tries each)…
        val c2 = api.codes.issue().code
        repeat(5) { i -> api.call("POST", "/api/pair", pairBody("ZZZZZZZ$i"), token = null, ip = "10.1.0.$i") }
        assertEquals(200, api.call("POST", "/api/pair", pairBody(c2, id = "android-c"), token = null, ip = "10.2.0.1").status)
        // …but 30 in total do.
        val c2b = api.codes.issue().code
        repeat(30) { i -> api.call("POST", "/api/pair", pairBody("ZZZZZZ" + (10 + i)), token = null, ip = "10.1.1.$i") }
        assertEquals(401, api.call("POST", "/api/pair", pairBody(c2b), token = null, ip = "10.2.0.2").status)
        // Expiry.
        val c3 = api.codes.issue().code
        now += 5 * 60_000
        assertNull(api.codes.current())
        assertEquals(401, api.call("POST", "/api/pair", pairBody(c3), token = null, ip = "10.3.0.1").status)
    }

    // --- end to end over the listener with the app's client (OrbitApi): plain HTTP, then pinned TLS 1.3 ---

    private fun serve(fake: Fake, factory: (InetAddress, Int) -> ServerSocket): Pair<MiniHttpServer, Int> {
        val api = PhoneApi(fake, keepAliveMs = 300)
        val srv = MiniHttpServer(api::handle)
        srv.bind(listOf(loop), 0, factory) { _, _ -> true }
        return srv to srv.portOf(loop)!!
    }

    @Test
    fun clientRoundTripOverPlainSockets() = runBlocking {
        val fake = Fake(goodToken)
        val (srv, port) = serve(fake) { a, p -> ServerSocket(p, 50, a) }
        try {
            val client = OrbitApi("127.0.0.1", port, goodToken, 3000, allow = { true })
            val devs = assertIs<ApiResult.Ok<DevicesResponse>>(client.devices()).value
            assertEquals("android-self", devs.self)
            val r = client.deviceAction("android-self", ActionRequest(PhoneActions.SOUND_MODE, mode = SoundModes.VIBRATE, actionId = "x1"))
            assertEquals(403, assertIs<ApiResult.Err>(r).code) // no phone controls another (PhoneScope)
            val denied = OrbitApi("127.0.0.1", port, Tokens.newToken(), 3000, allow = { true }).devices()
            assertEquals(401, assertIs<ApiResult.Err>(denied).code)
            // Live stream: hello first.
            val got = CopyOnWriteArrayList<String>()
            val job = async { client.events { got += it.event } }
            withTimeout(3000) { while (got.isEmpty()) delay(20) }
            assertEquals("hello", got.first())
            job.cancel()
        } finally { srv.close() }
    }

    // Self-signed ECDSA P-256 with key (PKCS#12, password "orbit") and its pin — the same pair ConnectTest uses.
    private val p12 = Base64.getDecoder().decode("MIIEPAIBAzCCA/IGCSqGSIb3DQEHAaCCA+MEggPfMIID2zCCAooGCSqGSIb3DQEHBqCCAnswggJ3AgEAMIICcAYJKoZIhvcNAQcBMF8GCSqGSIb3DQEFDTBSMDEGCSqGSIb3DQEFDDAkBBAUxJYn10hNx7TbpSAMLDEMAgIIADAMBggqhkiG9w0CCQUAMB0GCWCGSAFlAwQBKgQQAsFnG5GW8faNQgcNiYyJ94CCAgDOUHvWdnv40lPS32lZ9//KPwaDvWMDCwnxaTo0p9QItU+86kh8+brk1YVSm5ypfVJI6H3tlzRpNBKCQQU9eLRA8FDKS4ENz+HlcCMfwSwbS2ew1rSNfrhRuZEV/qns20XWH5nYjZvwzoi7cOxaitPtFPiA0tHFRE+cNemaF4LNKjT7nnXm3WUtJc2i6oRTUc4j3oFNiCeMlc1in0/27pqJWUbd/NezcItHBdVGXHEwFT4Nv5I08guhHpRSftJyvvx+acUgMI1ubB51fgKStVtBoyTo8rPkJiaQ93qGEEW+bq0tI4YXK/fQHNwc+Zd6GQfEUlzHtBH+B5va9B73b3SfeGKxtzsXL+M8XsMmJfxuttQ/frVe/PpsV0KplNUEnF3mE58HGp8jHHY1O3/l0uF9GfoG8q8T+zcOoaGUGHL0gG7jqYRyRvZXK4lhg1KaqLRx/d5LtG2XaozS1gpA0CJwbPt3G/6pc0nT3cnfWbKpVQyoBsSZUbsB46Pd99VMqIDi6CPt4PLusr9k9oLeY91R5rmE7xAONePDXjBtS5qhmqRGkCg27gv7Yfji+7leFsSUnS2ORoUCMpWk1tLW4FIYJ1LNn5JTfQTsOcM6JPJADXLHFN2T4OyC/wnUxkpVv/KWUOT3jWRcDqL5eatZoUOaAHN9Atsq6kx0b+5L795QQzCCAUkGCSqGSIb3DQEHAaCCAToEggE2MIIBMjCCAS4GCyqGSIb3DQEMCgECoIH3MIH0MF8GCSqGSIb3DQEFDTBSMDEGCSqGSIb3DQEFDDAkBBA9xaWZoAbVwreCTGoqhKv3AgIIADAMBggqhkiG9w0CCQUAMB0GCWCGSAFlAwQBKgQQFo6VLYxeU9OUHua18cd52gSBkDpxlKrJ8OBhXBvVf/TWOJzJXIeXns2xpYS+0G6ue/KJORDQw6LJoGcLZhVYvaohDCGSYG7VA/CFtdHedmzuYqnFmPEgWbAl4rPyCbnK5iti1J+mpHb+Dwslq2BptTc0DQnGKM7aHCPAHuezyNsOHc8ugSCFQ7KitmBeq1AewOEo8yhFP8In/P+oztwOgBzaIDElMCMGCSqGSIb3DQEJFTEWBBQGsqtaylEqB502gSCELLPi8kfJ8TBBMDEwDQYJYIZIAWUDBAIBBQAEIDSNG9v/dSIafLiYxmvvgfAGa3opqLrB3VjHvlde4QOpBAjRHLaSID5fNgICCAA=")
    private val pin = "jbrGZFtW7EwObdlxMWM1SSoSXWd3CUNaR8meiCrjL-Q"

    @Test
    fun pinnedTls13EndToEnd() = runBlocking {
        val ks = KeyStore.getInstance("PKCS12").apply { load(p12.inputStream(), "orbit".toCharArray()) }
        val kmf = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm()).apply { init(ks, "orbit".toCharArray()) }
        val ctx = SSLContext.getInstance("TLS").apply { init(kmf.keyManagers, null, null) }
        val fake = Fake(goodToken)
        val (srv, port) = serve(fake) { a, p ->
            (ctx.serverSocketFactory.createServerSocket(p, 50, a) as SSLServerSocket).apply { enabledProtocols = arrayOf("TLSv1.3") }
        }
        try {
            val ok = OrbitApi("127.0.0.1", port, goodToken, 3000, allow = { true }, link = Link(pin = pin))
            assertEquals("orbit", assertIs<ApiResult.Ok<Ping>>(ok.ping()).value.app)
            assertIs<ApiResult.Ok<DevicesResponse>>(ok.devices())
            val pair = ok.phonePair(PhonePairRequest("WRONGCOD", "android-b", "G", "P".repeat(43), Tokens.newToken()))
            assertEquals(401, assertIs<ApiResult.Err>(pair).code)
            val wrongPin = OrbitApi("127.0.0.1", port, goodToken, 3000, allow = { true }, link = Link(pin = "A".repeat(43))).devices()
            assertTrue(assertIs<ApiResult.Err>(wrongPin).unreachable, "a different key never gets the token")
            assertTrue(fake.msgs.isEmpty())
        } finally { srv.close() }
    }
}
