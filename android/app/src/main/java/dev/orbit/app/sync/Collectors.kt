// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.sync

import android.Manifest
import android.annotation.SuppressLint
import android.bluetooth.BluetoothAdapter
import android.bluetooth.BluetoothDevice
import android.bluetooth.BluetoothManager
import android.bluetooth.BluetoothProfile
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.wifi.WifiManager
import android.os.BatteryManager
import android.os.Build
import androidx.core.content.ContextCompat
import dev.orbit.app.tags.OwnTags
import dev.orbit.shared.Accessory
import dev.orbit.shared.Battery
import dev.orbit.shared.DEFAULT_PORT
import dev.orbit.shared.Kinds
import dev.orbit.shared.NetInfo
import dev.orbit.shared.Tailnet
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import java.net.ConnectException
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Socket

/** Own battery from the sticky ACTION_BATTERY_CHANGED broadcast. */
object BatteryCollector {
    fun read(context: Context): Battery? {
        val i: Intent = context.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED)) ?: return null
        val level = i.getIntExtra(BatteryManager.EXTRA_LEVEL, -1)
        val scale = i.getIntExtra(BatteryManager.EXTRA_SCALE, 100)
        if (level < 0 || scale <= 0) return null
        val status = i.getIntExtra(BatteryManager.EXTRA_STATUS, -1)
        return Battery(
            level = (level * 100 / scale).coerceIn(0, 100),
            charging = status == BatteryManager.BATTERY_STATUS_CHARGING,
            plugged = i.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0) != 0,
        )
    }
}

/**
 * Own network. With Tailscale on, the active network is the VPN: the real transport is taken from the VPN's
 * underlying transports or, failing that, from the other networks.
 */
