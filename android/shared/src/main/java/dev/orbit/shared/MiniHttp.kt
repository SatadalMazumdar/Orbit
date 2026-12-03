// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.FilterInputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.SocketTimeoutException
import java.net.URLDecoder
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.LinkedBlockingDeque
import java.util.concurrent.Semaphore
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import javax.net.ssl.SSLSocket

// A deliberately small HTTP/1.1 server for the phone ↔ phone link (PHONE-LINK 1): no framework, fixed limits.
// Requests: Content-Length bodies only (≤ 64 KB), no chunked uploads, heads ≤ 8 KB. Responses: fixed-length JSON or a
// close-delimited Server-Sent Events stream.

/** One parsed request. [headers] keys are lower case. [path] is the raw (still percent-encoded) path. */
class HttpRequest(
    val method: String,
    val path: String,
    val query: Map<String, String>,
    val headers: Map<String, String>,
    val body: ByteArray,
    val keepAlive: Boolean,
) {
    fun header(name: String): String? = headers[name.lowercase()]

    /** Path segments, each percent-decoded ("/api/devices/acc%3Abt%3A1/action" → [api, devices, acc:bt:1, action]). */
    val segments: List<String> by lazy {
        path.trim('/').split('/').filter { it.isNotEmpty() }.map { seg ->
            runCatching { URLDecoder.decode(seg.replace("+", "%2B"), "UTF-8") }.getOrDefault(seg)
        }
    }

    val bodyText: String get() = body.decodeToString()
}

/** A request the parser refuses: answered with [status] and the connection closed. */
class HttpError(val status: Int, message: String) : Exception(message)

object HttpParser {
    const val MAX_HEAD = 8 * 1024
    const val MAX_BODY = 64 * 1024
    const val MAX_HEADERS = 48
    private const val MAX_TARGET = 2048
    private val TOKEN = Regex("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

    /**
     * Reads one request from [input]. Null at a clean end of stream before the first byte (the client closed a kept-alive
     * connection). Throws [HttpError] for anything malformed or over the limits, IOException for I/O (timeouts too).
     */
    fun read(input: InputStream, maxBody: Int = MAX_BODY, maxHead: Int = MAX_HEAD): HttpRequest? {
        val head = readHead(input, maxHead) ?: return null
        val lines = head.split("\n").map { it.removeSuffix("\r") }
        val parts = lines[0].split(' ')
        if (parts.size != 3) throw HttpError(400, "Bad request line")
        val (method, target, version) = parts
        if (method.isEmpty() || method.length > 16 || !method.all { it in 'A'..'Z' }) throw HttpError(400, "Bad method")
        if (version != "HTTP/1.1" && version != "HTTP/1.0") throw HttpError(505, "HTTP version not supported")
        if (!target.startsWith("/") || target.length > MAX_TARGET || target.any { it.code <= 32 || it.code >= 127 }) {
            throw HttpError(400, "Bad request target")
        }
        val headers = LinkedHashMap<String, String>()
        var count = 0
        for (line in lines.drop(1)) {
            if (line.isEmpty()) continue
            if (line[0] == ' ' || line[0] == '\t') throw HttpError(400, "Folded headers are not supported")
            val colon = line.indexOf(':')
            if (colon <= 0) throw HttpError(400, "Bad header")
            val name = line.substring(0, colon).lowercase()
            if (!TOKEN.matches(name)) throw HttpError(400, "Bad header name")
            if (++count > MAX_HEADERS) throw HttpError(431, "Too many headers")
            val value = line.substring(colon + 1).trim()
            if (value.any { it.code < 32 && it != '\t' || it.code == 127 }) throw HttpError(400, "Bad header value")
            if (name == "content-length" && name in headers) throw HttpError(400, "Repeated Content-Length")
            headers[name] = if (name in headers) headers[name] + ", " + value else value
        }
        if (version == "HTTP/1.1" && headers["host"] == null) throw HttpError(400, "Missing Host")
        if (headers["transfer-encoding"] != null) throw HttpError(501, "Chunked request bodies are not supported")
        val len = headers["content-length"]?.let { v ->
            if (v.isEmpty() || v.length > 9 || !v.all(Char::isDigit)) throw HttpError(400, "Bad Content-Length")
            v.toInt()
        } ?: 0
        if (len > maxBody) throw HttpError(413, "Body too large")
        val body = ByteArray(len)
        var off = 0
        while (off < len) {
            val n = input.read(body, off, len - off)
            if (n < 0) throw IOException("Body ended early")
            off += n
        }
        val conn = headers["connection"]?.lowercase().orEmpty()
        val keepAlive = if (version == "HTTP/1.1") "close" !in conn else "keep-alive" in conn
        val rawPath = target.substringBefore('?')
        val query = target.substringAfter('?', "").split('&').filter { it.isNotEmpty() }.associate {
            val k = it.substringBefore('=')
            val v = if ('=' in it) it.substringAfter('=') else ""
            dec(k) to dec(v)
        }
        return HttpRequest(method, rawPath, query, headers, body, keepAlive)
    }

    /** Bytes up to the blank line (CRLF CRLF, or bare LF LF), as ISO-8859-1. */
    private fun readHead(input: InputStream, max: Int): String? {
        val buf = java.io.ByteArrayOutputStream(512)
        var p1 = -1
        var p2 = -1
        while (true) {
            val b = input.read()
            if (b < 0) {
                if (buf.size() == 0) return null
                throw IOException("Request head ended early")
            }
            // Leading blank lines before a request are tolerated (RFC 9112 2.2).
            if (buf.size() == 0 && (b == CR || b == LF)) continue
            buf.write(b)
            if (buf.size() > max) throw HttpError(431, "Request head too large")
            if (b == LF && (p1 == LF || p1 == CR && p2 == LF)) break
            p2 = p1
            p1 = b
        }
        return String(buf.toByteArray(), Charsets.ISO_8859_1)
    }

    private const val CR = 13
    private const val LF = 10

    private fun dec(s: String): String = runCatching { URLDecoder.decode(s, "UTF-8") }.getOrDefault(s)
}

/** Writes Server-Sent Events (V3-API 1) to a close-delimited response. Thread-safe; throws IOException once the peer is gone. */
class EventStream internal constructor(private val out: OutputStream) {
    @Synchronized
    fun send(event: String, data: String) {
        val sb = StringBuilder()
        sb.append("event: ").append(event.filterNot { it == '\n' || it == '\r' }).append('\n')
        for (line in data.split('\n')) sb.append("data: ").append(line.removeSuffix("\r")).append('\n')
        sb.append('\n')
        out.write(sb.toString().toByteArray())
        out.flush()
    }

