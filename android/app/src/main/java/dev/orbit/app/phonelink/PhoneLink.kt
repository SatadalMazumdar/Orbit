// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.phonelink

import android.content.Context
import android.net.Network
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.SystemClock
import dev.orbit.app.data.ActionOutcome
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.data.SecretBox
import dev.orbit.app.msg.Messenger
import dev.orbit.app.sync.NetworkCollector
import dev.orbit.shared.ActionEvent
import dev.orbit.shared.ActionRequest
import dev.orbit.shared.ActionResult
import dev.orbit.shared.Actions
import dev.orbit.shared.ApiResult
import dev.orbit.shared.Device
import dev.orbit.shared.Devices
import dev.orbit.shared.Kinds
import dev.orbit.shared.Lan
import dev.orbit.shared.Link
import dev.orbit.shared.LiveMsg
import dev.orbit.shared.Location
import dev.orbit.shared.MediaControl
import dev.orbit.shared.Msg
import dev.orbit.shared.Msgs
import dev.orbit.shared.OrbitApi
import dev.orbit.shared.PHONE_NSD_TYPE
import dev.orbit.shared.PhoneActions
import dev.orbit.shared.PhoneCaps
import dev.orbit.shared.PhoneScope
import dev.orbit.shared.PhonePairInfo
import dev.orbit.shared.PhonePairRequest
import dev.orbit.shared.PhoneRelayBody
import dev.orbit.shared.PhoneRelayResult
import dev.orbit.shared.PhoneTrust
import dev.orbit.shared.RelaySig
import dev.orbit.shared.RingBody
import dev.orbit.shared.Tailnet
import dev.orbit.shared.Times
import dev.orbit.shared.Tokens
import dev.orbit.shared.Transport
import dev.orbit.shared.bodyAs
import dev.orbit.shared.decodeJsonOrNull
import dev.orbit.shared.encodeJson
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import java.util.concurrent.ConcurrentHashMap
import kotlin.coroutines.resume

/**
 * The client side of the phone link (PHONE-LINK 1–3): reaches paired phones directly — Tailscale (bound to the VPN
 * network) then the home network (stored addresses, NSD re-resolve), pinned TLS 1.3 either way — reads their device
 * rows, keeps their event streams open while Orbit is visible, runs controls on them, and falls back to the PC relay
 * (`to:` Msgs) when the direct path fails. Merged into the repository's list by [decorate] (no duplicates: the PC's row
 * of the same phone gets the fresher direct fields).
 */
class PhoneLink private constructor(private val app: Context) {
    private val store = PhoneStore.get(app)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    /** What a phone said directly: its rows (self first), when, over which transport, latency. */
    class Snap(val devices: List<Device>, val at: Long, val via: Transport, val latencyMs: Int?)

    private val snaps = ConcurrentHashMap<String, Snap>()
    private val memo = ConcurrentHashMap<String, Pair<Transport, Long>>()
    private val nsdAt = ConcurrentHashMap<String, Long>()
    private val _live = MutableStateFlow<Set<String>>(emptySet())
    /** Paired phones whose event stream is connected right now. */
    val live: StateFlow<Set<String>> = _live.asStateFlow()
    private val _errors = MutableStateFlow<Map<String, String>>(emptyMap())
    /** phoneId → why the last direct try failed (Settings shows it). */
    val errors: StateFlow<Map<String, String>> = _errors.asStateFlow()

    /** Hooks into the repository (set by it; avoids a construction cycle). */
    @Volatile var onDevices: (() -> Unit)? = null
    @Volatile var onAction: ((ActionEvent, Boolean) -> Unit)? = null

    private var liveJob: Job? = null
    private var liveHolders = 0

    fun phones(): List<PairedPhone> = store.value.phones
    fun isPaired(id: String?): Boolean = store.value.phone(id) != null

    /** The paired phone [d] is, or whose accessory it is. */
    fun phoneOf(d: Device): PairedPhone? = store.value.phone(d.id) ?: d.parentId?.let { store.value.phone(it) }

    fun via(): Map<String, Transport> = snaps.filterValues { fresh(it) }.mapValues { it.value.via }

