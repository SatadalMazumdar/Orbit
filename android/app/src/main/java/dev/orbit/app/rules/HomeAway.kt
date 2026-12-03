// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.rules

import android.Manifest
import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.wifi.WifiManager
import android.os.Build
import android.util.Log
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.data.SettingsData
import dev.orbit.app.msg.Messenger
import dev.orbit.app.sync.NetworkCollector
import dev.orbit.app.sync.granted
import dev.orbit.shared.ApiResult
import dev.orbit.shared.HomeStateBody
import dev.orbit.shared.HomeWifi
import dev.orbit.shared.Msgs
import dev.orbit.shared.Rules
import dev.orbit.shared.Times
import dev.orbit.shared.WifiPrint
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.net.Inet4Address

/**
 * Home / away for the PCs' smart triggers (PROTOCOL 26), from the Wi-Fi network only — no location, no SSID needed.
 * A home network is a [WifiPrint] (IPv4 prefix + gateway + DHCP server, from LinkProperties), learnt when a request
 * to a paired PC succeeds over the home-network transport ([onLanSuccess]) or added in Settings ("This Wi-Fi is
 * home"). The decision ([Rules.step]): HOME as soon as a connected Wi-Fi matches, AWAY after [Rules.AWAY_AFTER_MS]
 * without one; each change is sent once as `home_state` to "*" through a PC, retried on the next network change /
 * service refresh until a PC accepted it. Driven by [OrbitService][dev.orbit.app.service.OrbitService].
 */
object HomeAway {
    private const val TAG = "OrbitHomeAway"
    private val lock = Mutex()
    private val sendLock = Mutex()
    private val io = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    @Volatile private var serviceScope: CoroutineScope? = null
    private var awayJob: Job? = null
    @Volatile private var lastLearnt: String? = null

    /** The service started: evaluate once (sends only when the decision differs from the stored one, or is unsent). */
    fun start(context: Context, scope: CoroutineScope) {
        val app = context.applicationContext
        serviceScope = scope
        scope.launch { evaluate(app) }
    }

    fun stop() {
        serviceScope = null
        synchronized(this) { awayJob?.cancel(); awayJob = null }
    }

    /** Re-evaluates the decision (network change, refresh, the away re-check) and sends it when it changed / is unsent. */
    suspend fun evaluate(context: Context) {
        val app = context.applicationContext
        val settings = OrbitSettings.get(app)
        val after = lock.withLock {
            val s = settings.snapshot()
            val prints = currentWifi(app).map { it.second }
            val now = System.currentTimeMillis()
            settings.editHomePresence { prev ->
                val next = Rules.step(s.homeWifi.entries, prints, prev, now)
                if (next.home != null && next.home != prev.home) next.copy(pending = true) else next
            }.second.also { scheduleRecheck(app, it.awayAt, now) }
        }
        if (after.pending) flush(app)
    }

    /** Sends the stored decision while it is unsent; one send at a time. */
    private suspend fun flush(app: Context) = sendLock.withLock {
        val settings = OrbitSettings.get(app)
        val p = settings.snapshot().homePresence
        val home = p.home ?: return@withLock
        if (!p.pending) return@withLock
        val body = HomeStateBody(home = home, since = Times.formatMillis(p.since))
        val r = runCatching { Messenger.sendViaPc(app, Messenger.create(app, Msgs.HOME_STATE, Msgs.ALL, body)) }
            .getOrElse { ApiResult.Err(0, it.message ?: "send failed") }
        if (r is ApiResult.Ok) {
            settings.editHomePresence { if (it.home == home && it.since == p.since) it.copy(pending = false) else it }
            Log.i(TAG, "home_state sent: ${if (home) "home" else "away"} since ${body.since}")
        } else {
            Log.i(TAG, "home_state not sent yet (${(r as ApiResult.Err).message}); retried on the next network change")
        }
    }

    /** The away deadline is re-checked in the service scope; a home network returning (no deadline) cancels it. */
    private fun scheduleRecheck(app: Context, awayAt: Long?, now: Long) = synchronized(this) {
        awayJob?.cancel()
        awayJob = null
        val at = awayAt ?: return@synchronized
        val scope = serviceScope ?: return@synchronized
        awayJob = scope.launch {
            delay((at - now).coerceAtLeast(0) + 500)
            scope.launch { evaluate(app) } // not a child of awayJob: the evaluation cancels / replaces awayJob
        }
    }