    @Synchronized
    fun comment(text: String) {
        out.write(": ${text.filterNot { it == '\n' || it == '\r' }}\n\n".toByteArray())
        out.flush()
    }
}

/** A response: fixed-length [body], or an event stream run by [stream] on the connection's thread until it returns. */
class HttpResponse(
    val status: Int,
    val body: ByteArray = ByteArray(0),
    val contentType: String = "application/json; charset=utf-8",
    val stream: ((EventStream) -> Unit)? = null,
    val headers: Map<String, String> = emptyMap(),
) {
    companion object {
        fun json(status: Int, text: String) = HttpResponse(status, text.toByteArray())
        fun error(status: Int, message: String) = json(status, encodeJson(ErrorBody(message)))
        /** 503 with `Retry-After`: the request was read but not run (back-pressure, never a reset). */
        fun busy(message: String = "Busy, try again") =
            HttpResponse(503, encodeJson(ErrorBody(message)).toByteArray(), headers = mapOf("Retry-After" to "1"))
        inline fun <reified T> ok(value: T) = json(200, encodeJson(value))
        fun events(run: (EventStream) -> Unit) = HttpResponse(200, contentType = "text/event-stream", stream = run)
    }
}

object HttpWriter {
    fun reason(code: Int): String = when (code) {
        200 -> "OK"; 202 -> "Accepted"; 204 -> "No Content"
        400 -> "Bad Request"; 401 -> "Unauthorized"; 403 -> "Forbidden"; 404 -> "Not Found"; 405 -> "Method Not Allowed"
        408 -> "Request Timeout"; 409 -> "Conflict"; 411 -> "Length Required"; 413 -> "Content Too Large"
        429 -> "Too Many Requests"; 431 -> "Request Header Fields Too Large"
        500 -> "Internal Server Error"; 501 -> "Not Implemented"; 503 -> "Service Unavailable"; 505 -> "HTTP Version Not Supported"
        else -> "Status"
    }