    fun snapshot(id: String): Snap? = snaps[id]

    fun fresh(s: Snap?, id: String? = null): Boolean =
        s != null && (SystemClock.elapsedRealtime() - s.at < FRESH_MS || id != null && id in _live.value)

    // --- transports ---

    private fun tailnet(): Network? = NetworkCollector.tailnetNetwork(app)?.net
    private fun lanNet(): Network? = NetworkCollector.lanNetwork(app)?.first

    private fun client(p: PairedPhone, t: Transport, host: String, token: String?, timeoutMs: Int, net: Network): OrbitApi {
        // Pooled: rapid taps reuse one TLS connection (the phone's server keeps it ~6 min, PHONE-LINK 1).
        val link = Link(pin = p.pin, connectTimeoutMs = STEP_MS, keepAlive = true, open = { url -> net.openConnection(url) }, lookup = { h -> net.getAllByName(h) })
        val allow: (java.net.InetAddress) -> Boolean = if (t == Transport.TAILSCALE) Tailnet::isTailnet else { a -> Lan.isPrivate(a) }
        return OrbitApi(host, p.port, token, timeoutMs, allow, link)
    }

    /**
     * Runs [block] on [p] over the first transport that connects (remembered for [MEMO_MS]): Tailscale, then each stored
     * home-network address, then one found by NSD. A request that reached the phone never moves on (no duplicates).
     */
    suspend fun <T> call(p: PairedPhone, timeoutMs: Int, block: suspend OrbitApi.() -> ApiResult<T>): Pair<Transport?, ApiResult<T>> {
        val token = p.token() ?: return null to ApiResult.Err(401, "Pair ${p.name} again (token unreadable)")
        val steps = buildList<Pair<Transport, String>> {
            if (p.tsIp.isNotEmpty()) add(Transport.TAILSCALE to p.tsIp)
            p.lanIps.take(2).forEach { add(Transport.LAN to it) }
        }
        val remembered = memo[p.id]?.takeIf { SystemClock.elapsedRealtime() < it.second }?.first
        val ordered = if (remembered == null) steps else steps.sortedBy { if (it.first == remembered) 0 else 1 }
        var last: ApiResult<T> = ApiResult.Err(0, "No address for ${p.name}", true)
        for ((t, host) in ordered) {
            val net = (if (t == Transport.TAILSCALE) tailnet() else lanNet()) ?: run {
                last = ApiResult.Err(0, if (t == Transport.TAILSCALE) "Tailscale is off on this phone" else "Not on Wi-Fi", true)
                null
            } ?: continue
            val r = client(p, t, host, token, timeoutMs, net).block()
            if (r !is ApiResult.Err || !r.unreachable) return remember(p.id, t, r)
            last = r
        }
        // The stored home-network address may be stale: ask NSD (at most every 30 s per phone).
        val net = lanNet()
        if (net != null) discover(p, net)?.let { ip ->
            if (ip !in p.lanIps) store.editPhone(p.id) { it.copy(lanIps = (listOf(ip) + it.lanIps).distinct().take(4)) }
            val r = client(p, Transport.LAN, ip, token, timeoutMs, net).block()
            if (r !is ApiResult.Err || !r.unreachable) return remember(p.id, Transport.LAN, r)
            last = r
        }
        memo.remove(p.id)
        _errors.update { it + (p.id to ((last as? ApiResult.Err)?.message ?: "Unreachable")) }
        return null to last
    }

    private fun <T> remember(id: String, t: Transport, r: ApiResult<T>): Pair<Transport, ApiResult<T>> {
        memo[id] = t to SystemClock.elapsedRealtime() + MEMO_MS
        if (r is ApiResult.Err && r.code == 401) _errors.update { it + (id to "Not paired any more — pair again") }
        else _errors.update { it - id }
        return t to r
    }

