// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.io.ByteArrayInputStream
import java.io.InputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** PHONE-LINK 1: the minimal HTTP/1.1 parser, limits and the listener's connection rules. */
class MiniHttpTest {
    private fun parse(s: String, maxBody: Int = HttpParser.MAX_BODY) = HttpParser.read(ByteArrayInputStream(s.toByteArray(Charsets.ISO_8859_1)), maxBody)
    private fun status(s: String, maxBody: Int = HttpParser.MAX_BODY) = assertFailsWith<HttpError> { parse(s, maxBody) }.status

    @Test
    fun parsesGetWithQueryAndHeaders() {
        val r = assertNotNull(parse("GET /api/devices/acc%3Abt%3A01/action?x=1&y=a%20b HTTP/1.1\r\nHost: p\r\nAuthorization: Bearer abc\r\n\r\n"))
        assertEquals("GET", r.method)
        assertEquals(listOf("api", "devices", "acc:bt:01", "action"), r.segments)
        assertEquals(mapOf("x" to "1", "y" to "a b"), r.query)
        assertEquals("Bearer abc", r.header("AUTHORIZATION"))
        assertTrue(r.keepAlive)
        assertEquals(0, r.body.size)
    }

    @Test
    fun parsesPostBodyAndConnectionClose() {
        val r = assertNotNull(parse("POST /api/msg HTTP/1.1\r\nHost: p\r\nContent-Length: 5\r\nConnection: close\r\n\r\nhelloEXTRA"))
        assertEquals("hello", r.bodyText)
        assertFalse(r.keepAlive)
        // HTTP/1.0 keeps alive only when asked; bare LF line ends are accepted.
        val old = assertNotNull(parse("GET /api/ping HTTP/1.0\n\n"))
        assertFalse(old.keepAlive)
    }

    @Test
    fun cleanEofIsNull() {
        assertNull(parse(""))
        assertNull(parse("\r\n"))
    }

    @Test
    fun limitsAndMalformedRequests() {
        assertEquals(413, status("POST /a HTTP/1.1\r\nHost: p\r\nContent-Length: 65537\r\n\r\n"))
        assertEquals(413, status("POST /a HTTP/1.1\r\nHost: p\r\nContent-Length: 11\r\n\r\nhello world", maxBody = 10))
        assertEquals(431, status("GET /a HTTP/1.1\r\nHost: p\r\nX: ${"a".repeat(9000)}\r\n\r\n"))
        assertEquals(431, status("GET /a HTTP/1.1\r\nHost: p\r\n" + (1..60).joinToString("") { "X$it: 1\r\n" } + "\r\n"))
        assertEquals(501, status("POST /a HTTP/1.1\r\nHost: p\r\nTransfer-Encoding: chunked\r\n\r\n"))
        assertEquals(400, status("GET /a HTTP/1.1\r\n\r\n")) // no Host
        assertEquals(400, status("GET  /a HTTP/1.1\r\nHost: p\r\n\r\n"))
        assertEquals(400, status("get /a HTTP/1.1\r\nHost: p\r\n\r\n"))
        assertEquals(400, status("GET a HTTP/1.1\r\nHost: p\r\n\r\n"))
        assertEquals(505, status("GET /a HTTP/2.0\r\nHost: p\r\n\r\n"))
        assertEquals(400, status("GET /a HTTP/1.1\r\nHost: p\r\n folded\r\n\r\n"))
        assertEquals(400, status("POST /a HTTP/1.1\r\nHost: p\r\nContent-Length: 1\r\nContent-Length: 1\r\n\r\nx"))
        assertEquals(400, status("POST /a HTTP/1.1\r\nHost: p\r\nContent-Length: -1\r\n\r\n"))
        assertEquals(400, status("GET /a HTTP/1.1\r\nHost: p\r\nBad Name: x\r\n\r\n"))
        assertFailsWith<java.io.IOException> { parse("POST /a HTTP/1.1\r\nHost: p\r\nContent-Length: 10\r\n\r\nshort") }
        assertFailsWith<java.io.IOException> { parse("GET /a HTTP/1.1\r\nHost") }
    }

