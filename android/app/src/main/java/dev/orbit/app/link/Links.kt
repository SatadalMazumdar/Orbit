// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.link

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.os.SystemClock
import dev.orbit.app.data.AgentEntry
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.data.SettingsData
import dev.orbit.app.sync.NetworkCollector
import dev.orbit.shared.ApiResult
import dev.orbit.shared.Lan
import dev.orbit.shared.LanDiscovery
import dev.orbit.shared.Link
import dev.orbit.shared.OrbitApi
import dev.orbit.shared.PairInfo
import dev.orbit.shared.Ping
import dev.orbit.shared.Steps
import dev.orbit.shared.Transport
import dev.orbit.shared.WarmLink
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.withContext
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.SocketTimeoutException
import java.util.concurrent.ConcurrentHashMap

/**
 * Transport selection per paired agent (PROTOCOL 20.4): Tailscale (tailnet address, requests bound to the phone's
 * Tailscale VPN network, never sent over any other network) → home network
 * (switch on + LAN info known; UDP rediscovery when the stored IPs fail) → Bluetooth (switch on). A step that can't
 * connect within [STEP_MS] falls through to the next; a request that reached the PC never does (no duplicates).
 * Tailscale gets the request's full timeout when no later step can answer right now, and one full-length second
 * try when it was cut short and everything else failed too ([Steps]).
 * The working transport is remembered for [MEMO_MS] and published in [via] (Bluetooth is not re-remembered while
 * remembered, so Tailscale / home network are retried at least every [MEMO_MS]); a network change drops the memo
 * ([forgetRoutes]). While the PC reports Bluetooth off, RFCOMM is still tried with a back-off
 * ([WarmLink.btAllowed]). Nothing here polls: every attempt is driven by a request (or the warm link, [keepWarm]).
 */
class Links(private val app: Context, private val settings: OrbitSettings) {
    private class Memo(val t: Transport, val until: Long)

    private val memo = ConcurrentHashMap<String, Memo>()
    private val discoveredAt = ConcurrentHashMap<String, Long>()
    /** agentId → elapsed ms of the last RFCOMM try while its PC reported Bluetooth off. */
    private val btTriedAt = ConcurrentHashMap<String, Long>()
    /** agentId → elapsed ms of its last full-length Tailscale second try ([Steps.secondChance]). */
    private val secondTryAt = ConcurrentHashMap<String, Long>()
    private val _via = MutableStateFlow<Map<String, Transport>>(emptyMap())
    private val _directDown = MutableStateFlow<Set<String>>(emptySet())
    val bt = BtLinks(app)

    /**
     * agentIds whose Tailscale and home network steps all failed on their last try, with none answering since: only
     * these get a warm Bluetooth link ([WarmLink.Candidate.directDown]; "not tried yet" is not down).
     */
    val directDown: StateFlow<Set<String>> = _directDown.asStateFlow()

    /** [a] has a Tailscale or home network route at all (without one, Bluetooth is its only way). */
    fun hasDirect(a: AgentEntry, s: SettingsData): Boolean = a.host.isNotBlank() || s.lanEnabled && a.links.lanUsable

    /** agentId → transport of its last successful request (absent: unreachable / not tried yet). */
    val via: StateFlow<Map<String, Transport>> = _via.asStateFlow()

    fun current(agentId: String): Transport? = _via.value[agentId]

