// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.link

import android.annotation.SuppressLint
import android.bluetooth.BluetoothAdapter
import android.bluetooth.BluetoothDevice
import android.bluetooth.BluetoothManager
import android.bluetooth.BluetoothSocket
import android.content.Context
import android.os.SystemClock
import dev.orbit.app.data.AgentEntry
import dev.orbit.app.sync.BluetoothCollector
import dev.orbit.shared.Bt
import dev.orbit.shared.Link
import dev.orbit.shared.OrbitApi
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import java.io.Closeable
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger

/**
 * Loopback HTTP ↔ RFCOMM bridge to one PC (PROTOCOL 20.2). [OrbitApi] talks plain HTTP to 127.0.0.1:[port]; every
 * accepted socket is pumped both ways over its own RFCOMM connection to the PC's Orbit service (bonded, encrypted
 * link). A socket is bridged only when its first request carries this proxy's random secret in [Bt.PROXY_HEADER]
 * (it lives in this process only; loopback traffic is not visible to other apps), so other apps on the phone can't
 * borrow the link. The header is removed from that request before it is forwarded. Closes itself (and every link)
 * after [IDLE_MS] without traffic, unless [held] (the warm link, [WarmLinks]). At most [MAX_RFCOMM] RFCOMM
 * connections are open at once (the PC allows 4 per phone); a further loopback connection waits for a free one.
 */
@SuppressLint("MissingPermission") // BtLinks checks BLUETOOTH_CONNECT before creating proxies
class BtProxy(val device: BluetoothDevice, private val adapter: BluetoothAdapter, private val onClose: (BtProxy) -> Unit) {
    private val server = ServerSocket(0, 8, InetAddress.getLoopbackAddress())
    val port: Int = server.localPort
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val open = ConcurrentHashMap.newKeySet<Closeable>()
    private val bridges = AtomicInteger(0)
    private val secret = Bt.newProxySecret()
    @Volatile private var lastUse = SystemClock.elapsedRealtime()
    @Volatile var closed = false
        private set
    /** Warm link: not closed when idle (the service keeps it busy with a light request every 75 s). */
    @Volatile var held = false
    /** RFCOMM sockets counted against [MAX_RFCOMM] (each releases its permit once). */
    private val rfcomm = ConcurrentHashMap.newKeySet<BluetoothSocket>()
    private val permits = Semaphore(MAX_RFCOMM)
    private var warm: BluetoothSocket? = null
    private var warmAt = 0L

    init {
        scope.launch { acceptLoop() }
        scope.launch {
            while (isActive) {
                delay(IDLE_CHECK_MS)
                val now = SystemClock.elapsedRealtime()
                synchronized(this@BtProxy) { if (warm != null && now - warmAt > WARM_MS) { drop(warm); warm = null } }
                if (!held && now - lastUse > IDLE_MS) close()
            }
        }
    }

    /**
     * How [OrbitApi] reaches the PC through this proxy: kept-alive connections carrying the proxy secret, refused
     * (no request sent) once this proxy is closed.
     */
    fun link(): Link {
        lastUse = SystemClock.elapsedRealtime()
        return Bt.proxyLink(secret) { closed }
    }

    /**
     * Reads [client]'s first request head (≤ [Bt.MAX_HEAD] bytes, [HEAD_MS]) and returns it without the proxy header
     * plus whatever body bytes came with it; null (nothing forwarded) when the secret is missing or wrong.
     */
    private fun admit(client: Socket): ByteArray? = try {
        client.soTimeout = HEAD_MS
        val buf = ByteArray(Bt.MAX_HEAD)
        var len = 0
        var end = -1
        val input = client.getInputStream()
        while (end < 0 && len < buf.size) {
            val n = input.read(buf, len, buf.size - len)
            if (n < 0) break
            len += n
            end = Bt.headLength(buf, len)
        }
        client.soTimeout = 0
        if (end < 0) null else Bt.admit(buf.copyOf(end), secret)?.let { it + buf.copyOfRange(end, len) }
    } catch (_: IOException) {
        null
    }