    /**
     * Status line + headers (+ body for fixed-length responses). [keepAliveSec]: advertised idle timeout of a kept-alive
     * connection (`Keep-Alive: timeout=…`), so clients drop pooled connections before the server does.
     */
    fun head(out: OutputStream, r: HttpResponse, keepAlive: Boolean, keepAliveSec: Int? = null) {
        val sb = StringBuilder()
        sb.append("HTTP/1.1 ").append(r.status).append(' ').append(reason(r.status)).append("\r\n")
        sb.append("Content-Type: ").append(r.contentType).append("\r\n")
        sb.append("Cache-Control: no-store\r\n")
        sb.append("X-Content-Type-Options: nosniff\r\n")
        for ((k, v) in r.headers) if (k.none { it == '\r' || it == '\n' } && v.none { it == '\r' || it == '\n' }) sb.append(k).append(": ").append(v).append("\r\n")
        if (r.stream == null) {
            sb.append("Content-Length: ").append(r.body.size).append("\r\n")
            sb.append("Connection: ").append(if (keepAlive) "keep-alive" else "close").append("\r\n")
            if (keepAlive && keepAliveSec != null) sb.append("Keep-Alive: timeout=").append(keepAliveSec).append("\r\n")
        } else {
            sb.append("Connection: close\r\n")
        }
        sb.append("\r\n")
        out.write(sb.toString().toByteArray(Charsets.ISO_8859_1))
        if (r.stream == null) out.write(r.body)
        out.flush()
    }
}

/**
 * Sliding-window counter per key (an IP): [hit] records one event; [over] is true once [max] happened within
 * [windowMs]. Bounded: at most [maxKeys] keys are tracked (the oldest are forgotten).
 */
class WindowLimiter(private val max: Int, private val windowMs: Long, private val clock: () -> Long, private val maxKeys: Int = 1024) {
    private val hits = LinkedHashMap<String, ArrayDeque<Long>>()

    @Synchronized
    fun hit(key: String) {
        val now = clock()
        val q = hits.getOrPut(key) { ArrayDeque() }
        prune(q, now)
        q.addLast(now)
        while (q.size > max) q.removeFirst()
        while (hits.size > maxKeys) hits.remove(hits.keys.first())
    }

    @Synchronized
    fun over(key: String): Boolean {
        val q = hits[key] ?: return false
        prune(q, clock())
        if (q.isEmpty()) hits.remove(key)
        return q.size >= max
    }

    @Synchronized
    fun count(key: String): Int = hits[key]?.also { prune(it, clock()) }?.size ?: 0

    private fun prune(q: ArrayDeque<Long>, now: Long) {
        while (q.isNotEmpty() && now - q.first() >= windowMs) q.removeFirst()
    }
}

/**
 * Fan-out of live events to the open event streams (V3-API 1). Each subscriber has a bounded queue: a slow one drops
 * its oldest events (correctness comes from `hello` + full objects). Data is built per subscriber ([publish]'s
 * [dataFor] gets its peer id; null = not for that one).
 */
class EventHub(private val queueCap: Int = 64) {
    class Sub internal constructor(val peerId: String, private val cap: Int) {
        internal val q = LinkedBlockingDeque<Pair<String, String>>()
        @Volatile var closed = false
            internal set

        internal fun offer(e: Pair<String, String>) {
            while (q.size >= cap) q.pollFirst()
            q.offerLast(e)
        }

        /** The next event, or null after [timeoutMs] (send a keep-alive) or when closed. */
        fun next(timeoutMs: Long): Pair<String, String>? = if (closed) null else q.pollFirst(timeoutMs, TimeUnit.MILLISECONDS)
    }

    private val subs = CopyOnWriteArrayList<Sub>()

    val count: Int get() = subs.size

    fun count(peerId: String): Int = subs.count { it.peerId == peerId }

    fun subscribe(peerId: String): Sub = Sub(peerId, queueCap).also { subs += it }

    fun unsubscribe(s: Sub) {
        s.closed = true
        subs -= s
    }

