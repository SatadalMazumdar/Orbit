// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.net.Inet4Address
import java.net.Inet6Address
import java.net.InetAddress
import java.net.URLDecoder

/**
 * One-time pairing code (PROTOCOL 19.2): 8 chars of Crockford base32, shown on the PC dashboard. Input is
 * forgiving (case, spaces, dashes, I/L → 1, O → 0).
 */
object PairCode {
    const val LENGTH = 8
    private const val ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

    fun normalize(code: String): String = code.filterNot { it == '-' || it.isWhitespace() }.uppercase()
        .map { when (it) { 'I', 'L' -> '1'; 'O' -> '0'; else -> it } }.joinToString("")

    fun isValid(code: String): Boolean = normalize(code).let { c -> c.length == LENGTH && c.all { it in ALPHABET } }
}

/**
 * Decoded `orbit://pair?v=2|3&id&name&host&port&code[&lan&lport&pin][&bt]` (PROTOCOL 19.2, 20.3). [code] is
 * normalized. [host] is empty when the PC has no Tailscale: pairing then goes to [lanIps] over HTTPS checked
 * against [pin].
 */
data class PairInfo(
    val id: String,
    val name: String,
    val host: String,
    val port: Int,
    val code: String,
    val lanIps: List<String> = emptyList(),
    val lanPort: Int = Lan.DEFAULT_PORT,
    val pin: String? = null,
    val btAddr: String? = null,
) {
    /** Pairing goes over the home network (no Tailscale address in the QR). */
    val overLan: Boolean get() = host.isEmpty()
    /** Shown in the confirm dialog. */
    val address: String get() = host.ifEmpty { lanIps.firstOrNull().orEmpty() }
}

object PairUri {
    /**
     * Parses a v2/v3 pairing URI; null when it is not one, the code is malformed or [PairInfo.host] is a literal
     * IP outside the tailnet ranges. A host name is returned as is: [Tailnet.resolve] checks it before every
     * connect. v3: `lan` keeps private IP literals only, and only with a valid `pin`; an empty host needs both.
     */
    fun parse(uri: String): PairInfo? {
        val s = uri.trim()
        if (s.length > 2048) return null
        val prefix = "orbit://pair"
        if (!s.startsWith(prefix, ignoreCase = true)) return null
        val rest = s.substring(prefix.length).removePrefix("/")
        if (rest.isNotEmpty() && !rest.startsWith("?")) return null
        val q = rest.removePrefix("?").substringBefore('#').split('&').filter { it.isNotEmpty() }.associate {
            val k = it.substringBefore('=')
            val v = if ('=' in it) it.substringAfter('=') else ""
            dec(k) to dec(v)
        }
        val v3 = q["v"] == "3"
        if (q["v"] != "2" && !v3) return null
        val pin = q["pin"]?.trim()?.takeIf { v3 && Pin.isValid(it) }
        val lan = if (pin == null) emptyList() else Lan.privateIps(q["lan"].orEmpty().split(','))
        val lanPort = q["lport"]?.toIntOrNull()?.takeIf { it in 1..65535 } ?: Lan.DEFAULT_PORT
        val bt = q["bt"]?.takeIf { v3 }?.let(Bt::normalizeMac)
        val host = q["host"]?.trim()?.removeSuffix(".").orEmpty()
        if (host.isEmpty()) {
            if (lan.isEmpty()) return null
        } else if (!Tailnet.isAcceptableHost(host)) return null
        val code = PairCode.normalize(q["code"].orEmpty())
        if (!PairCode.isValid(code)) return null
        val id = q["id"]?.trim()?.takeIf { it.isNotEmpty() && it.length <= 64 } ?: return null
        val port = q["port"]?.toIntOrNull()?.takeIf { it in 1..65535 } ?: DEFAULT_PORT
        val name = q["name"]?.trim()?.filterNot { it.isISOControl() }?.take(64)?.takeIf { it.isNotEmpty() } ?: id
        return PairInfo(
            id = id, name = name, host = host, port = port, code = code,
            lanIps = lan, lanPort = lanPort, pin = pin, btAddr = bt,
        )
    }

    private fun dec(s: String): String = runCatching { URLDecoder.decode(s, "UTF-8") }.getOrDefault(s)
}

