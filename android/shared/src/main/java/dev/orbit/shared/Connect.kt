// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable
import java.io.IOException
import java.net.Inet4Address
import java.net.Inet6Address
import java.net.InetAddress
import java.net.Socket
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.Base64
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLException
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory
import javax.net.ssl.X509TrustManager

// PROTOCOL 20: the phone reaches a PC over Tailscale, the home network (HTTPS, pinned key) or Bluetooth RFCOMM.

/** How a request reached an agent. [label] is shown on the device card ("Home network", "Bluetooth"). */
enum class Transport(val label: String) {
    TAILSCALE("Tailscale"),
    LAN("Home network"),
    BLUETOOTH("Bluetooth"),
}

/** Timing of the transport steps (PROTOCOL 20.4); pure, so the rules are tested. */
object Steps {
    /** Connect timeout of a step that has another step behind it. */
    const val STEP_MS = 1500

    /** A Tailscale step cut short by [STEP_MS] gets one full-length try at most this often per PC. */
    const val SECOND_CHANCE_EVERY_MS = 60_000L

    /**
     * Connect timeout of the Tailscale step: [STEP_MS] only while a later step could answer right now ([lanNow]: the
     * home network is set up and the phone is on Wi-Fi/Ethernet; [btNow]: Bluetooth is set up and usable). With
     * neither (mobile data, away from the PC) it is null = the request's own timeout: nothing else can answer, and a
     * tunnel that just woke up (relayed, weak signal) often needs longer than [STEP_MS] for its first connection.
     */
    fun tailscaleMs(lanNow: Boolean, btNow: Boolean): Int? = if (lanNow || btNow) STEP_MS else null

    /**
     * Every step failed and Tailscale was the one cut short ([tailscaleCutShort]: its connect timed out at [STEP_MS],
     * not refused, not off): try it once more with the full timeout, unless that was done for this PC less than
     * [SECOND_CHANCE_EVERY_MS] ago ([lastAt], elapsed ms; null = never). A PC that is simply off costs the extra wait
     * once a minute, not on every refresh.
     */
    fun secondChance(tailscaleCutShort: Boolean, lastAt: Long?, now: Long): Boolean =
        tailscaleCutShort && (lastAt == null || now - lastAt >= SECOND_CHANCE_EVERY_MS)

    /**
     * The failure to show when no transport reached the PC: what Tailscale said when it was tried and is on
     * ([tailscale]), else the last step's. "PC not found on this network" from the home-network step says nothing
     * to someone who is not at home.
     */
    fun shown(tailscale: ApiResult.Err?, last: ApiResult.Err): ApiResult.Err = when {
        tailscale == null || tailscale.message == TAILSCALE_OFF -> last
        tailscale.message == OrbitApi.TIMED_OUT -> tailscale.copy(message = NO_ANSWER)
        else -> tailscale
    }

    const val TAILSCALE_OFF = "Tailscale is off on this phone"
    /** Tailscale is on, the PC did not answer in time (off, asleep, or the tunnel is not passing traffic). */
    const val NO_ANSWER = "No answer over Tailscale"
}

/** `Status.connect` (PROTOCOL 20.3); a transport is omitted while it is off on the PC. */
@Serializable
data class ConnectInfo(val lan: LanConnect? = null, val bt: BtConnect? = null)

@Serializable
data class LanConnect(val on: Boolean = false, val port: Int? = null, val ips: List<String> = emptyList(), val pin: String? = null)

/**
 * `Status.connect.bt`. v2.7 agents send it whenever the PC has a radio or Bluetooth is enabled in Orbit: [on] = the
 * RFCOMM listener runs at [addr]; [state] = "on" | "off" (turned off in Orbit) | "radio_off" (the PC's radio is
 * off; [addr] = last known) | "no_radio" | "error" (listener failed, retrying). Older agents omit it while off.
 */
@Serializable
data class BtConnect(val on: Boolean = false, val addr: String? = null, val state: String? = null)

/**
 * What this phone knows about reaching one paired agent off the tailnet (stored with the agent). [pin] = the
 * agent's TLS key pin; [btAddr] = the PC's Bluetooth address (from the QR or a trusted status only; kept while the
 * PC reports Bluetooth off, its radio may come back); [btOff] = the PC said its Bluetooth transport is not running
 * (the phone then tries RFCOMM only with a back-off); [btState] = the PC's reported `bt.state` (null: not sent).
 */