    @Test
    fun windowLimiter() {
        var now = 0L
        val l = WindowLimiter(3, 60_000, { now })
        repeat(2) { l.hit("a") }
        assertFalse(l.over("a"))
        l.hit("a")
        assertTrue(l.over("a"))
        assertFalse(l.over("b"))
        now += 60_000
        assertFalse(l.over("a"))
        assertEquals(0, l.count("a"))
    }

    @Test
    fun eventHubDropsOldestAndBuildsPerPeer() {
        val hub = EventHub(queueCap = 2)
        val a = hub.subscribe("a")
        val b = hub.subscribe("b")
        hub.publish("x") { "1-$it" }
        hub.publish("x") { if (it == "a") "2-a" else null }
        hub.publish("x") { "3-$it" }
        assertEquals("x" to "2-a", a.next(10))
        assertEquals("x" to "3-a", a.next(10))
        assertNull(a.next(10))
        assertEquals("x" to "1-b", b.next(10))
        assertEquals("x" to "3-b", b.next(10))
        hub.closeAll("a")
        assertTrue(a.closed)
        assertEquals(1, hub.count)
    }

    // --- the listener over real sockets (plain TCP here; TLS in PhoneApiTest) ---

    private val loop: InetAddress = InetAddress.getLoopbackAddress()

    private fun server(limits: MiniHttpServer.Limits, authOn: String = "/auth", admit: Boolean = true): Pair<MiniHttpServer, Int> {
        val srv = MiniHttpServer({ req, conn ->
            if (req.path == authOn) conn.authed = true
            if (req.path == "/missing") HttpResponse.error(404, "nope") else HttpResponse.json(200, "{\"ok\":true}")
        }, limits)
        srv.bind(listOf(loop), 0, { a, p -> ServerSocket(p, 50, a) }) { _, _ -> admit }
        return srv to srv.portOf(loop)!!
    }

    private fun Socket.send(s: String) { getOutputStream().write(s.toByteArray()); getOutputStream().flush() }

    /** One response head + body (Content-Length) from [input]. */
    private fun readResponse(input: InputStream): Pair<String, String>? {
        val head = StringBuilder()
        while (!head.endsWith("\r\n\r\n")) {
            val b = input.read()
            if (b < 0) return null
            head.append(b.toChar())
        }
        val len = Regex("Content-Length: (\\d+)").find(head)?.groupValues?.get(1)?.toInt() ?: 0
        val body = ByteArray(len)
        var off = 0
        while (off < len) { val n = input.read(body, off, len - off); if (n < 0) break; off += n }
        return head.toString() to body.decodeToString()
    }

    @Test
    fun keepAliveAfterAuthAndCloseOnUnauthError() {
        val (srv, port) = server(MiniHttpServer.Limits())
        try {
            Socket(loop, port).use { s ->
                s.soTimeout = 3000
                val inp = s.getInputStream()
                s.send("GET /auth HTTP/1.1\r\nHost: x\r\n\r\n")
                val (h1, b1) = assertNotNull(readResponse(inp))
                assertTrue(h1.startsWith("HTTP/1.1 200"))
                assertTrue("Connection: keep-alive" in h1)
                assertEquals("{\"ok\":true}", b1)
                s.send("GET /missing HTTP/1.1\r\nHost: x\r\n\r\n")
                val (h2, _) = assertNotNull(readResponse(inp))
                assertTrue(h2.startsWith("HTTP/1.1 404"))
                assertTrue("Connection: keep-alive" in h2) // authenticated: errors keep the connection
            }
            Socket(loop, port).use { s ->
                s.soTimeout = 3000
                s.send("GET /missing HTTP/1.1\r\nHost: x\r\n\r\n")
                val (h, _) = assertNotNull(readResponse(s.getInputStream()))
                assertTrue("Connection: close" in h)
                assertEquals(-1, s.getInputStream().read())
            }
            Socket(loop, port).use { s ->
                s.soTimeout = 3000
                s.send("POST /x HTTP/1.1\r\nHost: x\r\nContent-Length: 70000\r\n\r\n")
                val (h, b) = assertNotNull(readResponse(s.getInputStream()))
                assertTrue(h.startsWith("HTTP/1.1 413"))
                assertTrue("too large" in b)
            }
        } finally { srv.close() }
    }

