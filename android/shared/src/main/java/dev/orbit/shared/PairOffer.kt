// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable
import java.io.InputStream

// ONBOARDING 3: a PC on the tailnet offers pairing to this phone instead of the user scanning its QR. This file is the
// pure part (request checks, the one offer showing, the 60 s ignore window); the app owns the socket and the UI.

/** TCP port of the pair-offer listener on the phone's Tailscale IPv4 (ONBOARDING 3). */
const val PAIR_OFFER_PORT = 17801

/** The only path the listener answers. */
const val PAIR_OFFER_PATH = "/orbit/pair-offer"

/** `POST /orbit/pair-offer` body: `{"v":1, "uri":"orbit://pair?...", "name":"DESK", "kind":"pc"}`. */
@Serializable
data class PairOfferBody(val v: Int = 0, val uri: String = "", val name: String = "", val kind: String = "")

/** An offer that passed every check and waits for Pair / Ignore. [from] is the sender's (and the URI's) 100.x address. */
data class PairOffer(val id: Long, val from: String, val name: String, val uri: String, val info: PairInfo, val at: Long)

/**
 * The checks and bookkeeping of ONBOARDING 3, thread-safe. [handle] answers one parsed request: source inside
 * 100.64.0.0/10 (else 403), `POST` [PAIR_OFFER_PATH] (else 400), a sender not ignored in the last [IGNORE_MS] (429),
 * body ≤ [MAX_BODY] with `v` 1 and a PC pairing URI ([PairUri]) whose host is the source address (else 400 / 403),
 * and no other sender's offer showing (409). Accepted → 202 and the offer becomes [current].
 */
class PairOffers(private val clock: () -> Long = System::currentTimeMillis) {
    class Result(val response: HttpResponse, val offer: PairOffer? = null)

    private var current: PairOffer? = null
    private val ignored = LinkedHashMap<String, Long>()
    private var seq = 0L

    /** The offer showing now (null once answered or older than [OFFER_TTL_MS], the life of the PC's code). */
    @Synchronized
    fun current(): PairOffer? {
        val c = current ?: return null
        if (clock() - c.at >= OFFER_TTL_MS) { current = null; return null }
        return c
    }

    /** [remote] is inside the ignore window. */
    @Synchronized
    fun isIgnored(remote: String): Boolean {
        val now = clock()
        ignored.entries.removeAll { now - it.value >= IGNORE_MS }
        return remote in ignored
    }

    @Synchronized
    fun handle(req: HttpRequest, remote: String): Result {
        if (!Tailnet.isTailscaleIpv4(remote)) return Result(HttpResponse.error(403, "Forbidden"))
        if (req.path != PAIR_OFFER_PATH) return Result(HttpResponse.error(400, "Unknown path"))
        if (req.method != "POST") return Result(HttpResponse.error(400, "POST only"))
        if (isIgnored(remote)) return Result(HttpResponse.error(429, "Ignored, try again later"))
        if (req.body.size > MAX_BODY) return Result(HttpResponse.error(400, "Body too large"))
        val body = decodeJsonOrNull<PairOfferBody>(req.body) ?: return Result(HttpResponse.error(400, "Bad body"))
        if (body.v != 1) return Result(HttpResponse.error(400, "Unsupported version"))
        if (PhonePairUri.isPhone(body.uri)) return Result(HttpResponse.error(400, "Not a PC pairing code"))
        val info = PairUri.parse(body.uri) ?: return Result(HttpResponse.error(400, "Bad pairing code"))
        // A node can only offer itself.
        if (info.host != remote) return Result(HttpResponse.error(403, "The code is not for this sender"))
        val showing = current()
        // The same PC sending again (a new code) replaces its own offer; anyone else waits.
        if (showing != null && showing.from != remote) return Result(HttpResponse.error(409, "busy"))
        // The name shown is the one in the code, which is what gets stored when pairing: a separate free-text name
        // would let the question say one PC and the pairing be another.
        val name = cleanName(info.name) ?: return Result(HttpResponse.error(400, "Bad pairing code"))
        val offer = PairOffer(++seq, remote, name, body.uri.trim(), info, clock())
        current = offer
        return Result(HttpResponse.json(202, "{\"ok\":true}"), offer)
    }

    /**
     * The user answered offer [id]: it stops showing; Ignore ([pair] false) also refuses its sender for [IGNORE_MS].
     * Returns the offer, or null when [id] is not the one showing (already answered, replaced or expired).
     */
    @Synchronized
    fun answer(id: Long, pair: Boolean): PairOffer? {
        val c = current()?.takeIf { it.id == id } ?: return null
        current = null
        if (!pair) {
            ignored[c.from] = clock()
            while (ignored.size > MAX_IGNORED) ignored.remove(ignored.keys.first())
        }
        return c
    }

    /** Drops the offer showing (the listener stopped). */
    @Synchronized
    fun clear() { current = null }

    companion object {
        const val MAX_BODY = 4096
        const val IGNORE_MS = 60_000L
        const val OFFER_TTL_MS = 5 * 60_000L
        /** Socket read timeout and the whole-request deadline. */
        const val TIMEOUT_MS = 5_000
        private const val MAX_IGNORED = 64

        fun cleanName(s: String): String? = s.trim().filterNot { it.isISOControl() }.take(64).takeIf { it.isNotEmpty() }

        /** One request from [input] with the listener's limits ([HttpParser]; body ≤ [MAX_BODY], head ≤ 4 KB). */
        fun read(input: InputStream): HttpRequest? = HttpParser.read(input, maxBody = MAX_BODY, maxHead = 4096)
    }
}
