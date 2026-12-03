// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.security.MessageDigest
import java.security.SecureRandom

/** A paired phone as the server sees it (authenticated by its token). */
data class PhonePeer(val id: String, val name: String, val trust: String)

/**
 * What the app provides to [PhoneApi] (all blocking; called on the connection threads). The API itself does routing,
 * authentication, limits, pairing codes, trust decisions and the action lifecycle events.
 */
interface PhoneBackend {
    val selfId: String
    val selfName: String
    val version: String?

    /** The paired phone whose incoming token hashes to [hash] (hex SHA-256), or null. */
    fun peerByHash(hash: String): PhonePeer?

    /** Every paired phone (per-peer `devices` events). */
    fun peers(): List<PhonePeer>

    /** This phone and its accessories as [peer] may see them (caps and location filtered by its trust). */
    fun devices(peer: PhonePeer): List<Device>

    fun status(peer: PhonePeer): Status

    /** True when [deviceId] is this phone or one of its accessories. */
    fun owns(deviceId: String): Boolean

    /** Asks the user on this phone ("ask" trust), at most 30 s; false = denied or no answer. */
    fun consent(peer: PhonePeer, what: String): Boolean

    /** A Msg posted directly by [peer] (from/fromName already set). */
    fun msg(peer: PhonePeer, m: Msg)

    /**
     * A permitted Msg this phone still refuses before any prompt (e.g. `phone_shot` with "Receive screenshots" off →
     * 409 "Off on <phone>", PROTOCOL 31.4); null = go on.
     */
    fun refusal(peer: PhonePeer, m: Msg): HttpError? = null

    /** True when [m] needs no "ask" prompt because the user already allowed it (the file of an allowed `phone_shot`). */
    fun preApproved(peer: PhonePeer, m: Msg): Boolean = false

    /** Stores the new pairing (the code was valid). Returns this phone's token for the other one. */
    fun pair(req: PhonePairRequest, remoteIp: String): PhonePairResponse
}

/**
 * One-time pairing code (PHONE-LINK 2): 8 chars Crockford base32, valid [ttlMs], single use; [maxTries] wrong codes burn
 * it. Issuing a new code replaces the old one.
 */
class PairCodeBook(private val clock: () -> Long = System::currentTimeMillis, private val ttlMs: Long = 5 * 60_000L, private val maxTries: Int = 5) {
    data class Issued(val code: String, val expiresAt: Long) {
        /** "ABCD-EFGH". */
        val display: String get() = code.chunked(4).joinToString("-")
    }

    private var cur: Issued? = null
    private var tries = 0
    private val triesBy = HashMap<String, Int>()

    @Synchronized
    fun issue(): Issued {
        val r = SecureRandom()
        val code = (1..PairCode.LENGTH).map { ALPHABET[r.nextInt(ALPHABET.length)] }.joinToString("")
        tries = 0
        triesBy.clear()
        return Issued(code, clock() + ttlMs).also { cur = it }
    }

    @Synchronized
    fun current(): Issued? = cur?.takeIf { clock() < it.expiresAt }

    @Synchronized
    fun cancel() { cur = null }

    /**
     * True once for the right code within its lifetime. A wrong one counts a try for its sender [from] (an address):
     * after [maxTries] that sender is refused, the code stays good for the others, so one device on the tailnet can't
     * burn the code the user is about to type on another. [maxTries] × [SENDERS] wrong codes in total end it.
     */
    @Synchronized
    fun redeem(input: String, from: String = ""): Boolean {
        val c = current() ?: return false
        if ((triesBy[from] ?: 0) >= maxTries) return false
        val ok = MessageDigest.isEqual(PairCode.normalize(input).toByteArray(), c.code.toByteArray())
        if (ok) { cur = null; return true }
        triesBy[from] = (triesBy[from] ?: 0) + 1
        if (++tries >= maxTries * SENDERS) cur = null
        return false
    }

    private companion object {
        const val ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
        /** Senders' worth of wrong codes one code survives (40 bits of code: 30 guesses are nothing). */
        const val SENDERS = 6
    }
}

/**
 * The phone-side API (PHONE-LINK 1): the agent's subset `GET /api/ping|status|devices|events`, `POST /api/msg`,
 * `POST /api/pair`. `POST /api/devices/{id}/action` answers 403 [PhoneScope.NO_CONTROL]: one phone never controls
 * another (no ring, media, volume, sound mode, Do Not Disturb, flashlight or locate). Auth: `Authorization: Bearer <token>` looked up
 * by hash; a bad token answers 401 after [badTokenDelayMs]; [BAD_TOKENS] failures per minute from one address → 429
 * for that address. Pairing: [PAIR_PER_MIN] attempts per minute per address.
 */