@Serializable
data class PeerLinks(
    val lanIps: List<String> = emptyList(),
    val lanPort: Int? = null,
    val pin: String? = null,
    val btAddr: String? = null,
    val btOff: Boolean = false,
    val btState: String? = null,
) {
    /** Enough to try the home network (IPs may be empty: UDP discovery finds them). */
    val lanUsable: Boolean get() = Pin.isValid(pin) && lanPort != null

    /**
     * Applies a status' `connect`. A different [pin] replaces the stored one only when [trusted] (status over
     * Tailscale, or a QR) or none is stored yet (PROTOCOL 20.3). `lan` omitted → addresses dropped, pin kept.
     * `bt` on → its address replaces the stored one (the PC's radio address can change); `bt` off → a valid address
     * given is stored, the PC's state remembered; `bt` omitted → off, the stored address kept.
     */
    fun merge(c: ConnectInfo?, trusted: Boolean): PeerLinks {
        if (c == null) return this
        val lan = c.lan?.takeIf { it.on }
        val newPin = lan?.pin?.takeIf { Pin.isValid(it) }
        val pinOk = newPin != null && (pin == null || newPin == pin || trusted)
        val bt = c.bt
        return copy(
            lanIps = lan?.ips?.let(Lan::privateIps).orEmpty(),
            lanPort = lan?.port?.takeIf { it in 1..65535 } ?: lan?.let { Lan.DEFAULT_PORT },
            pin = if (pinOk) newPin else pin,
            btAddr = bt?.addr?.let(Bt::normalizeMac) ?: btAddr,
            btOff = bt?.on != true,
            btState = bt?.let { Bt.cleanState(it.state) ?: if (it.on) Bt.STATE_ON else null },
        )
    }

    /**
     * Applies the `connect` of a status that arrived [via] a transport: only Tailscale (the VPN network) and the
     * pinned home-network channel count (PROTOCOL 20.3); over Bluetooth, or unknown, nothing changes — the PC's
     * Bluetooth address is never learnt over Bluetooth itself.
     */
    fun mergeStatus(c: ConnectInfo?, via: Transport?): PeerLinks = when (via) {
        Transport.TAILSCALE -> merge(c, trusted = true)
        Transport.LAN -> merge(c, trusted = false)
        Transport.BLUETOOTH, null -> this
    }

    /** Applies the optional v3 QR parameters (trusted: the user scanned them at the PC). */
    fun merge(p: PairInfo): PeerLinks = copy(
        lanIps = p.lanIps.ifEmpty { lanIps },
        lanPort = if (p.pin != null) p.lanPort else lanPort,
        pin = p.pin ?: pin,
        btAddr = p.btAddr ?: btAddr,
        btOff = if (p.btAddr != null) false else btOff,
        btState = if (p.btAddr != null) null else btState,
    )
}

/** TLS key pin (PROTOCOL 20.1): base64url without padding of SHA-256(certificate DER), 43 chars. */
object Pin {
    fun of(der: ByteArray): String =
        Base64.getUrlEncoder().withoutPadding().encodeToString(MessageDigest.getInstance("SHA-256").digest(der))

    fun isValid(pin: String?): Boolean =
        pin != null && pin.length == 43 && pin.all { it.code < 128 && it.isLetterOrDigit() || it == '-' || it == '_' }

    /** Constant-time compare of [der]'s pin with [pin]. */
    fun matches(der: ByteArray, pin: String): Boolean = MessageDigest.isEqual(of(der).toByteArray(), pin.toByteArray())

    /** Accepts exactly the certificate whose pin is [pin]: no CA, no dates, no client role. */
    class TrustManager(private val pin: String) : X509TrustManager {
        override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
            val leaf = chain?.firstOrNull() ?: throw CertificateException("No certificate")
            if (!matches(leaf.encoded, pin)) throw CertificateException("The PC's key does not match the paired key")
        }