    /**
     * Runs [call] on [a] over the first transport that connects; also returns that transport. [noBluetooth]: skip
     * Bluetooth (large downloads such as updates, PROTOCOL 21.3).
     */
    suspend fun <T> callVia(
        a: AgentEntry, s: SettingsData, token: String?, timeoutMs: Int, noBluetooth: Boolean = false,
        call: suspend OrbitApi.() -> ApiResult<T>,
    ): Pair<Transport?, ApiResult<T>> {
        val order = order(a, s).let { o -> if (noBluetooth) o - Transport.BLUETOOTH else o }
        // Bluetooth is the only fallback switched on, but this PC's address was never learnt (paired before it was
        // stored): say how to get it, PROTOCOL 20.2.
        val btHint = if (!noBluetooth && s.btEnabled && !s.lanEnabled && a.links.btAddr == null) BT_ADDR_HINT else null
        if (order.isEmpty()) {
            val why = when {
                noBluetooth && a.host.isBlank() -> "Needs Tailscale or Home network (not Bluetooth)"
                btHint != null -> "No connection to ${a.name}. $btHint"
                s.btEnabled && a.links.btOff && a.links.btAddr != null -> "No connection to ${a.name} (Bluetooth is off on it)"
                a.host.isBlank() -> "Turn on Home network or Bluetooth in Settings → Connections"
                else -> "No connection to ${a.name}"
            }
            return null to ApiResult.Err(0, why, true)
        }
        var last: ApiResult.Err = ApiResult.Err(0, "Unreachable", true)
        val direct = order.count { it != Transport.BLUETOOTH }
        var directFailed = 0
        var tsErr: ApiResult.Err? = null
        var tsCutShort = false
        // The PC answered (or the request got through and then failed) on [t]: nothing else is tried.
        fun reached(t: Transport, r: ApiResult<T>): Pair<Transport?, ApiResult<T>> {
            // Only a transport the PC answered on is remembered: a network error mid-exchange (code 0) may be
            // this route failing, and remembering it would keep every later request on it (no fallback).
            if (WarmLink.answered(r)) {
                if (t != Transport.BLUETOOTH) _directDown.update { it - a.id }
                else if (direct > 0 && directFailed == direct) _directDown.update { it + a.id }
                remember(a.id, t)
            } else {
                memo.remove(a.id)
            }
            // ---- Smart triggers (PROTOCOL 26) ---- a paired PC answered over the home network: that Wi-Fi is home
            if (t == Transport.LAN && r is ApiResult.Ok) dev.orbit.app.rules.HomeAway.onLanSuccess(app)
            // ---- end Smart triggers ----
            return t to r
        }
        for ((i, t) in order.withIndex()) {
            val r = when (t) {
                Transport.TAILSCALE -> {
                    val later = order.drop(i + 1)
                    val step = Steps.tailscaleMs(
                        lanNow = Transport.LAN in later && NetworkCollector.lanNetwork(app) != null,
                        btNow = Transport.BLUETOOTH in later && bt.available(),
                    )
                    tailscale(a, token, timeoutMs, step, call).also {
                        tsErr = (it as? ApiResult.Err)?.takeIf { e -> e.unreachable }
                        tsCutShort = step != null && tsErr?.message == OrbitApi.TIMED_OUT
                    }
                }
                Transport.LAN -> lan(a, token, timeoutMs, call)
                Transport.BLUETOOTH -> bluetooth(a, token, timeoutMs, call)
            }
            if (r !is ApiResult.Err || !r.unreachable) return reached(t, r)
            if (t != Transport.BLUETOOTH) directFailed++
            last = r
        }
        val now = SystemClock.elapsedRealtime()
        if (Steps.secondChance(tsCutShort, secondTryAt[a.id], now)) {
            secondTryAt[a.id] = now
            val r = tailscale(a, token, timeoutMs, null, call)
            if (r !is ApiResult.Err || !r.unreachable) {
                directFailed = 0
                return reached(Transport.TAILSCALE, r)
            }
            tsErr = r
        }
        if (direct > 0 && directFailed == direct) _directDown.update { it + a.id }
        if (!noBluetooth) {
            memo.remove(a.id)
            _via.update { it - a.id }
        }
        val l = Steps.shown(tsErr, last)
        if (btHint != null) return null to l.copy(message = "${l.message}. $btHint")
        return null to l
    }

    suspend fun <T> call(
        a: AgentEntry, s: SettingsData, token: String?, timeoutMs: Int, noBluetooth: Boolean = false, call: suspend OrbitApi.() -> ApiResult<T>,
    ): ApiResult<T> = callVia(a, s, token, timeoutMs, noBluetooth, call).second

    /** A client on the transport that answers `GET /api/ping` now (long-lived users: the screen viewer). */
    suspend fun client(a: AgentEntry, s: SettingsData, token: String, timeoutMs: Int): OrbitApi? {
        var api: OrbitApi? = null
        callVia(a, s, token, timeoutMs) { ping().also { if (it is ApiResult.Ok) api = this } }
        return api
    }

    /**
     * `POST /api/pair` for a scanned/typed [info] (no token yet): Tailscale (on the VPN network only) when the QR has
     * a host, else (or when it can't connect) the QR's home-network addresses with its pin. Independent of the
     * Connections switches: the user is pairing at the PC.
     */
    suspend fun <T> pairCall(info: PairInfo, timeoutMs: Int, call: suspend OrbitApi.() -> ApiResult<T>): Pair<Transport?, ApiResult<T>> {
        var last: ApiResult<T> = ApiResult.Err(0, "Unreachable", true)
        val pin = info.pin
        val lanIps = if (pin != null) info.lanIps else emptyList()
        val net = NetworkCollector.lanNetwork(app)?.first
        var tsCutShort = false
        if (info.host.isNotEmpty()) {
            val step = Steps.tailscaleMs(lanNow = lanIps.isNotEmpty() && net != null, btNow = false)
            last = onTailnet(info.host, info.port, null, timeoutMs, step, call)
            if (last !is ApiResult.Err || !last.unreachable) return Transport.TAILSCALE to last
            tsCutShort = step != null && last.message == OrbitApi.TIMED_OUT
        }
        if (pin == null) return null to last
        for (ip in lanIps) {
            last = OrbitApi(ip, info.lanPort, null, timeoutMs, Lan::isPrivate, lanLink(pin, net)).call()
            if (last !is ApiResult.Err || !last.unreachable) return Transport.LAN to last
        }
        // The user is pairing now: a Tailscale connect cut short gets its full time before giving up.
        if (tsCutShort) {
            last = onTailnet(info.host, info.port, null, timeoutMs, null, call)
            if (last !is ApiResult.Err || !last.unreachable) return Transport.TAILSCALE to last
        }
        return null to last
    }