    @Test
    fun connectionLimitQueuesInsteadOfResetting() {
        val (srv, port) = server(MiniHttpServer.Limits(maxConnections = 2))
        try {
            val a = Socket(loop, port)
            val b = Socket(loop, port)
            Thread.sleep(200)
            Socket(loop, port).use { c ->
                // Over the cap: not accepted (listen backlog), so no answer yet — and no reset.
                c.send("GET /x HTTP/1.1\r\nHost: x\r\n\r\n")
                c.soTimeout = 500
                assertFailsWith<java.net.SocketTimeoutException> { c.getInputStream().read() }
                assertEquals(2, srv.activeConnections)
                a.close()
                c.soTimeout = 3000
                val (h, _) = assertNotNull(readResponse(c.getInputStream()), "served once a slot frees up")
                assertTrue(h.startsWith("HTTP/1.1 200"))
            }
            b.close()
        } finally { srv.close() }
        val (closed, p2) = server(MiniHttpServer.Limits(), admit = false)
        try {
            Socket(loop, p2).use { c ->
                c.soTimeout = 3000
                assertEquals(-1, c.getInputStream().read(), "refused address is closed before anything is read")
            }
        } finally { closed.close() }
    }

    @Test
    fun aBurstWithOpenStreamsGetsNoResets() {
        val release = java.util.concurrent.CountDownLatch(1)
        val srv = MiniHttpServer({ req, conn ->
            conn.authed = true
            if (req.path == "/events") HttpResponse.events { es -> es.send("hello", "{}"); release.await(10, java.util.concurrent.TimeUnit.SECONDS) }
            else { Thread.sleep(20); HttpResponse.json(200, "{\"ok\":true}") }
        }, MiniHttpServer.Limits(maxUnauthPerAddress = 128)) // 60 fresh sockets at once from one address (a real peer reuses kept-alive ones)
        srv.bind(listOf(loop), 0, { a, p -> ServerSocket(p, 128, a) }) { _, _ -> true }
        val port = srv.portOf(loop)!!
        val streams = (1..8).map {
            Socket(loop, port).also { s ->
                s.soTimeout = 5000
                s.send("GET /events HTTP/1.1\r\nHost: x\r\n\r\n")
                val head = StringBuilder()
                while (!head.endsWith("\r\n\r\n")) head.append(s.getInputStream().read().toChar())
                assertTrue(head.startsWith("HTTP/1.1 200"))
            }
        }
        try {
            val failures = CopyOnWriteArrayList<String>()
            val codes = CopyOnWriteArrayList<String>()
            val start = java.util.concurrent.CountDownLatch(1)
            val threads = (1..60).map {
                Thread {
                    start.await()
                    try {
                        Socket(loop, port).use { s ->
                            s.soTimeout = 10_000
                            s.send("POST /action HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\n{}")
                            val (h, _) = readResponse(s.getInputStream()) ?: return@use failures.add("closed without an answer")
                            codes += h.substringAfter(' ').take(3)
                        }
                    } catch (e: java.io.IOException) {
                        failures += "${e.javaClass.simpleName}: ${e.message}"
                    }
                }.apply { start() }
            }
            start.countDown()
            threads.forEach { it.join(20_000) }
            assertEquals(emptyList(), failures)
            assertEquals(60, codes.count { it == "200" })
        } finally {
            release.countDown()
            streams.forEach { it.close() }
            srv.close()
        }
    }