    /** NSD `_orbit._tcp` on the home network: the service whose TXT `id` is [p]'s; its IPv4, or null within ~3 s. */
    private suspend fun discover(p: PairedPhone, net: Network): String? {
        val now = SystemClock.elapsedRealtime()
        if (nsdAt[p.id]?.let { now - it < NSD_EVERY_MS } == true) return null
        nsdAt[p.id] = now
        val nsd = app.getSystemService(NsdManager::class.java) ?: return null
        val found = java.util.concurrent.LinkedBlockingQueue<NsdServiceInfo>()
        val listener = object : NsdManager.DiscoveryListener {
            override fun onDiscoveryStarted(serviceType: String) = Unit
            override fun onDiscoveryStopped(serviceType: String) = Unit
            override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) = Unit
            override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) = Unit
            override fun onServiceLost(info: NsdServiceInfo) = Unit
            override fun onServiceFound(info: NsdServiceInfo) { if (info.serviceName.startsWith("Orbit-")) found.offer(info) }
        }
        if (runCatching { nsd.discoverServices(PHONE_NSD_TYPE, NsdManager.PROTOCOL_DNS_SD, listener) }.isFailure) return null
        try {
            return withTimeoutOrNull(NSD_MS) {
                var hit: String? = null
                while (hit == null) {
                    val info = withContext(Dispatchers.IO) { found.poll(250, java.util.concurrent.TimeUnit.MILLISECONDS) } ?: continue
                    val resolved = resolve(nsd, info) ?: continue
                    val id = resolved.attributes["id"]?.decodeToString()
                    @Suppress("DEPRECATION")
                    val ip = resolved.host?.hostAddress?.takeIf { Lan.isPrivateLiteral(it) }
                    if (id == p.id && ip != null) hit = ip
                }
                hit
            }
        } finally {
            runCatching { nsd.stopServiceDiscovery(listener) }
        }
    }

    @Suppress("DEPRECATION")
    private suspend fun resolve(nsd: NsdManager, info: NsdServiceInfo): NsdServiceInfo? = withTimeoutOrNull(1500) {
        suspendCancellableCoroutine { c ->
            runCatching {
                nsd.resolveService(info, object : NsdManager.ResolveListener {
                    override fun onResolveFailed(i: NsdServiceInfo, code: Int) { if (c.isActive) c.resume(null) }
                    override fun onServiceResolved(i: NsdServiceInfo) { if (c.isActive) c.resume(i) }
                })
            }.onFailure { if (c.isActive) c.resume(null) }
        }
    }

    // --- device rows ---

    /** `GET /api/devices` of every paired phone, in parallel (the refresh, PROTOCOL 8 cadence). */
    suspend fun refresh(): Unit = coroutineScope {
        phones().map { p -> async { runCatching { fetch(p) } } }.awaitAll()
        Unit
    }

    private suspend fun fetch(p: PairedPhone) {
        val (via, r) = call(p, FETCH_TIMEOUT) { devices() }
        val ok = (r as? ApiResult.Ok)?.value ?: return
        accept(p, ok.devices, via ?: Transport.TAILSCALE, r.latencyMs)
    }

    /** Stores [p]'s own rows (only its id and its accessories; anything else it lists is ignored). */
    private fun accept(p: PairedPhone, rows: List<Device>, via: Transport, latency: Int?) {
        val own = rows.take(64).filter { it.id == p.id || it.parentId == p.id }
            .map { d -> if (d.id == p.id) d.copy(source = "report", agent = false, hidden = false) else d.copy(hidden = false) }
        val self = own.firstOrNull { it.id == p.id } ?: return
        snaps[p.id] = Snap(listOf(self) + own.filter { it.id != p.id }, SystemClock.elapsedRealtime(), via, latency)
        // The phone tells where it is now (over the pinned channel): follow its Tailscale / home-network address.
        val ts = self.network?.tailscaleIp?.takeIf { Tailnet.isTailscaleIpv4(it) }
        val lan = self.network?.lanIp?.takeIf { Lan.isPrivateLiteral(it) }
        if (ts != null && ts != p.tsIp || lan != null && lan != p.lanIps.firstOrNull()) store.editPhone(p.id) { e ->
            e.copy(tsIp = ts ?: e.tsIp, lanIps = (listOfNotNull(lan) + e.lanIps).distinct().take(4))
        }
        if (self.name.isNotBlank() && self.name != p.name) store.editPhone(p.id) { it.copy(name = self.name.take(64)) }
    }

    /** Offline placeholders for paired phones nobody lists (PROTOCOL 8 "known"). */
    fun knownPhones(): List<Device> = phones().map { Device(id = it.id, name = it.name, kind = Kinds.PHONE, os = "android", source = "report") }

    /**
     * Merges the direct rows into [devices] (the PCs' merged list): the phone's own row gets the fresh direct fields
     * (online, battery, media, location, …), its accessories are added when no PC lists them; then every other phone's
     * controls are taken off ([withoutPhoneControls]). Re-sorted.
     */
    fun decorate(devices: List<Device>, selfId: String, hidden: Set<String>): List<Device> =
        withoutPhoneControls(merged(devices, selfId, hidden), selfId)

    /**
     * Remote-control scope (PhoneScope): another phone's row, and its accessories', offer no controls here — no ring,
     * media, volume, sound mode, Do Not Disturb, flashlight or locate — whatever a PC or an older phone lists. Status
     * (battery, network, location when shared) and Do Not Disturb state stay visible; "send" (files, links, clipboard)
     * and "call" (Calls & SMS) stay. What it plays is left out: every media view comes with controls.
     */
    private fun withoutPhoneControls(devices: List<Device>, selfId: String): List<Device> {
        val phoneIds = devices.filter { it.id != selfId && !it.agent && !it.isAccessory }.map { it.id }.toSet()
        return devices.map { d ->
            val otherPhone = d.id in phoneIds || (d.isAccessory && d.parentId in phoneIds)
            if (!otherPhone) d else {
                // Kept: "send" and the Calls & SMS module's "call" (placing a call through that phone, confirmed there).
                val caps = if (d.caps.isEmpty()) listOfNotNull("send".takeIf { !d.isAccessory }, "calls".takeIf { "call" in d.actions })
                else d.caps.filter { it in KEPT_CAPS && !d.isAccessory }
                d.copy(
                    actions = d.actions.filter { it == "call" }, primary = null, dndSettable = false,
                    // what it plays and its volume come with play / pause / seek / volume controls everywhere: not shown
                    media = null, volume = null, soundMode = null, torch = null,
                    caps = caps.ifEmpty { listOf(PhoneScope.NO_CAPS) },
                )
            }
        }
    }

    private val KEPT_CAPS = setOf(PhoneCaps.SEND, "calls", "notify")

    private fun merged(devices: List<Device>, selfId: String, hidden: Set<String>): List<Device> {
        if (phones().isEmpty()) return devices
        val byId = LinkedHashMap<String, Device>().apply { devices.forEach { put(it.id, it) } }
        var changed = false
        val now = SystemClock.elapsedRealtime()
        for (p in phones()) {
            val s = snaps[p.id] ?: continue
            val row = byId[p.id] ?: continue
            val d = s.devices.firstOrNull() ?: continue
            if (fresh(s, p.id)) {
                byId[p.id] = row.copy(
                    name = row.name.ifBlank { d.name }, kind = d.kind, online = true, lastSeen = d.lastSeen ?: Times.now(),
                    battery = d.battery ?: row.battery, network = (d.network ?: row.network)?.copy(latencyMs = s.latencyMs),
                    media = d.media, volume = d.volume, soundMode = d.soundMode, dnd = d.dnd, torch = d.torch, dndSettable = d.dndSettable ?: row.dndSettable,
                    location = d.location ?: row.location, caps = (row.caps + d.caps).distinct(),
                    actions = (row.actions + d.actions).distinct(), primary = row.primary ?: d.primary,
                    updatedAt = d.updatedAt ?: row.updatedAt,
                )
                for (acc in s.devices.drop(1)) if (acc.id !in byId) byId[acc.id] = acc.copy(hidden = acc.id in hidden)
                changed = true
            } else if (now - s.at < STALE_MS && row.online) {
                byId[p.id] = row.copy(dnd = row.dnd ?: d.dnd, location = row.location ?: d.location)
                changed = true
            }
        }
        return if (changed) Devices.sorted(byId.values.toList(), selfId) else devices
    }

    // --- live event streams (while Orbit is visible) ---

    fun startLive() {
        synchronized(this) {
            liveHolders++
            if (liveJob?.isActive == true) return
            liveJob = scope.launch {
                try {
                    store.data.map { d -> d.phones.map { it.id }.toSet() }.distinctUntilChanged().collectLatest { ids ->
                        coroutineScope { for (id in ids) launch { stream(id) } }
                    }
                } finally { _live.value = emptySet() }
            }
        }
    }

    fun stopLive() {
        synchronized(this) {
            liveHolders = (liveHolders - 1).coerceAtLeast(0)
            if (liveHolders > 0) return
            liveJob?.cancel()
            liveJob = null
        }
    }

    private suspend fun stream(id: String) {
        var step = 0
        try {
            while (true) {
                val p = store.value.phone(id) ?: return
                var hello = false
                val (_, r) = call(p, STREAM_CONNECT_MS) {
                    events { ev ->
                        when (val m = LiveMsg.parse(ev)) {
                            is LiveMsg.Hello -> { hello = true; _live.update { it + id }; m.devices?.let { onRows(p, it) } }
                            is LiveMsg.DeviceList -> onRows(p, m.devices)
                            is LiveMsg.Action -> if (m.event.actionId.isNotEmpty()) onAction?.invoke(m.event, true)
                            else -> Unit
                        }
                    }
                }
                _live.update { it - id }
                if (hello) step = 0
                val wait = if (r is ApiResult.Err && (r.code == 401 || r.code == 403 || r.code == 404)) 5 * 60_000L
                else BACKOFF[step.coerceAtMost(BACKOFF.lastIndex)]
                step++
                delay(wait)
            }
        } finally { _live.update { it - id } }
    }

    private fun onRows(p: PairedPhone, rows: List<Device>) {
        accept(p, rows, memo[p.id]?.first ?: Transport.TAILSCALE, snaps[p.id]?.latencyMs)
        onDevices?.invoke()
    }

    // --- actions: none. One phone never controls another (PhoneScope); sends and sync below. ---

    /**
     * A direct `POST /api/msg` to a paired phone (ring, clipboard, link / text); null = not paired or unreachable.
     * [timeoutMs]: longer for a Msg the other phone may ask its user about first ("ask" trust, 30 s).
     */
    suspend fun sendMsg(m: Msg, timeoutMs: Int = MSG_TIMEOUT): ApiResult<Unit>? {
        val p = store.value.phone(m.to) ?: return null
        val (via, r) = call(p, timeoutMs) { msg(m) }
        return if (via == null && r is ApiResult.Err && r.unreachable) null else r
    }

    /**
     * SYNC §3: [m] (to `*`) straight to every paired phone, in parallel, best effort — the PCs relay it too and the
     * receivers dedupe by id. Refusals ("ask" trust) and unreachable phones are simply skipped.
     */
    suspend fun broadcastMsg(m: Msg): Unit = coroutineScope {
        phones().map { p -> async { runCatching { call(p, MSG_TIMEOUT) { msg(m) } } } }.awaitAll()
        Unit
    }

    // --- pairing (this phone scanned another's code) ---

    /**
     * PHONE-LINK 2, phone B: redeems [info]'s one-time code at phone A over TLS pinned to the QR's key — its Tailscale
     * address (bound to the VPN network), else its home-network address — sending this phone's id, name, key pin, where
     * A reaches it and a fresh token for A. Stores A with A's token (sealed) and the hash of ours.
     */
    suspend fun pair(info: PhonePairInfo): ActionOutcome {
        if (!PhoneTls.supported) return ActionOutcome(false, "Phone pairing needs Android 10 or newer")
        val settings = OrbitSettings.get(app)
        val selfId = settings.phoneId()
        if (info.id == selfId) return ActionOutcome(false, "That's this phone's own code")
        val mine = Tokens.newToken()
        val ts = NetworkCollector.tailscaleIp(app)
        val req = PhonePairRequest(info.code, selfId, settings.snapshot().phoneName, PhoneTls.pin(selfId), mine, tsIp = ts,
            lanIp = lanIp())
        val tmp = PairedPhone(info.id, info.name, info.pin, "", "", info.tsIp, info.lanIps, info.port)
        var last: ApiResult<dev.orbit.shared.PhonePairResponse> = ApiResult.Err(0, "No address in the code", true)
        val steps = buildList {
            if (info.tsIp.isNotEmpty()) add(Transport.TAILSCALE to info.tsIp)
            info.lanIps.forEach { add(Transport.LAN to it) }
        }
        for ((t, host) in steps) {
            val net = (if (t == Transport.TAILSCALE) tailnet() else lanNet()) ?: continue
            last = client(tmp, t, host, null, PAIR_TIMEOUT, net).phonePair(req)
            if (last !is ApiResult.Err || !(last as ApiResult.Err).unreachable) break
        }
        val resp = when (val r = last) {
            is ApiResult.Ok -> r.value
            is ApiResult.Err -> return ActionOutcome(false, when {
                r.code == 401 -> "${info.name} refused the code (expired or already used) — show a new one"
                r.unreachable && steps.none { (t, _) -> (if (t == Transport.TAILSCALE) tailnet() else lanNet()) != null } ->
                    "Turn on Tailscale or join the same Wi-Fi as ${info.name}"
                else -> "Can't reach ${info.name}: ${r.message}"
            })
        }
        if (resp.id != info.id || !Tokens.plausible(resp.token)) return ActionOutcome(false, "Bad reply from ${info.name}")
        val sealed = SecretBox.seal(resp.token) ?: return ActionOutcome(false, "Can't store the token securely on this phone")
        val old = store.value.phone(info.id)
        store.upsert(PairedPhone(
            id = info.id, name = dev.orbit.shared.PhonePairUri.cleanName(resp.name) ?: info.name, pin = info.pin, outToken = sealed,
            inHash = Tokens.hash(mine), tsIp = info.tsIp, lanIps = info.lanIps, port = info.port,
            trust = old?.trust ?: PhoneTrust.FULL, pairedAt = Times.now(), leftBehind = old?.leftBehind ?: true,
        ))
        PhoneHost.get(app).forget(info.id)
        PhoneHost.get(app).kick()
        return ActionOutcome(true, "Paired with ${info.name}")
    }

    private fun lanIp(): String? {
        val net = lanNet() ?: return null
        val lp = runCatching { app.getSystemService(android.net.ConnectivityManager::class.java)?.getLinkProperties(net) }.getOrNull() ?: return null
        return lp.linkAddresses.mapNotNull { it.address.hostAddress }.firstOrNull { Lan.isPrivateLiteral(it) && ':' !in it }
    }

    /** Forgets [id] here (its token stops working at once on this phone). */
    fun unpair(id: String) {
        store.remove(id)
        snaps.remove(id)
        memo.remove(id)
        PhoneHost.get(app).forget(id)
        scope.launch { runCatching { OrbitSettings.get(app).forgetShotPhone(id) } }
    }

    companion object {
        const val PHONE_SRC = "report"
        private const val STEP_MS = 2000
        private const val MEMO_MS = 60_000L
        private const val FETCH_TIMEOUT = 4000
        /** Long enough for an "ask" prompt (30 s) on the other phone. */
        const val ACTION_TIMEOUT = 40_000
        private const val MSG_TIMEOUT = 8000
        private const val PAIR_TIMEOUT = 10_000
        private const val STREAM_CONNECT_MS = 5000
        private const val FRESH_MS = 90_000L
        private const val STALE_MS = 30 * 60_000L
        private const val NSD_MS = 3000L
        private const val NSD_EVERY_MS = 30_000L
        private val BACKOFF = longArrayOf(1_000, 2_000, 5_000, 10_000)

        @android.annotation.SuppressLint("StaticFieldLeak") // holds the application context only
        @Volatile private var instance: PhoneLink? = null
        fun get(context: Context): PhoneLink = instance ?: synchronized(this) {
            instance ?: PhoneLink(context.applicationContext).also { instance = it }
        }
    }
}
