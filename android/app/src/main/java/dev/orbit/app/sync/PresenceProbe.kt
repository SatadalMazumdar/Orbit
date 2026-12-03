// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.sync

import android.content.Context
import android.os.PowerManager
import dev.orbit.app.data.OrbitRepository
import dev.orbit.shared.PresenceBt
import dev.orbit.shared.PresenceProbeBody
import dev.orbit.shared.PresenceReport
import dev.orbit.shared.Bt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * Answers a paired PC's `presence_probe` (docs/PRESENCE.md): [PresenceProbeBody.samples] Wi-Fi readings one a
 * second (20 while the user calibrates with the phone next to the PC, 3 when an agent asks whether they're there),
 * the access point, and whether this phone reaches that PC over Bluetooth right now (one authenticated ping).
 */
object PresenceProbe {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private const val MAX_SAMPLES = 30
    private const val BT_TIMEOUT = 6000

    /**
     * Whether the PC at [addr] answers an RFCOMM connect on Orbit's service right now (it serves one whenever its
     * Bluetooth is on): a yes/no "within Bluetooth range", with the reason when it isn't yes. Null when it can't be
     * checked (no address, not bonded, no permission, radio off). Tries the authenticated socket, then the insecure
     * one (some stacks fail the secure SDP lookup against a Windows server). Sockets close at once; nothing is sent.
     */
    @android.annotation.SuppressLint("MissingPermission")
    private suspend fun btReach(app: Context, addr: String?): Pair<Boolean?, String?> {
        val permission = BluetoothCollector.hasPermission(app)
        val adapter = app.getSystemService(android.bluetooth.BluetoothManager::class.java)?.adapter
        val radio = adapter?.let { runCatching { it.isEnabled }.getOrDefault(false) }
        val bondedDevices = if (permission && radio == true) runCatching { adapter!!.bondedDevices.orEmpty().toList() }.getOrNull() else null
        PresenceBt.precheck(addr, permission, radio, bondedDevices?.map { it.address })?.let { return Pair<Boolean?, String?>(null, it) }
        val mac = Bt.normalizeMac(addr!!)
        val pc = bondedDevices!!.first { Bt.normalizeMac(it.address) == mac }
        runCatching { adapter!!.cancelDiscovery() } // a running scan stalls connects; needs BLUETOOTH_SCAN on 12+
        val uuid = java.util.UUID.fromString(Bt.SERVICE_UUID)
        val attempts = ArrayList<Pair<String, String?>>()
        for (kind in listOf("secure", "insecure")) {
            val err = tryConnect {
                if (kind == "secure") pc.createRfcommSocketToServiceRecord(uuid) else pc.createInsecureRfcommSocketToServiceRecord(uuid)
            }
            attempts += kind to err
            if (err == null) break
        }
        return PresenceBt.verdict(attempts)
    }

    /** One RFCOMM connect within [BT_TIMEOUT]: null on success, else the error. */
    private suspend fun tryConnect(open: () -> android.bluetooth.BluetoothSocket): String? {
        val sock = try { open() } catch (e: Exception) { return "socket: ${e.message ?: e.javaClass.simpleName}" }
        // connect() blocks (up to ~12 s out of range) and ignores interrupts: closing the socket ends it.
        return kotlinx.coroutines.coroutineScope {
            var timedOut = false
            val stop = launch { delay(BT_TIMEOUT.toLong()); timedOut = true; runCatching { sock.close() } }
            val err = kotlinx.coroutines.withContext(Dispatchers.IO) {
                try { sock.connect(); null } catch (e: Exception) { e.message ?: e.javaClass.simpleName }
            }
            stop.cancel()
            runCatching { sock.close() }
            if (err != null && timedOut) "no answer in ${BT_TIMEOUT / 1000} s" else err
        }
    }

    fun answer(context: Context, pcId: String, b: PresenceProbeBody) {
        val app = context.applicationContext
        if (b.id.isBlank()) return
        scope.launch {
            val repo = OrbitRepository.get(app)
            val bt = async { btReach(app, repo.settings.snapshot().agent(pcId)?.links?.btAddr) }
            val dbm = ArrayList<Int>()
            repeat(b.samples.coerceIn(1, MAX_SAMPLES)) { i ->
                if (i > 0) delay(1000)
                NetworkCollector.wifiDbm(app)?.let { dbm += it }
            }
            val (reach, why) = bt.await()
            if (reach != true) android.util.Log.i("OrbitPresence", "bluetooth to $pcId: ${reach ?: "not checked"} ($why)")
            val report = PresenceReport(
                id = b.id, dbm = dbm, ap = NetworkCollector.bssid(app), bt = reach, btWhy = why?.take(200),
                screen = app.getSystemService(PowerManager::class.java)?.isInteractive == true,
            )
            runCatching { repo.callAgentById(pcId, 15_000) { presenceReport(report) } }
        }
    }
}