object NetworkCollector {
    fun read(context: Context, showSsid: Boolean): NetInfo {
        val cm = context.getSystemService(ConnectivityManager::class.java)
        val active = runCatching { cm?.activeNetwork }.getOrNull()
        val caps = active?.let { runCatching { cm?.getNetworkCapabilities(it) }.getOrNull() }
        val tsIp = tailscaleIp(context)
        if (cm == null || caps == null) return NetInfo(type = "none", tailscaleIp = tsIp)

        var type = transportOf(caps)
        var real: Network? = active.takeIf { !caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN) }
        if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) {
            @Suppress("DEPRECATION")
            val underlying = runCatching { cm.allNetworks.toList() }.getOrDefault(emptyList()).mapNotNull { n ->
                val c = runCatching { cm.getNetworkCapabilities(n) }.getOrNull() ?: return@mapNotNull null
                if (c.hasTransport(NetworkCapabilities.TRANSPORT_VPN) ||
                    !c.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) null else n to transportOf(c)
            }.minByOrNull { RANK.indexOf(it.second).let { r -> if (r < 0) RANK.size else r } }
            if (underlying != null) {
                real = underlying.first; type = underlying.second
            } else if (type == "unknown") type = "vpn"
        }

        val realCaps = real?.let { runCatching { cm.getNetworkCapabilities(it) }.getOrNull() }
        val lanIp = real?.let { n ->
            runCatching { cm.getLinkProperties(n)?.linkAddresses }.getOrNull()
                ?.map { it.address }?.firstOrNull { it is Inet4Address && !it.isLoopbackAddress }?.hostAddress
        }
        val wifi = if (type == "wifi") context.applicationContext.getSystemService(WifiManager::class.java) else null
        val signal = if (type == "wifi") wifiSignal(wifi, realCaps) else null
        val ssid = if (type == "wifi" && showSsid && hasLocation(context)) ssid(wifi) else null
        return NetInfo(type = type, ssid = ssid, signal = signal, lanIp = lanIp, tailscaleIp = tsIp)
    }

    /**
     * The Tailscale VPN network (PROTOCOL 19.3): a network with the VPN transport whose own addresses include a
     * tailnet one ([Tailnet.vpnNetwork]). A 100.64/10 address on Wi-Fi or cellular (carrier CGNAT, a hostile
     * hotspot) never counts. Null: Tailscale is off (or Orbit is excluded from it) on this phone.
     */
    fun tailnetNetwork(context: Context): Tailnet.NetView<Network>? {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return null
        @Suppress("DEPRECATION")
        val nets = runCatching { cm.allNetworks.toList() }.getOrDefault(emptyList())
        return Tailnet.vpnNetwork(nets.mapNotNull { n ->
            val c = runCatching { cm.getNetworkCapabilities(n) }.getOrNull() ?: return@mapNotNull null
            if (!c.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) return@mapNotNull null
            val addrs = runCatching { cm.getLinkProperties(n)?.linkAddresses }.getOrNull().orEmpty().map { it.address }
            Tailnet.NetView(n, vpn = true, addresses = addrs)
        })
    }

    /** This phone's Tailscale IPv4, only from the Tailscale VPN network ([tailnetNetwork]). */
    fun tailscaleIp(context: Context): String? = Tailnet.ownIpv4(tailnetNetwork(context))

    /** The non-VPN Wi-Fi/Ethernet network and its label ("Wi-Fi"/"Ethernet"), for sending WoL around the VPN. */
    fun lanNetwork(context: Context): Pair<Network, String>? {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return null
        @Suppress("DEPRECATION")
        val nets = runCatching { cm.allNetworks.toList() }.getOrDefault(emptyList())
        return nets.firstNotNullOfOrNull { n ->
            val c = runCatching { cm.getNetworkCapabilities(n) }.getOrNull()
            when {
                c == null || c.hasTransport(NetworkCapabilities.TRANSPORT_VPN) -> null
                c.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> n to "Wi-Fi"
                c.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> n to "Ethernet"
                else -> null
            }
        }
    }

    private val RANK = listOf("wifi", "ethernet", "cellular")

    private fun transportOf(c: NetworkCapabilities): String = when {
        c.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
        c.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
        c.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
        c.hasTransport(NetworkCapabilities.TRANSPORT_VPN) -> "unknown" // resolved by the caller
        else -> "unknown"
    }

    private fun wifiSignal(wifi: WifiManager?, caps: NetworkCapabilities?): Int? =
        wifiRssi(wifi, caps)?.let { ((it + 100) * 2).coerceIn(0, 100) }

    @Suppress("DEPRECATION")
    private fun wifiRssi(wifi: WifiManager?, caps: NetworkCapabilities?): Int? =
        (if (Build.VERSION.SDK_INT >= 29) caps?.signalStrength else null)?.takeIf { it != Int.MIN_VALUE }
            ?: runCatching { wifi?.connectionInfo?.rssi }.getOrNull()?.takeIf { it in -126..0 }

    /**
     * This phone's Wi-Fi signal in dBm, null off Wi-Fi (the VPN is looked through). Sent with every inbox poll so the
     * home PC can tell whether the user is at their desk (docs/PRESENCE.md).
     */
    fun wifiDbm(context: Context): Int? {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return null
        @Suppress("DEPRECATION")
        val caps = runCatching { cm.allNetworks.toList() }.getOrDefault(emptyList())
            .mapNotNull { runCatching { cm.getNetworkCapabilities(it) }.getOrNull() }
            .firstOrNull { it.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) && !it.hasTransport(NetworkCapabilities.TRANSPORT_VPN) }
            ?: return null
        return wifiRssi(context.applicationContext.getSystemService(WifiManager::class.java), caps)
    }

    @Suppress("DEPRECATION")
    private fun ssid(wifi: WifiManager?): String? =
        runCatching { wifi?.connectionInfo?.ssid }.getOrNull()
            ?.removeSurrounding("\"")?.trim()
            ?.takeIf { it.isNotEmpty() && it != "<unknown ssid>" }

    /** Name of the connected Wi-Fi (needs location), null off Wi-Fi or when Android hides it. */
    fun ssid(context: Context): String? =
        if (!hasLocation(context)) null else ssid(context.applicationContext.getSystemService(WifiManager::class.java))

    /** BSSID of the connected Wi-Fi access point (needs location), null off Wi-Fi or when Android hides it. */
    @Suppress("DEPRECATION")
    fun bssid(context: Context): String? {
        if (!hasLocation(context)) return null
        val wifi = context.applicationContext.getSystemService(WifiManager::class.java) ?: return null
        return runCatching { wifi.connectionInfo?.bssid }.getOrNull()
            ?.takeIf { it.isNotBlank() && it != "02:00:00:00:00:00" && it != "00:00:00:00:00:00" }
    }

    private fun hasLocation(context: Context) =
        granted(context, Manifest.permission.ACCESS_FINE_LOCATION) || granted(context, Manifest.permission.ACCESS_COARSE_LOCATION)
}