    fun publish(type: String, dataFor: (String) -> String?) {
        val cache = HashMap<String, String?>()
        for (s in subs) {
            val d = cache.getOrPut(s.peerId) { runCatching { dataFor(s.peerId) }.getOrNull() } ?: continue
            s.offer(type to d)
        }
    }

    /** Ends the streams of [peerId] (unpaired), or all of them (null: the server stops). */
    fun closeAll(peerId: String? = null) {
        for (s in subs) if (peerId == null || s.peerId == peerId) {
            s.closed = true
            s.q.offerLast("" to "") // wakes a waiting next()
            subs -= s
        }
    }
}

/**
 * The listener. [bind] opens one server socket per address (Tailscale IP, home-network IP) through [factory] (TLS in
 * the app, plain sockets in tests) and keeps them until the next [bind] / [close]; [admit] decides per connection
 * (local address, remote address) before anything is read — e.g. tailnet peers only on the Tailscale address.
 *
 * Back-pressure, never resets: at most [Limits.maxConnections] sockets at once — more wait in the listen backlog (not
 * accepted, not closed). At most [Limits.maxActive] requests run at once; a request over that waits up to
 * [Limits.queueWaitMs] and is then answered `503` + `Retry-After` (after it was read in full). Event streams don't hold
 * a request slot: they have their own [Limits.maxStreams] (over → `503`). Before a close, unread input is drained so
 * the close is a FIN, not an RST. A connection must deliver each request head within [Limits.headTimeoutMs]; one that
 * never authenticated is closed [Limits.unauthLifetimeMs] after it opened; an authenticated one after
 * [Limits.idleTimeoutMs] idle — longer than clients keep pooled connections (Android: 5 min), and advertised as
 * `Keep-Alive: timeout`. Non-2xx answers on an unauthenticated connection close it. Pre-auth limits, so one peer can't
 * hold every slot: at most [Limits.maxUnauthPerAddress] not-yet-authenticated connections per remote address (more
 * are closed at once), the TLS handshake must finish within [Limits.handshakeTimeoutMs], and [Limits.unauthLifetimeMs]
 * is enforced by a timer too (a peer trickling bytes can't stretch it).
 */
class MiniHttpServer(
    private val handler: (HttpRequest, Conn) -> HttpResponse,
    private val limits: Limits = Limits(),
    private val log: (String) -> Unit = {},
) {
    data class Limits(
        val maxConnections: Int = 64,
        val maxActive: Int = 16,
        val maxStreams: Int = 8,
        val queueWaitMs: Long = 5_000,
        val headTimeoutMs: Int = 10_000,
        val idleTimeoutMs: Int = 6 * 60_000,
        val unauthLifetimeMs: Long = 15_000,
        val maxBody: Int = HttpParser.MAX_BODY,
        // 16: a peer's cold start (status + devices + events + a few taps, each on a fresh TLS connection before its
        // first request authenticates) stays well under it; still only a quarter of maxConnections.
        val maxUnauthPerAddress: Int = 16,
        // 10 s: TLS over a Tailscale DERP relay on a slow mobile link can take seconds; unauthLifetimeMs still caps it.
        val handshakeTimeoutMs: Long = 10_000,
    )

    /** One connection. [authed] is set by the handler once a request carried a valid token. */
    class Conn(val remote: InetAddress, val local: InetAddress?) {
        val openedAt: Long = System.currentTimeMillis()
        @Volatile var authed: Boolean = false
            set(v) { field = v; if (v) onAuthed?.invoke() }
        /** The server's per-address pre-auth count is released once (authenticated or closed). */
        internal var onAuthed: (() -> Unit)? = null
    }

    private val listeners = ConcurrentHashMap<InetAddress, ServerSocket>()
    private val sockets = ConcurrentHashMap.newKeySet<Socket>()
    private val active = AtomicInteger()
    private val socketSlots = Semaphore(limits.maxConnections)
    private val requestSlots = Semaphore(limits.maxActive)
    private val streamSlots = Semaphore(limits.maxStreams)
    /** Remote address → its connections that haven't authenticated yet. */
    private val unauthed = ConcurrentHashMap<InetAddress, Int>()
    private val pool: ExecutorService = Executors.newCachedThreadPool { r -> Thread(r, "orbit-phone-http").apply { isDaemon = true } }
    @Volatile private var admit: (InetAddress?, InetAddress) -> Boolean = { _, _ -> false }

    val activeConnections: Int get() = active.get()
    val boundAddresses: Set<InetAddress> get() = listeners.keys.toSet()

    /** The bound port of [addr]'s listener (tests bind port 0). */
    fun portOf(addr: InetAddress): Int? = listeners[addr]?.localPort

    /**
     * Listens on exactly [addrs] (sockets for addresses no longer listed are closed, new ones opened). Returns the
     * addresses that failed to bind.
     */
    @Synchronized
    fun bind(
        addrs: Collection<InetAddress>, port: Int, factory: (InetAddress, Int) -> ServerSocket,
        admit: (local: InetAddress?, remote: InetAddress) -> Boolean,
    ): List<InetAddress> {
        this.admit = admit
        for ((a, s) in listeners) if (a !in addrs) {
            runCatching { s.close() }
            listeners.remove(a)
        }
        val failed = ArrayList<InetAddress>()
        for (a in addrs) {
            if (listeners[a]?.isClosed == false) continue
            val ss = try { factory(a, port) } catch (e: IOException) {
                log("phone link: can't listen on ${a.hostAddress}: ${e.message}")
                failed += a
                continue
            }
            listeners[a] = ss
            Thread({ acceptLoop(a, ss) }, "orbit-phone-accept").apply { isDaemon = true }.start()
            log("phone link: listening on ${a.hostAddress}:${ss.localPort}")
        }
        return failed
    }

    /** Stops listening and closes every connection. */
    @Synchronized
    fun close() {
        listeners.values.forEach { runCatching { it.close() } }
        listeners.clear()
        // Iterate the concurrent set directly: toList() reads size, then next(), and throws if a connection
        // thread removes its socket in between.
        sockets.forEach { runCatching { it.close() } }
    }

    private fun acceptLoop(addr: InetAddress, ss: ServerSocket) {
        while (!ss.isClosed) {
            // Over the socket cap: don't accept — the peer waits in the listen backlog instead of getting a reset.
            if (!socketSlots.tryAcquire(ACCEPT_POLL_MS, TimeUnit.MILLISECONDS)) continue
            val s = try { ss.accept() } catch (_: IOException) { socketSlots.release(); break }
            val remote = s.inetAddress
            if (remote == null || !admit(s.localAddress, remote)) {
                socketSlots.release()
                runCatching { s.close() }
                continue
            }
            // Pre-auth cap per address: one peer can't park every slot without a token.
            if (unauthed.merge(remote, 1, Int::plus)!! > limits.maxUnauthPerAddress) {
                releaseUnauth(remote)
                socketSlots.release()
                runCatching { s.close() }
                continue
            }
            val conn = Conn(remote, s.localAddress)
            val counted = java.util.concurrent.atomic.AtomicBoolean(true)
            val release = { if (counted.compareAndSet(true, false)) releaseUnauth(remote) }
            conn.onAuthed = release
            active.incrementAndGet()
            sockets += s
            // Unauthenticated past its lifetime (handshake or head trickled byte by byte): closed regardless.
            val kill = runCatching {
                timers.schedule({ if (!conn.authed) runCatching { s.close() } }, limits.unauthLifetimeMs, TimeUnit.MILLISECONDS)
            }.getOrNull()
            try {
                pool.execute {
                    try { serve(s, conn) } finally { kill?.cancel(false); release(); finish(s) }
                }
            } catch (_: Exception) {
                kill?.cancel(false); release(); finish(s)
            }
        }
        listeners.remove(addr, ss)
    }

    private fun releaseUnauth(remote: InetAddress) {
        unauthed.computeIfPresent(remote) { _, n -> if (n <= 1) null else n - 1 }
    }

    private fun finish(s: Socket) {
        if (sockets.remove(s)) {
            active.decrementAndGet()
            socketSlots.release()
        }
        runCatching { s.close() }
    }

    private fun serve(s: Socket, conn: Conn) {
        try {
            s.tcpNoDelay = true
            s.soTimeout = limits.headTimeoutMs
            (s as? SSLSocket)?.let { tls ->
                // A handshake trickled byte by byte would only hit the per-read timeout: bound it as a whole.
                val t = timers.schedule({ runCatching { tls.close() } }, limits.handshakeTimeoutMs, TimeUnit.MILLISECONDS)
                try { tls.startHandshake() } finally { t.cancel(false) }
            }
            var deadline = 0L
            val input = BufferedInputStream(object : FilterInputStream(s.getInputStream()) {
                private fun check() { if (deadline > 0 && System.currentTimeMillis() > deadline) throw SocketTimeoutException("Request too slow") }
                override fun read(): Int { check(); return super.read() }
                override fun read(b: ByteArray, off: Int, len: Int): Int { check(); return super.read(b, off, len) }
            }, 8192)
            val out = BufferedOutputStream(s.getOutputStream(), 8192)
            val keepSec = limits.idleTimeoutMs / 1000
            while (true) {
                val now = System.currentTimeMillis()
                // Unauthenticated: the whole connection lives at most unauthLifetimeMs. Authenticated: idle timeout.
                val left = if (conn.authed) limits.idleTimeoutMs.toLong() else limits.unauthLifetimeMs - (now - conn.openedAt)
                if (left <= 0) return
                s.soTimeout = left.coerceAtMost(Int.MAX_VALUE.toLong()).toInt()
                // Once the first byte of a request is in, the rest of its head and body must follow within headTimeout.
                input.mark(1)
                if (input.read() < 0) return
                input.reset()
                deadline = System.currentTimeMillis() + limits.headTimeoutMs
                s.soTimeout = limits.headTimeoutMs
                val req = try {
                    HttpParser.read(input, limits.maxBody) ?: return
                } catch (e: HttpError) {
                    HttpWriter.head(out, HttpResponse.error(e.status, e.message ?: "Bad request"), keepAlive = false)
                    drain(s, input)
                    return
                }
                deadline = 0
                // A burst queues here (bounded), then is told to come back — the request was read in full, so no reset.
                if (!requestSlots.tryAcquire(limits.queueWaitMs, TimeUnit.MILLISECONDS)) {
                    HttpWriter.head(out, HttpResponse.busy(), keepAlive = false)
                    drain(s, input)
                    return
                }
                var held = true
                try {
                    val resp = try { handler(req, conn) } catch (e: HttpError) {
                        HttpResponse.error(e.status, e.message ?: "Error")
                    } catch (e: Exception) {
                        log("phone link: handler failed: ${e.javaClass.simpleName}")
                        HttpResponse.error(500, "Internal error")
                    }
                    val stream = resp.stream
                    if (stream != null) {
                        // A stream lives long: it gives its request slot back and takes a stream slot instead.
                        requestSlots.release(); held = false
                        if (!streamSlots.tryAcquire()) {
                            HttpWriter.head(out, HttpResponse.busy("Too many event streams"), keepAlive = false)
                            drain(s, input)
                            return
                        }
                        try {
                            s.soTimeout = 0
                            HttpWriter.head(out, resp, keepAlive = false)
                            stream(EventStream(out))
                        } finally { streamSlots.release() }
                        return
                    }
                    val keep = req.keepAlive && (conn.authed || resp.status in 200..299)
                    HttpWriter.head(out, resp, keep, keepSec)
                    if (!keep) { drain(s, input); return }
                } finally {
                    if (held) requestSlots.release()
                }
            }
        } catch (_: IOException) {
            // timeouts, resets, TLS failures: just close
        }
    }

    /**
     * Reads (and drops) what the peer still sends, briefly and bounded, so the close doesn't meet unread input —
     * closing a socket with unread bytes makes the kernel send an RST ("connection reset" on the client).
     */
    private fun drain(s: Socket, input: InputStream) {
        runCatching {
            s.soTimeout = DRAIN_MS
            val buf = ByteArray(8192)
            var total = 0
            while (total < DRAIN_MAX) {
                val n = input.read(buf)
                if (n < 0) break
                total += n
            }
        }
    }

    private companion object {
        /** Handshake and pre-auth lifetime deadlines (shared by every server; tasks are tiny). */
        val timers = java.util.concurrent.ScheduledThreadPoolExecutor(1) { r -> Thread(r, "orbit-phone-timeouts").apply { isDaemon = true } }
            .apply { removeOnCancelPolicy = true }
        const val ACCEPT_POLL_MS = 250L
        const val DRAIN_MS = 150
        const val DRAIN_MAX = 256 * 1024
    }
}