    /** `GET /api/ping` at a typed Tailscale [host] (manual pairing), over the Tailscale VPN network only. */
    suspend fun tailnetPing(host: String, port: Int, timeoutMs: Int): ApiResult<Ping> =
        onTailnet(host, port, null, timeoutMs, null) { ping() }

    /** Forget remembered transports (a Connections switch changed). */
    fun reset() {
        memo.clear()
        btTriedAt.clear()
        secondTryAt.clear()
        _via.value = emptyMap()
        _directDown.value = emptySet()
    }

    /**
     * A network came or went (Tailscale VPN, Wi-Fi): the next request tries every transport in order again at once
     * instead of after [MEMO_MS]. [via] and [directDown] stay until that request answers.
     */
    fun forgetRoutes() {
        memo.clear()
        btTriedAt.clear()
        secondTryAt.clear()
    }

    /**
     * Warm link keep-alive (PROTOCOL 20.2): `GET /api/ping` with [token] over [a]'s Bluetooth proxy only (the bonded
     * device at its stored address), which [BtLinks.hold] keeps open. True when the PC answered. It never sets the
     * remembered transport: requests still try Tailscale and the home network first.
     */
    suspend fun keepWarm(a: AgentEntry, token: String, timeoutMs: Int): Boolean {
        if (a.links.btAddr == null) return false
        return bluetooth(a, token, timeoutMs) { ping(authed = true) } is ApiResult.Ok // authenticated: PROTOCOL 20.2
    }

    private fun order(a: AgentEntry, s: SettingsData): List<Transport> {
        val now = SystemClock.elapsedRealtime()
        val all = buildList {
            if (a.host.isNotBlank()) add(Transport.TAILSCALE)
            if (s.lanEnabled && a.links.lanUsable) add(Transport.LAN)
            // Only the bonded PC whose address came from the QR or a verified status (PROTOCOL 20.2). Bluetooth off
            // on the PC: still tried now and then, its radio may be back.
            val btInUse = _via.value[a.id] == Transport.BLUETOOTH || a.id in bt.live.value
            if (s.btEnabled && a.links.btAddr != null && WarmLink.btAllowed(a.links.btOff, btInUse, btTriedAt[a.id], now)) {
                add(Transport.BLUETOOTH)
            }
        }
        val m = memo[a.id]?.takeIf { it.until > SystemClock.elapsedRealtime() && it.t in all }?.t ?: return all
        return listOf(m) + (all - m)
    }

    private fun remember(agentId: String, t: Transport) {
        val now = SystemClock.elapsedRealtime()
        val old = memo[agentId]
        // Bluetooth keeps its first expiry: Tailscale / home network get another chance every MEMO_MS.
        val keep = t == Transport.BLUETOOTH && old != null && old.t == t && old.until > now
        if (!keep) memo[agentId] = Memo(t, now + MEMO_MS)
        if (_via.value[agentId] != t) _via.update { it + (agentId to t) }
    }

    private suspend fun <T> tailscale(
        a: AgentEntry, token: String?, timeoutMs: Int, step: Int?, call: suspend OrbitApi.() -> ApiResult<T>,
    ): ApiResult<T> = onTailnet(a.host, a.port, token, timeoutMs, step, call)

    /**
     * PROTOCOL 19.3: [host] is reached only through the Tailscale VPN network (VPN transport + a tailnet address of
     * its own), with the socket and the MagicDNS lookup bound to it. Without that network nothing is sent (the
     * bearer token never goes over Wi-Fi/cellular, where 100.64/10 may be a carrier or hotspot address).
     */
    private suspend fun <T> onTailnet(
        host: String, port: Int, token: String?, timeoutMs: Int, step: Int?, call: suspend OrbitApi.() -> ApiResult<T>,
    ): ApiResult<T> {
        val net = NetworkCollector.tailnetNetwork(app)?.net ?: return ApiResult.Err(0, Steps.TAILSCALE_OFF, true)
        val link = Link(connectTimeoutMs = step, open = { url -> net.openConnection(url) }, lookup = { h -> net.getAllByName(h) })
        return OrbitApi(host, port, token, timeoutMs, link = link).call()
    }