internal fun granted(context: Context, permission: String) =
    ContextCompat.checkSelfPermission(context, permission) == PackageManager.PERMISSION_GRANTED

/**
 * Bluetooth accessories of this phone. Needs BLUETOOTH_CONNECT on Android 12+ — without it everything returns
 * empty. Connection state and battery come from hidden BluetoothDevice methods (reflection), with a fallback to
 * profile proxies for the connection state.
 */
object BluetoothCollector {
    fun hasPermission(context: Context): Boolean =
        Build.VERSION.SDK_INT < 31 || granted(context, Manifest.permission.BLUETOOTH_CONNECT)

    /** Every bonded device as an Accessory (for the "Bluetooth device" chooser). */
    @SuppressLint("MissingPermission") // callers checked BLUETOOTH_CONNECT; bluetoothClass is wrapped in runCatching
    suspend fun bonded(context: Context): List<Accessory> {
        val adapter = adapter(context) ?: return emptyList()
        val devices = bondedDevices(adapter)
        if (devices.isEmpty()) return emptyList()
        val reflected = devices.map { isConnectedReflect(it) }
        val proxyConnected = if (reflected.any { it == null }) profileConnected(context, adapter) else emptySet()
        return devices.mapIndexed { i, d ->
            val connected = reflected[i] ?: (d.address.orEmpty().uppercase() in proxyConnected)
            Accessory(
                id = idOf(d),
                name = nameOf(d),
                kind = Kinds.fromBluetooth(nameOf(d), runCatching { d.bluetoothClass?.deviceClass }.getOrNull()),
                battery = if (connected) batteryOf(d) else null,
                connected = connected,
            )
        }.sortedWith(compareBy({ !it.connected }, { it.name.lowercase() }))
    }

    /**
     * [shown] non-empty → those bonded devices; empty → every connected device that reports battery. Plus this
     * phone's tags (PHONE-LINK 5), always, which replace a bonded copy of the same id.
     */
    suspend fun accessories(context: Context, shown: Set<String>): List<Accessory> {
        val all = bonded(context)
        val picked = if (shown.isNotEmpty()) all.filter { it.id in shown } else all.filter { it.connected && it.battery != null }
        val tags = OwnTags.accessories(context)
        val tagIds = tags.mapTo(HashSet()) { it.id }
        return picked.filterNot { it.id in tagIds } + tags
    }

    /** Accessory kind of [d] (name hints, then Class of Device). */
    @SuppressLint("MissingPermission")
    fun kindOf(d: BluetoothDevice): String = Kinds.fromBluetooth(nameOf(d), runCatching { d.bluetoothClass?.deviceClass }.getOrNull())

    fun idOf(d: BluetoothDevice) = "bt:" + d.address.orEmpty().filter { it.isLetterOrDigit() }.uppercase()

    private fun adapter(context: Context): BluetoothAdapter? {
        if (!hasPermission(context)) return null
        val a = context.getSystemService(BluetoothManager::class.java)?.adapter ?: return null
        return a.takeIf { runCatching { it.isEnabled }.getOrDefault(false) }
    }