class PhoneApi(
    private val backend: PhoneBackend,
    private val clock: () -> Long = System::currentTimeMillis,
    private val sleep: (Long) -> Unit = { Thread.sleep(it) },
    private val badTokenDelayMs: Long = 250,
    private val keepAliveMs: Long = 20_000,
) {
    val hub = EventHub()
    val codes = PairCodeBook(clock)
    private val badTokens = WindowLimiter(BAD_TOKENS, 60_000, clock)
    private val pairs = WindowLimiter(PAIR_PER_MIN, 60_000, clock)

    fun handle(req: HttpRequest, conn: MiniHttpServer.Conn): HttpResponse {
        val ip = conn.remote.hostAddress.orEmpty()
        val seg = req.segments
        if (seg.size < 2 || seg[0] != "api") return HttpResponse.error(404, "Not found")
        // Open routes.
        when (seg.drop(1)) {
            listOf("ping") -> return if (req.method == "GET") HttpResponse.ok(Ping("orbit", 3, backend.selfId, backend.selfName, Kinds.PHONE, "android", backend.version.orEmpty()))
                else HttpResponse.error(405, "Method not allowed")
            listOf("pair") -> return if (req.method == "POST") pair(req, ip) else HttpResponse.error(405, "Method not allowed")
        }
        if (badTokens.over(ip)) return HttpResponse.error(429, "Too many failed attempts, try again in a minute")
        val token = req.header("authorization")?.takeIf { it.startsWith("Bearer ", ignoreCase = true) }?.substring(7)?.trim()
        val peer = token?.takeIf { Tokens.plausible(it) }?.let { backend.peerByHash(Tokens.hash(it)) }
        if (peer == null) {
            badTokens.hit(ip)
            sleep(badTokenDelayMs)
            return HttpResponse.error(401, "Not paired")
        }
        conn.authed = true
        val rest = seg.drop(1)
        return when {
            rest == listOf("status") -> get(req) { HttpResponse.ok(backend.status(peer)) }
            rest == listOf("devices") -> get(req) { HttpResponse.ok(DevicesResponse(backend.selfId, backend.devices(peer), Times.now())) }
            rest == listOf("events") -> get(req) { events(peer) }
            // Remote-control scope: phones never control other phones (PhoneScope).
            rest.size == 3 && rest[0] == "devices" && rest[2] == "action" -> post(req) { HttpResponse.error(403, PhoneScope.NO_CONTROL) }
            rest == listOf("msg") -> post(req) { msg(peer, req) }
            else -> HttpResponse.error(404, "Not found")
        }
    }

    private inline fun get(req: HttpRequest, block: () -> HttpResponse) =
        if (req.method == "GET") block() else HttpResponse.error(405, "Method not allowed")

    private inline fun post(req: HttpRequest, block: () -> HttpResponse) =
        if (req.method == "POST") block() else HttpResponse.error(405, "Method not allowed")

    /** A `devices` event to every open stream, each with its peer's view. */
    fun publishDevices() {
        if (hub.count == 0) return
        hub.publish("devices") { id ->
            val peer = backend.peers().firstOrNull { it.id == id } ?: return@publish null
            buildJsonObject { put("devices", devicesJson(peer)) }.toString()
        }
    }

    private fun devicesJson(peer: PhonePeer) = JsonArray(backend.devices(peer).map { OrbitJson.encodeToJsonElement(Device.serializer(), it) })

    private fun events(peer: PhonePeer): HttpResponse {
        if (hub.count(peer.id) >= MAX_STREAMS_PER_PEER) return HttpResponse.error(429, "Too many event streams")
        return HttpResponse.events { es ->
            val sub = hub.subscribe(peer.id)
            try {
                es.send("hello", buildJsonObject {
                    put("devices", devicesJson(peer))
                    put("now", JsonPrimitive(Times.now()))
                }.toString())
                while (!sub.closed) {
                    val ev = sub.next(keepAliveMs)
                    if (sub.closed) break
                    if (ev == null) es.comment("keep-alive") else es.send(ev.first, ev.second)
                }
            } finally {
                hub.unsubscribe(sub)
            }
        }
    }

    private fun msg(peer: PhonePeer, req: HttpRequest): HttpResponse {
        val m = decodeJsonOrNull<Msg>(req.bodyText) ?: return HttpResponse.error(400, "Bad JSON")
        if (m.id.length !in 1..64 || m.type.length !in 1..40) return HttpResponse.error(400, "Message needs id and type")
        val perm = PhoneTrust.msgPerm(m.type) ?: return HttpResponse.error(403, "${m.type.take(40)} is not accepted from phones")
        // Sync (SYNC §3, timers and focus) follows the receiver's own sync switches; sends follow the trust level.
        val decision = if (m.type in SyncMsgs.TYPES) PhoneTrust.decideSync(peer.trust) else PhoneTrust.decide(peer.trust, perm, true)
        if (decision == Decision.DENY) return HttpResponse.error(403, "${backend.selfName} doesn't allow this for ${peer.name}")
        backend.refusal(peer, m)?.let { return HttpResponse.error(it.status, it.message ?: "Refused") }
        if (decision == Decision.ASK && !backend.preApproved(peer, m) && !backend.consent(peer, consentText(perm, m.type))) {
            return HttpResponse.error(403, "Not allowed on ${backend.selfName}")
        }
        // PROTOCOL 19.3: the sender is whoever authenticated.
        backend.msg(peer, m.copy(from = peer.id, fromName = peer.name, to = backend.selfId, origin = Msgs.ORIGIN_REMOTE, relayedBy = null, time = Times.now()))
        return HttpResponse.ok(ActionResult(true, m.type, "Delivered"))
    }

    private fun consentText(@Suppress("UNUSED_PARAMETER") perm: PhonePerm, type: String): String = when {
        type == Msgs.PHONE_SHOT -> "send you a screenshot"
        else -> "send you $type"
    }

    private fun pair(req: HttpRequest, ip: String): HttpResponse {
        if (pairs.over(ip)) return HttpResponse.error(429, "Too many pairing attempts, wait a minute")
        pairs.hit(ip)
        val p = decodeJsonOrNull<PhonePairRequest>(req.bodyText) ?: return HttpResponse.error(400, "Bad JSON")
        if (!PhonePairUri.validId(p.id) || p.id == backend.selfId) return HttpResponse.error(400, "Bad id")
        if (!Pin.isValid(p.pin)) return HttpResponse.error(400, "Bad key pin")
        if (!Tokens.plausible(p.token)) return HttpResponse.error(400, "Bad token")
        if (PhonePairUri.cleanName(p.name) == null) return HttpResponse.error(400, "Bad name")
        if (p.tsIp != null && p.tsIp.isNotEmpty() && !Tailnet.isTailscaleIpv4(p.tsIp)) return HttpResponse.error(400, "Bad Tailscale address")
        if (p.lanIp != null && p.lanIp.isNotEmpty() && !Lan.isPrivateLiteral(p.lanIp)) return HttpResponse.error(400, "Bad home-network address")
        if (p.port !in 1..65535) return HttpResponse.error(400, "Bad port")
        if (!codes.redeem(p.code, ip)) {
            sleep(badTokenDelayMs)
            return HttpResponse.error(401, "Wrong or expired code")
        }
        return HttpResponse.ok(backend.pair(p.copy(name = PhonePairUri.cleanName(p.name)!!), ip))
    }

    companion object {
        const val BAD_TOKENS = 10
        const val PAIR_PER_MIN = 5
        const val MAX_STREAMS_PER_PEER = 4
    }
}