        override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) =
            throw CertificateException("Client role not supported")

        override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
    }

    /** The pin is the identity: the IP/host name in the URL is not checked against the certificate. */
    val ANY_HOST: HostnameVerifier = HostnameVerifier { _, _ -> true }

    /** TLS 1.3-only sockets that trust only [pin]. Throws [SSLException] when TLS 1.3 is unavailable (Android < 10). */
    fun socketFactory(pin: String): SSLSocketFactory {
        val ctx = SSLContext.getInstance("TLS")
        ctx.init(null, arrayOf(TrustManager(pin)), null)
        if (TLS13 !in ctx.supportedSSLParameters.protocols) throw SSLException("Home network needs Android 10 or newer")
        return Tls13Only(ctx.socketFactory)
    }

    private const val TLS13 = "TLSv1.3"

    private class Tls13Only(private val d: SSLSocketFactory) : SSLSocketFactory() {
        private fun Socket.only13(): Socket = apply { (this as? SSLSocket)?.enabledProtocols = arrayOf(TLS13) }
        override fun getDefaultCipherSuites(): Array<String> = d.defaultCipherSuites
        override fun getSupportedCipherSuites(): Array<String> = d.supportedCipherSuites
        override fun createSocket(): Socket = d.createSocket().only13()
        override fun createSocket(s: Socket?, host: String?, port: Int, autoClose: Boolean): Socket =
            d.createSocket(s, host, port, autoClose).only13()
        override fun createSocket(host: String?, port: Int): Socket = d.createSocket(host, port).only13()
        override fun createSocket(host: String?, port: Int, localHost: InetAddress?, localPort: Int): Socket =
            d.createSocket(host, port, localHost, localPort).only13()
        override fun createSocket(host: InetAddress?, port: Int): Socket = d.createSocket(host, port).only13()
        override fun createSocket(address: InetAddress?, port: Int, localAddress: InetAddress?, localPort: Int): Socket =
            d.createSocket(address, port, localAddress, localPort).only13()
    }
}

/** Home-network addresses (PROTOCOL 20.1). */
object Lan {
    const val DEFAULT_PORT = 17801

    /** 10/8, 172.16/12, 192.168/16, fc00::/7, fe80::/10. */
    fun isPrivate(a: InetAddress): Boolean {
        val b = a.address.map { it.toInt() and 0xFF }
        return when (a) {
            is Inet4Address -> b[0] == 10 || b[0] == 172 && b[1] in 16..31 || b[0] == 192 && b[1] == 168
            is Inet6Address -> (b[0] and 0xFE) == 0xFC || b[0] == 0xFE && (b[1] and 0xC0) == 0x80
            else -> false
        }
    }

    /** [ip] is an IP literal (never looked up) inside [isPrivate]. */
    fun isPrivateLiteral(ip: String): Boolean {
        val h = ip.trim().removeSurrounding("[", "]")
        if (h.isEmpty() || '%' in h || !Tailnet.isIpLiteral(h)) return false
        if (':' !in h && h.split('.').any { it.length > 3 || it.toInt() > 255 }) return false
        if (':' in h && !h.all { it.isDigit() || it.lowercaseChar() in 'a'..'f' || it == ':' || it == '.' }) return false
        return runCatching { isPrivate(InetAddress.getByName(h)) }.getOrDefault(false)
    }

    /** Private literals only, deduplicated, at most 4. */
    fun privateIps(ips: List<String>): List<String> = ips.map { it.trim() }.filter(::isPrivateLiteral).distinct().take(4)

    /** Directed broadcast of [addr]/[prefix] (IPv4), or null. */
    fun broadcastOf(addr: InetAddress, prefix: Int): Inet4Address? {
        if (addr !is Inet4Address || prefix !in 0..31) return null
        val ip = addr.address.fold(0) { acc, b -> (acc shl 8) or (b.toInt() and 0xFF) }
        val bc = ip or (-1 ushr prefix)
        return InetAddress.getByAddress(byteArrayOf((bc ushr 24).toByte(), (bc ushr 16).toByte(), (bc ushr 8).toByte(), bc.toByte())) as Inet4Address
    }
}

/** UDP discovery (PROTOCOL 20.1). */
object LanDiscovery {
    val REQUEST: ByteArray = """{"orbit":"discover","v":1}""".encodeToByteArray()

    @Serializable
    private data class Reply(val orbit: String = "", val v: Int = 0, val id: String = "", val port: Int = 0, val pin: String = "")

    /** A validated answer: the agent at [ip] listens on [port]. */
    data class Hit(val ip: String, val port: Int)

    /** [packet] from [from] is a `here` reply of paired agent [agentId] with the stored [pin]; null otherwise. */
    fun accept(packet: ByteArray, from: InetAddress, agentId: String, pin: String): Hit? {
        if (packet.size > 1024 || !Lan.isPrivate(from) || !Pin.isValid(pin)) return null
        val r = decodeJsonOrNull<Reply>(packet.decodeToString()) ?: return null
        if (r.orbit != "here" || r.v != 1 || r.id != agentId || r.port !in 1..65535) return null
        if (!MessageDigest.isEqual(r.pin.toByteArray(), pin.toByteArray())) return null
        val ip = from.hostAddress?.substringBefore('%') ?: return null
        return Hit(ip, r.port)
    }
}