    @Test
    fun unauthenticatedConnectionsAndSlowHeadsTimeOut() {
        val (srv, port) = server(MiniHttpServer.Limits(unauthLifetimeMs = 300, headTimeoutMs = 300))
        try {
            Socket(loop, port).use { s ->
                s.soTimeout = 3000
                val t = System.currentTimeMillis()
                assertEquals(-1, s.getInputStream().read())
                assertTrue(System.currentTimeMillis() - t < 2500)
            }
            Socket(loop, port).use { s ->
                s.soTimeout = 3000
                s.send("GET /auth HTT") // never finishes its head
                assertEquals(-1, s.getInputStream().read())
            }
        } finally { srv.close() }
    }

    @Test
    fun onePeerCantParkEverySlotBeforeAuth() {
        val (srv, port) = server(MiniHttpServer.Limits(maxUnauthPerAddress = 3))
        try {
            val idle = (1..3).map { Socket(loop, port) }
            Thread.sleep(200)
            Socket(loop, port).use { s ->
                s.soTimeout = 3000
                assertEquals(-1, s.getInputStream().read(), "a 4th unauthenticated connection from the same address is closed")
            }
            // Authenticating frees its pre-auth place: a new connection is served again.
            idle[0].send("GET /auth HTTP/1.1\r\nHost: x\r\n\r\n")
            idle[0].soTimeout = 3000
            assertNotNull(readResponse(idle[0].getInputStream()))
            Socket(loop, port).use { s ->
                s.soTimeout = 3000
                s.send("GET /x HTTP/1.1\r\nHost: x\r\n\r\n")
                val (h, _) = assertNotNull(readResponse(s.getInputStream()))
                assertTrue(h.startsWith("HTTP/1.1 200"))
            }
            idle.forEach { it.close() }
        } finally { srv.close() }
    }

    @Test
    fun tricklingHeadIsCutAtTheUnauthLifetime() {
        // The head deadline alone (10 s) would let this run; the pre-auth lifetime (400 ms) ends it.
        val (srv, port) = server(MiniHttpServer.Limits(unauthLifetimeMs = 400, headTimeoutMs = 10_000))
        try {
            Socket(loop, port).use { s ->
                s.soTimeout = 3000
                val t = System.currentTimeMillis()
                val trickle = Thread {
                    runCatching { for (c in "GET /auth HTTP/1.1\r\nHost: x") { s.send(c.toString()); Thread.sleep(100) } }
                }.apply { isDaemon = true; start() }
                val closed = runCatching { s.getInputStream().read() }.fold({ it == -1 }, { it !is java.net.SocketTimeoutException })
                assertTrue(closed)
                assertTrue(System.currentTimeMillis() - t < 2500)
                trickle.interrupt()
            }
        } finally { srv.close() }
    }

    @Test
    fun rebindKeepsAndDropsListeners() {
        val srv = MiniHttpServer({ _, _ -> HttpResponse.json(200, "{}") })
        try {
            srv.bind(listOf(loop), 0, { a, p -> ServerSocket(p, 50, a) }) { _, _ -> true }
            val port = srv.portOf(loop)!!
            srv.bind(listOf(loop), 0, { a, p -> ServerSocket(p, 50, a) }) { _, _ -> true }
            assertEquals(port, srv.portOf(loop), "an address still listed keeps its socket")
            srv.bind(emptyList(), 0, { a, p -> ServerSocket(p, 50, a) }) { _, _ -> true }
            assertTrue(srv.boundAddresses.isEmpty())
            val bad = srv.bind(listOf(loop), 0, { _, _ -> throw java.io.IOException("in use") }) { _, _ -> true }
            assertContentEquals(listOf(loop), bad)
        } finally { srv.close() }
    }
}