    private fun lanLink(pin: String, net: Network?) =
        Link(pin = pin, connectTimeoutMs = STEP_MS, open = net?.let { n -> { url -> n.openConnection(url) } })

    private suspend fun <T> lan(a: AgentEntry, token: String?, timeoutMs: Int, call: suspend OrbitApi.() -> ApiResult<T>): ApiResult<T> {
        val net = NetworkCollector.lanNetwork(app)?.first ?: return ApiResult.Err(0, "Not on Wi-Fi", true)
        val pin = a.links.pin ?: return ApiResult.Err(0, "Home network not set up", true)
        val port = a.links.lanPort ?: Lan.DEFAULT_PORT
        var last: ApiResult<T> = ApiResult.Err(0, "PC not found on this network", true)
        val tried = a.links.lanIps.take(MAX_LAN_TRIES)
        for (ip in tried) {
            last = OrbitApi(ip, port, token, timeoutMs, Lan::isPrivate, lanLink(pin, net)).call()
            if (last !is ApiResult.Err || !last.unreachable) return last
        }
        val hit = discover(a, net, port, pin) ?: return last
        if (hit.ip in tried && hit.port == port) return last
        settings.editAgent(a.id) { e ->
            e.copy(links = e.links.copy(lanIps = (listOf(hit.ip) + e.links.lanIps).distinct().take(4), lanPort = hit.port))
        }
        return OrbitApi(hit.ip, hit.port, token, timeoutMs, Lan::isPrivate, lanLink(pin, net)).call()
    }

    /**
     * UDP discovery (PROTOCOL 20.1): `{"orbit":"discover","v":1}` to 255.255.255.255 and the subnet broadcast on
     * the Wi-Fi/Ethernet network; only a reply with this agent's id and stored pin counts. At most once per
     * [DISCOVER_EVERY_MS] per agent.
     */
    private suspend fun discover(a: AgentEntry, net: Network, port: Int, pin: String): LanDiscovery.Hit? = withContext(Dispatchers.IO) {
        val now = SystemClock.elapsedRealtime()
        if (discoveredAt[a.id]?.let { now - it < DISCOVER_EVERY_MS } == true) return@withContext null
        discoveredAt[a.id] = now
        val targets = buildList {
            add(InetAddress.getByName("255.255.255.255"))
            runCatching { app.getSystemService(ConnectivityManager::class.java)?.getLinkProperties(net)?.linkAddresses }.getOrNull()
                .orEmpty().mapNotNullTo(this) { Lan.broadcastOf(it.address, it.prefixLength) }
        }.distinct()
        runCatching {
            DatagramSocket().use { sock ->
                net.bindSocket(sock)
                sock.broadcast = true
                sock.soTimeout = 250
                targets.forEach { t -> runCatching { sock.send(DatagramPacket(LanDiscovery.REQUEST, LanDiscovery.REQUEST.size, t, port)) } }
                val buf = ByteArray(1024)
                val deadline = SystemClock.elapsedRealtime() + DISCOVER_MS
                while (SystemClock.elapsedRealtime() < deadline) {
                    val p = DatagramPacket(buf, buf.size)
                    try {
                        sock.receive(p)
                    } catch (_: SocketTimeoutException) {
                        continue
                    }
                    LanDiscovery.accept(buf.copyOf(p.length), p.address, a.id, pin)?.let { return@runCatching it }
                }
                null
            }
        }.getOrNull()
    }

    private suspend fun <T> bluetooth(
        a: AgentEntry, token: String?, timeoutMs: Int, call: suspend OrbitApi.() -> ApiResult<T>,
    ): ApiResult<T> {
        if (!bt.available()) return ApiResult.Err(0, "Bluetooth is off or not allowed", true)
        if (a.links.btOff) btTriedAt[a.id] = SystemClock.elapsedRealtime()
        val proxy = bt.route(a) ?: return ApiResult.Err(0, if (a.links.btOff) "Bluetooth is off on ${a.name}" else "PC not in Bluetooth range", true)
        // Bluetooth is slow (~100–200 kB/s): reads get extra time.
        val api = OrbitApi(BtLinks.LOOPBACK, proxy.port, token, timeoutMs * 2, InetAddress::isLoopbackAddress, proxy.link())
        return api.call()
    }

    companion object {
        const val BT_ADDR_HINT = "Re-scan this PC's pairing code or connect once over Tailscale/home network to enable Bluetooth."
        /** Connect timeout of each step but the last (PROTOCOL 20.4). */
        const val STEP_MS = Steps.STEP_MS
        const val MEMO_MS = 60_000L
        private const val DISCOVER_MS = 1500L
        private const val DISCOVER_EVERY_MS = 30_000L
        private const val MAX_LAN_TRIES = 2
    }
}