    /**
     * True when the PC answers on RFCOMM: a link is already bridged, or a fresh connection succeeds within
     * [timeoutMs] (kept for the next accepted socket).
     */
    suspend fun warmUp(timeoutMs: Long): Boolean {
        if (closed) return false
        if (bridges.get() > 0) return true
        synchronized(this) { if (warm != null) return true }
        // Every allowed link is busy: the PC answers on them.
        if (!permits.tryAcquire()) return bridges.get() > 0
        val s = connectRfcomm(timeoutMs, acquired = true) ?: return false
        synchronized(this) {
            drop(warm)
            warm = s
            warmAt = SystemClock.elapsedRealtime()
        }
        return true
    }

    private fun takeWarm(): BluetoothSocket? = synchronized(this) { warm.also { warm = null } }

    /**
     * A connected RFCOMM socket holding one of the [MAX_RFCOMM] permits ([acquired]: the caller already took it;
     * otherwise waits up to [timeoutMs] for one), or null (permit returned).
     */
    private suspend fun connectRfcomm(timeoutMs: Long, acquired: Boolean = false): BluetoothSocket? = withContext(Dispatchers.IO) {
        if (!acquired && withTimeoutOrNull(timeoutMs) { permits.acquire() } == null) return@withContext null
        if (closed) { permits.release(); return@withContext null }
        runCatching { adapter.cancelDiscovery() } // needs BLUETOOTH_SCAN on 12+; skipped without it
        val s = try {
            device.createRfcommSocketToServiceRecord(SERVICE)
        } catch (_: Exception) {
            permits.release()
            return@withContext null
        }
        rfcomm += s
        open += s
        // connect() has no timeout of its own: closing the socket aborts it.
        val watchdog = scope.launch { delay(timeoutMs); closeQuietly(s) }
        try {
            s.connect()
            s
        } catch (_: Exception) {
            drop(s); open -= s
            null
        } finally {
            watchdog.cancel()
        }
    }

    private fun acceptLoop() {
        while (!closed) {
            val client = try { server.accept() } catch (_: IOException) { break }
            scope.launch { bridge(client) }
        }
    }

    private suspend fun bridge(client: Socket) {
        open += client
        val first = admit(client)
        if (first == null) { closeQuietly(client); open -= client; return }
        lastUse = SystemClock.elapsedRealtime()
        val bt = takeWarm() ?: connectRfcomm(CONNECT_MS)
        if (bt == null) { closeQuietly(client); open -= client; return }
        bridges.incrementAndGet()
        try {
            val up = scope.launch {
                try {
                    bt.outputStream.write(first)
                    bt.outputStream.flush()
                    pump(client.getInputStream(), bt.outputStream)
                } catch (_: IOException) {
                }
                drop(bt)
            }
            pump(bt.inputStream, client.getOutputStream())
            closeQuietly(client)
            up.join()
        } catch (_: IOException) {
        } finally {
            closeQuietly(client); drop(bt)
            open -= client; open -= bt
            bridges.decrementAndGet()
        }
    }

    private fun pump(input: InputStream, out: OutputStream) {
        val buf = ByteArray(16 * 1024)
        try {
            while (true) {
                val n = input.read(buf)
                if (n < 0) break
                out.write(buf, 0, n)
                out.flush()
                lastUse = SystemClock.elapsedRealtime()
            }
        } catch (_: IOException) {
        }
    }

    fun close() {
        if (closed) return
        closed = true
        closeQuietly(server)
        synchronized(this) { drop(warm); warm = null }
        rfcomm.toList().forEach(::drop)
        open.forEach(::closeQuietly)
        open.clear()
        scope.cancel()
        onClose(this)
    }

    private fun closeQuietly(c: Closeable?) { runCatching { c?.close() } }

    /** Closes an RFCOMM socket and returns its permit (once). */
    private fun drop(s: BluetoothSocket?) {
        if (s == null) return
        closeQuietly(s)
        if (rfcomm.remove(s)) permits.release()
    }