    @SuppressLint("MissingPermission")
    private fun bondedDevices(a: BluetoothAdapter): List<BluetoothDevice> =
        runCatching { a.bondedDevices?.toList() }.getOrNull().orEmpty()

    @SuppressLint("MissingPermission")
    fun nameOf(d: BluetoothDevice): String = runCatching {
        (if (Build.VERSION.SDK_INT >= 30) d.alias else null) ?: d.name
    }.getOrNull()?.takeIf { it.isNotBlank() } ?: d.address.orEmpty()

    private fun isConnectedReflect(d: BluetoothDevice): Boolean? = runCatching {
        BluetoothDevice::class.java.getMethod("isConnected").invoke(d) as Boolean
    }.getOrNull()

    /** -1 (unknown) / -100 (Bluetooth off) → null. */
    private fun batteryOf(d: BluetoothDevice): Battery? = runCatching {
        (BluetoothDevice::class.java.getMethod("getBatteryLevel").invoke(d) as Int)
    }.getOrNull()?.takeIf { it in 0..100 }?.let { Battery(level = it) }

    /** MACs connected on any audio/input/LE profile, via profile proxies (each bounded by a timeout). */
    @SuppressLint("MissingPermission")
    private suspend fun profileConnected(context: Context, a: BluetoothAdapter): Set<String> = coroutineScope {
        val profiles = buildList {
            add(BluetoothProfile.HEADSET); add(BluetoothProfile.A2DP); add(4 /* HID_HOST */)
            if (Build.VERSION.SDK_INT >= 33) add(22 /* LE_AUDIO */)
        }
        val gatt = runCatching {
            context.getSystemService(BluetoothManager::class.java)?.getConnectedDevices(BluetoothProfile.GATT)
        }.getOrNull().orEmpty().mapNotNull { it.address?.uppercase() }
        profiles.map { p ->
            async {
                val proxy = CompletableDeferred<BluetoothProfile?>()
                val listener = object : BluetoothProfile.ServiceListener {
                    override fun onServiceConnected(profile: Int, bp: BluetoothProfile) {
                        if (!proxy.complete(bp)) runCatching { a.closeProfileProxy(profile, bp) } // arrived after timeout
                    }
                    override fun onServiceDisconnected(profile: Int) { proxy.complete(null) }
                }
                if (!runCatching { a.getProfileProxy(context, listener, p) }.getOrDefault(false)) return@async emptyList()
                val px = withTimeoutOrNull(1500) { proxy.await() }
                if (px == null) { proxy.complete(null); return@async emptyList() }
                val macs = runCatching { px.connectedDevices }.getOrNull().orEmpty().mapNotNull { it.address?.uppercase() }
                runCatching { a.closeProfileProxy(p, px) }
                macs
            }
        }.awaitAll().flatten().toSet() + gatt
    }
}

/** Reachability of a user-added device, like the agent's manual rule: TCP 17800/445/3389/22/80, 1 s each, in
 *  parallel; a refused connection counts as online (the host answered). */
object TcpProbe {
    private val PORTS = intArrayOf(DEFAULT_PORT, 445, 3389, 22, 80)

    suspend fun reachable(host: String, timeoutMs: Int = 1000): Boolean = withContext(Dispatchers.IO) {
        val addr = runCatching { InetAddress.getByName(host.trim()) }.getOrNull() ?: return@withContext false
        coroutineScope {
            PORTS.map { port ->
                async {
                    try {
                        Socket().use { it.connect(InetSocketAddress(addr, port), timeoutMs) }
                        true
                    } catch (e: ConnectException) {
                        e.message.orEmpty().contains("refused", ignoreCase = true)
                    } catch (_: Exception) {
                        false
                    }
                }
            }.awaitAll().any { it }
        }
    }
}