/** Bluetooth RFCOMM transport (PROTOCOL 20.2). */
object Bt {
    /** "Orbit-BT-HTTPv01". */
    const val SERVICE_UUID = "4f726269-742d-4254-2d48-545450763031"

    /** Files above this get a "slow over Bluetooth" warning first. */
    const val SLOW_FILE_BYTES = 5L * 1024 * 1024

    /**
     * Header carrying the phone's loopback proxy secret (PROTOCOL 20.2): the proxy bridges a loopback connection only
     * when its first request has it, so other apps on the phone can't borrow the link. The proxy removes it from that
     * first request; later requests on the same kept-alive connection still carry it to the PC, which ignores it.
     */
    const val PROXY_HEADER = "X-Orbit-Proxy"

    /** Longest first request head the proxy reads before giving up. */
    const val MAX_HEAD = 16 * 1024

    /** 256-bit random proxy secret, base64url without padding. */
    fun newProxySecret(): String =
        Base64.getUrlEncoder().withoutPadding().encodeToString(ByteArray(32).also { java.security.SecureRandom().nextBytes(it) })

    /**
     * How [OrbitApi] reaches the PC through a loopback proxy: kept-alive connections carrying [secret]. Every request
     * first checks [isClosed]; once the proxy is closed nothing is sent (its freed loopback port may already belong
     * to another app, which would otherwise receive the bearer token).
     */
    fun proxyLink(secret: String, isClosed: () -> Boolean): Link = Link(
        keepAlive = true,
        headers = mapOf(PROXY_HEADER to secret),
        open = { url -> if (isClosed()) throw IOException("Bluetooth link closed") else url.openConnection() },
    )

    /** Length of the HTTP request head (through the blank line) at the start of [buf]'s first [len] bytes, or -1. */
    fun headLength(buf: ByteArray, len: Int): Int {
        for (i in 3 until len) {
            if (buf[i] == LF && buf[i - 1] == CR && buf[i - 2] == LF && buf[i - 3] == CR) return i + 1
        }
        return -1
    }

    /**
     * [head] (a complete request head) with its single [PROXY_HEADER] line removed when that line's value equals
     * [secret] (constant-time); null when the header is missing, repeated or wrong.
     */
    fun admit(head: ByteArray, secret: String): ByteArray? {
        val text = String(head, Charsets.ISO_8859_1)
        val lines = text.split("\r\n")
        val hits = lines.withIndex().drop(1).filter { (_, l) -> l.substringBefore(':').trim().equals(PROXY_HEADER, ignoreCase = true) && ':' in l }
        if (hits.size != 1) return null
        val value = hits[0].value.substringAfter(':').trim()
        if (!MessageDigest.isEqual(value.toByteArray(Charsets.ISO_8859_1), secret.toByteArray(Charsets.ISO_8859_1))) return null
        return lines.filterIndexed { i, _ -> i != hits[0].index }.joinToString("\r\n").toByteArray(Charsets.ISO_8859_1)
    }

    private const val CR: Byte = 13
    private const val LF: Byte = 10

    /** `bt.state` values (PROTOCOL 20.3, agents v2.7+). */
    const val STATE_ON = "on"
    const val STATE_OFF = "off"
    const val STATE_RADIO_OFF = "radio_off"
    const val STATE_NO_RADIO = "no_radio"
    const val STATE_ERROR = "error"
    private val STATES = setOf(STATE_ON, STATE_OFF, STATE_RADIO_OFF, STATE_NO_RADIO, STATE_ERROR)

    /** A known `bt.state`, or null (unknown values from a newer agent are not stored). */
    fun cleanState(s: String?): String? = s?.trim()?.lowercase()?.takeIf { it in STATES }

    /** "aa-bb-cc-dd-ee-ff" / "AA:BB:…" → "AA:BB:CC:DD:EE:FF", or null when not a MAC. */
    fun normalizeMac(s: String): String? {
        val hex = s.trim().filterNot { it == ':' || it == '-' }.uppercase()
        if (hex.length != 12 || !hex.all { it in '0'..'9' || it in 'A'..'F' }) return null
        if (s.trim().length != 12 && s.trim().length != 17) return null
        return hex.chunked(2).joinToString(":")
    }
}