    companion object {
        val SERVICE: UUID = UUID.fromString(Bt.SERVICE_UUID)
        /** RFCOMM connect bound (SDP lookup + page; longer than the 1.5 s TCP steps: it is the last resort). */
        const val CONNECT_MS = 4_000L
        const val IDLE_MS = 60_000L
        /** RFCOMM connections per proxy (= per phone and PC; the PC refuses a 5th). */
        const val MAX_RFCOMM = 4
        private const val IDLE_CHECK_MS = 15_000L
        private const val WARM_MS = 10_000L
        private const val HEAD_MS = 5_000
    }
}

/**
 * Bluetooth proxies per paired PC, created on demand and closed when idle (PROTOCOL 20.2). The PC is only ever the
 * bonded device at its stored address, which comes from the pairing QR or a `GET /api/status` answered over Tailscale
 * or the pinned home-network channel. There is no search among bonded computers: an unauthenticated `/api/ping` id
 * is no proof of identity, and the token must not go to the wrong peer.
 */
@SuppressLint("MissingPermission") // available() checks BLUETOOTH_CONNECT
class BtLinks(private val app: Context) {
    private val proxies = ConcurrentHashMap<String, BtProxy>()
    private val mutex = Mutex()
    @Volatile private var heldIds: Set<String> = emptySet()
    private val _live = MutableStateFlow<Set<String>>(emptySet())

    /** Agent ids with an open Bluetooth proxy (Settings → Connections: "In use"). */
    val live: StateFlow<Set<String>> = _live.asStateFlow()

    private fun adapter(): BluetoothAdapter? =
        app.getSystemService(BluetoothManager::class.java)?.adapter?.takeIf { runCatching { it.isEnabled }.getOrDefault(false) }

    /** Permission granted and Bluetooth on. */
    fun available(): Boolean = BluetoothCollector.hasPermission(app) && adapter() != null

    /** This phone's Bluetooth radio is on (false when it can't be read). */
    fun adapterOn(): Boolean = adapter() != null

    /** [addr] is one of this phone's bonded devices (needs the permission; false without it). */
    fun isBonded(addr: String?): Boolean {
        if (addr == null || !available()) return false
        val adapter = adapter() ?: return false
        return runCatching { adapter.bondedDevices.orEmpty().any { it.address.equals(addr, ignoreCase = true) } }.getOrDefault(false)
    }

    /**
     * The warm links (PROTOCOL 20.2): proxies of [ids] stay open while idle; any other proxy goes back to the idle
     * close, and is closed at once unless [inUse] says requests still run over it.
     */
    fun hold(ids: Set<String>, inUse: (String) -> Boolean) {
        heldIds = ids
        proxies.forEach { (id, p) ->
            p.held = id in ids
            if (id !in ids && !inUse(id)) p.close()
        }
    }

    private fun publish() { _live.value = proxies.filterValues { !it.closed }.keys.toSet() }

    /** A proxy to [a]'s PC (the bonded device at its stored address) with a working RFCOMM link, or null. */
    suspend fun route(a: AgentEntry): BtProxy? = mutex.withLock {
        val addr = a.links.btAddr ?: return null
        proxies[a.id]?.let { p ->
            if (!p.closed && p.device.address.equals(addr, ignoreCase = true) && p.warmUp(BtProxy.CONNECT_MS)) return p
            p.close()
        }
        if (!available()) return null
        val adapter = adapter() ?: return null
        val bonded = runCatching { adapter.bondedDevices.orEmpty().toList() }.getOrDefault(emptyList())
        val d = bonded.firstOrNull { it.address.equals(addr, ignoreCase = true) } ?: return null
        return open(a.id, d, adapter)
    }

    private suspend fun open(agentId: String, d: BluetoothDevice, adapter: BluetoothAdapter): BtProxy? {
        val p = try {
            BtProxy(d, adapter) { proxies.remove(agentId, it); publish() }
        } catch (_: IOException) {
            return null
        }
        if (!p.warmUp(BtProxy.CONNECT_MS)) { p.close(); return null }
        p.held = agentId in heldIds
        proxies.put(agentId, p)?.takeIf { it !== p }?.close()
        publish()
        return p
    }

    /** Closes every proxy (Bluetooth switched off in settings). */
    fun closeAll() = proxies.values.toList().forEach { it.close() }

    companion object {
        const val LOOPBACK = "127.0.0.1"
    }
}
