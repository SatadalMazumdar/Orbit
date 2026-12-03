// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.Inet4Address
import java.net.InetAddress
import java.net.NetworkInterface

/** Wake-on-LAN (PROTOCOL 4.2). */
object Wol {
    val PORTS = intArrayOf(9, 7)
    const val LIMITED_BROADCAST = "255.255.255.255"

    /** "AA:BB:CC:DD:EE:FF" from any of AA:BB.., aa-bb-.., aabb.ccdd.eeff, AABBCCDDEEFF; null if invalid. */
    fun normalizeMac(mac: String): String? {
        val hex = mac.filter { it.isLetterOrDigit() }.uppercase()
        if (hex.length != 12 || !hex.all { it in '0'..'9' || it in 'A'..'F' }) return null
        return hex.chunked(2).joinToString(":")
    }

    /** 6 × 0xFF followed by the MAC 16 times (102 bytes). Throws [IllegalArgumentException] for an invalid MAC. */
    fun magicPacket(mac: String): ByteArray {
        val norm = requireNotNull(normalizeMac(mac)) { "invalid MAC: $mac" }
        val m = norm.split(':').map { it.toInt(16).toByte() }.toByteArray()
        return ByteArray(6) { 0xFF.toByte() } + ByteArray(16 * 6) { m[it % 6] }
    }

    /** Directed broadcasts of every up, non-loopback IPv4 interface of this machine. */
    fun interfaceBroadcasts(): List<String> = runCatching {
        NetworkInterface.getNetworkInterfaces()?.toList().orEmpty()
            .filter { runCatching { it.isUp && !it.isLoopback }.getOrDefault(false) }
            .flatMap { it.interfaceAddresses.orEmpty() }
            .filter { it.address is Inet4Address }
            .mapNotNull { it.broadcast?.hostAddress }
    }.getOrDefault(emptyList())

    /** [broadcast] (if any), 255.255.255.255 and [interfaceBroadcasts], deduplicated. */
    fun targets(broadcast: String? = null): List<String> =
        (listOfNotNull(broadcast?.trim()?.takeIf { it.isNotEmpty() }) + LIMITED_BROADCAST + interfaceBroadcasts()).distinct()

    /**
     * Sends the magic packet to ports 9 and 7 of every [targets] address. Returns the addresses that at least one
     * packet was sent to (empty = nothing could be sent). [prepare] may bind the socket (e.g. Network.bindSocket).
     */
    suspend fun send(mac: String, broadcast: String? = null, prepare: (DatagramSocket) -> Unit = {}): List<String> =
        withContext(Dispatchers.IO) {
            val packet = magicPacket(mac)
            val sent = mutableListOf<String>()
            runCatching {
                DatagramSocket().use { socket ->
                    socket.broadcast = true
                    runCatching { prepare(socket) }
                    for (t in targets(broadcast)) {
                        val addr = runCatching { InetAddress.getByName(t) }.getOrNull() ?: continue
                        var ok = false
                        for (port in PORTS) {
                            ok = runCatching { socket.send(DatagramPacket(packet, packet.size, addr, port)) }.isSuccess || ok
                        }
                        if (ok) sent += t
                    }
                }
            }
            sent
        }
}