/**
 * Runs each key once within [ttlMs]: a repeat while the first still runs waits for it (up to [waitMs]) and gets its
 * result; a repeat afterwards gets the stored result. A run that threw is forgotten (a retry runs again). Bounded to
 * [max] keys (oldest dropped).
 */
class ReplayCache<T>(
    private val ttlMs: Long, private val max: Int, private val clock: () -> Long = System::currentTimeMillis,
    private val waitMs: Long = 45_000,
) {
    private class Entry<T>(val at: Long, val result: java.util.concurrent.CompletableFuture<T>)
    private val entries = LinkedHashMap<String, Entry<T>>()

    fun run(key: String, block: () -> T): T {
        val (entry, mine) = synchronized(this) {
            val now = clock()
            entries.values.removeAll { now - it.at >= ttlMs && it.result.isDone }
            entries[key]?.let { return@synchronized it to false }
            val e = Entry<T>(now, java.util.concurrent.CompletableFuture())
            entries[key] = e
            while (entries.size > max) entries.remove(entries.keys.first())
            e to true
        }
        if (!mine) {
            return try {
                entry.result.get(waitMs, java.util.concurrent.TimeUnit.MILLISECONDS)
            } catch (e: java.util.concurrent.ExecutionException) {
                throw e.cause ?: e
            }
        }
        return try {
            block().also { entry.result.complete(it) }
        } catch (e: Throwable) {
            synchronized(this) { if (entries[key] === entry) entries.remove(key) }
            entry.result.completeExceptionally(e)
            throw e
        }
    }

    /** Number of remembered keys (tests). */
    val size: Int @Synchronized get() = entries.size
}