/**
 * Tailscale address ranges (PROTOCOL 2/19): 100.64.0.0/10 and fd7a:115c:a1e0::/48. Agents are only ever contacted
 * at addresses inside them; a MagicDNS name counts only while every address it resolves to is inside.
 */
object Tailnet {
    fun isTailscaleIpv4(ip: String): Boolean {
        val p = ip.split('.')
        if (p.size != 4 || p.any { it.isEmpty() || it.length > 3 || !it.all(Char::isDigit) }) return false
        val n = p.map { it.toInt() }
        return n.all { it in 0..255 } && n[0] == 100 && n[1] in 64..127
    }

    fun isTailscaleIpv6(ip: String): Boolean =
        ':' in ip && runCatching { isTailnet(InetAddress.getByName(ip.removeSurrounding("[", "]"))) }.getOrDefault(false)

    /** [a] is inside 100.64.0.0/10 or fd7a:115c:a1e0::/48. */
    fun isTailnet(a: InetAddress): Boolean {
        val b = a.address
        return when (a) {
            is Inet4Address -> (b[0].toInt() and 0xFF) == 100 && (b[1].toInt() and 0xC0) == 64
            is Inet6Address -> b.size == 16 && (b[0].toInt() and 0xFF) == 0xfd && (b[1].toInt() and 0xFF) == 0x7a &&
                (b[2].toInt() and 0xFF) == 0x11 && (b[3].toInt() and 0xFF) == 0x5c &&
                (b[4].toInt() and 0xFF) == 0xa1 && (b[5].toInt() and 0xFF) == 0xe0
            else -> false
        }
    }

    /** Looks like an IP literal (no DNS needed). */
    fun isIpLiteral(host: String): Boolean {
        val h = host.removeSurrounding("[", "]")
        return ':' in h || h.split('.').let { p -> p.size == 4 && p.all { s -> s.isNotEmpty() && s.all(Char::isDigit) } }
    }

    /** A Tailscale IP literal, or a DNS name (checked by [resolve] at connect time). */
    fun isAcceptableHost(host: String): Boolean {
        val h = host.trim().removeSuffix(".")
        if (h.isEmpty() || h.length > 253) return false
        if (isIpLiteral(h)) return isTailscaleIpv4(h) || isTailscaleIpv6(h)
        return h.all { it.isLetterOrDigit() && it.code < 128 || it == '-' || it == '.' }
    }

    /**
     * Resolves [host] and returns its addresses when every one passes [allow] (default: inside the tailnet), else
     * null. Call right before each connect and connect to the returned literal (no second lookup).
     */
    fun resolve(
        host: String, allow: (InetAddress) -> Boolean = ::isTailnet,
        lookup: (String) -> Array<InetAddress> = InetAddress::getAllByName,
    ): List<InetAddress>? {
        val h = host.trim().removeSuffix(".").removeSurrounding("[", "]")
        if (h.isEmpty() || '%' in h) return null
        val all = runCatching { lookup(h).toList() }.getOrNull() ?: return null
        return all.takeIf { it.isNotEmpty() && it.all(allow) }
    }

    /**
     * One of the phone's networks: [vpn] = it has the VPN transport, [addresses] = its own (LinkProperties)
     * addresses. A tailnet address on a non-VPN network (carrier CGNAT also uses 100.64/10) does not count.
     */
    class NetView<N>(val net: N, val vpn: Boolean, val addresses: List<InetAddress>)

    /**
     * The Tailscale network among [nets] (PROTOCOL 19.3): a VPN network that holds a 100.64.0.0/10 or
     * fd7a:115c:a1e0::/48 address of its own; null when there is none (Tailscale off on the phone). Requests with
     * a token go out bound to it, never over whatever network happens to be the default.
     */
    fun <N> vpnNetwork(nets: List<NetView<N>>): NetView<N>? = nets.firstOrNull { n -> n.vpn && n.addresses.any(::isTailnet) }

    /** This phone's own Tailscale IPv4 on [n] (shown in settings and reported), or null. */
    fun ownIpv4(n: NetView<*>?): String? =
        n?.addresses?.firstOrNull { it is Inet4Address && isTailnet(it) }?.hostAddress
}