    /**
     * A request to a paired PC just succeeded over the home-network transport: the Wi-Fi network it went over is
     * home (once per network per process; never over Ethernet; never one the user removed).
     */
    fun onLanSuccess(context: Context) {
        val app = context.applicationContext
        io.launch {
            val (net, label) = NetworkCollector.lanNetwork(app) ?: return@launch
            if (label != "Wi-Fi") return@launch
            val cm = app.getSystemService(ConnectivityManager::class.java) ?: return@launch
            val print = printOf(cm, net) ?: return@launch
            if (print.key == lastLearnt) return@launch
            lastLearnt = print.key
            if (add(app, print, auto = true)) Log.i(TAG, "home Wi-Fi learnt: ${print.key}")
        }
    }

    /** "This Wi-Fi is home": false when not on Wi-Fi or the list is full of manual entries. */
    suspend fun addCurrent(context: Context): Boolean {
        val app = context.applicationContext
        val print = currentWifi(app).firstOrNull()?.second ?: return false
        return add(app, print, auto = false)
    }

    suspend fun remove(context: Context, key: String) {
        val app = context.applicationContext
        OrbitSettings.get(app).editHomeWifi { Rules.removeHomeWifi(it, key) }
        evaluate(app)
    }

    /** The fingerprint of the Wi-Fi network the phone is on now, null off Wi-Fi (Settings enables its button). */
    fun currentPrint(context: Context): WifiPrint? = currentWifi(context.applicationContext).firstOrNull()?.second

    private suspend fun add(app: Context, print: WifiPrint, auto: Boolean): Boolean {
        val settings = OrbitSettings.get(app)
        val entry = HomeWifi(print, label(app, settings.snapshot(), print), auto, System.currentTimeMillis())
        var added = false
        settings.editHomeWifi { cur -> Rules.addHomeWifi(cur, entry)?.also { added = true } }
        if (added) evaluate(app)
        return added
    }

    /** The SSID only when it is readable already ("Show Wi-Fi name" on + location granted), else "Wi-Fi <prefix>". */
    @Suppress("DEPRECATION")
    private fun label(app: Context, s: SettingsData, print: WifiPrint): String {
        val canRead = s.showSsid && (granted(app, Manifest.permission.ACCESS_FINE_LOCATION) || granted(app, Manifest.permission.ACCESS_COARSE_LOCATION))
        val ssid = if (!canRead) null else runCatching { app.getSystemService(WifiManager::class.java)?.connectionInfo?.ssid }.getOrNull()
            ?.removeSurrounding("\"")?.trim()?.takeIf { it.isNotEmpty() && it != "<unknown ssid>" }
        return ssid ?: "Wi-Fi ${print.prefix}"
    }

    /** Connected (non-VPN) Wi-Fi networks with a fingerprint. */
    private fun currentWifi(app: Context): List<Pair<Network, WifiPrint>> {
        val cm = app.getSystemService(ConnectivityManager::class.java) ?: return emptyList()
        @Suppress("DEPRECATION")
        val nets = runCatching { cm.allNetworks.toList() }.getOrDefault(emptyList())
        return nets.mapNotNull { n ->
            val c = runCatching { cm.getNetworkCapabilities(n) }.getOrNull() ?: return@mapNotNull null
            if (!c.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || c.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) return@mapNotNull null
            printOf(cm, n)?.let { n to it }
        }
    }

    /** IPv4 address/prefix + IPv4 default gateway + DHCP server (API 30+) of [net]; no permission needed. */
    private fun printOf(cm: ConnectivityManager, net: Network): WifiPrint? {
        val lp = runCatching { cm.getLinkProperties(net) }.getOrNull() ?: return null
        val la = lp.linkAddresses.firstOrNull { it.address is Inet4Address && !it.address.isLoopbackAddress } ?: return null
        val gw = lp.routes.firstOrNull { it.isDefaultRoute && it.gateway is Inet4Address && it.gateway?.isAnyLocalAddress == false }
            ?.gateway?.hostAddress
        val dhcp = if (Build.VERSION.SDK_INT >= 30) lp.dhcpServerAddress?.hostAddress else null
        return WifiPrint.of(la.address.hostAddress, la.prefixLength, gw, dhcp)
    }
}
