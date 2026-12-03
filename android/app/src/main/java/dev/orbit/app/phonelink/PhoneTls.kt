// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.phonelink

import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import dev.orbit.shared.Pin
import java.math.BigInteger
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.Principal
import java.security.PrivateKey
import java.security.cert.X509Certificate
import java.security.spec.ECGenParameterSpec
import java.util.Date
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLEngine
import javax.net.ssl.SSLServerSocket
import javax.net.ssl.X509ExtendedKeyManager
import javax.security.auth.x500.X500Principal

/**
 * This phone's TLS identity for the phone link (PHONE-LINK 1): an ECDSA P-256 key generated inside the Android Keystore
 * (never leaves it) with the Keystore's self-signed certificate, CN "Orbit <phoneId>", 20 years. Other phones pin its
 * SHA-256 ([pin], PROTOCOL 20.1) at pairing; no CA, no hostname. TLS 1.3 only, so Android 10+.
 */
object PhoneTls {
    private const val ALIAS = "orbit_phone_link_tls"

    /** TLS 1.3 server sockets need Android 10. */
    val supported: Boolean get() = Build.VERSION.SDK_INT >= 29

    @Volatile private var ctx: SSLContext? = null

    private fun keyStore(): KeyStore = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    @Synchronized
    private fun ensureKey(phoneId: String): Pair<PrivateKey, X509Certificate> {
        val ks = keyStore()
        val key = ks.getKey(ALIAS, null) as? PrivateKey
        val cert = ks.getCertificate(ALIAS) as? X509Certificate
        if (key != null && cert != null) return key to cert
        val gen = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore")
        val now = System.currentTimeMillis()
        gen.initialize(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_SIGN)
                .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                // NONE: TLS signs a digest it computed itself (Conscrypt's upcall uses NONEwithECDSA).
                .setDigests(KeyProperties.DIGEST_NONE, KeyProperties.DIGEST_SHA256, KeyProperties.DIGEST_SHA384, KeyProperties.DIGEST_SHA512)
                .setCertificateSubject(X500Principal("CN=Orbit $phoneId"))
                .setCertificateSerialNumber(BigInteger.valueOf(now))
                .setCertificateNotBefore(Date(now - 86_400_000L))
                .setCertificateNotAfter(Date(now + 20L * 365 * 86_400_000L))
                .build(),
        )
        gen.generateKeyPair()
        val ks2 = keyStore()
        return (ks2.getKey(ALIAS, null) as PrivateKey) to (ks2.getCertificate(ALIAS) as X509Certificate)
    }

    /** This phone's pin (base64url SHA-256 of the certificate), creating the key on first use. */
    fun pin(phoneId: String): String = Pin.of(ensureKey(phoneId).second.encoded)

    @Synchronized
    private fun context(phoneId: String): SSLContext {
        ctx?.let { return it }
        val (key, cert) = ensureKey(phoneId)
        val km = object : X509ExtendedKeyManager() {
            override fun getClientAliases(keyType: String?, issuers: Array<out Principal>?): Array<String>? = null
            override fun chooseClientAlias(keyType: Array<out String>?, issuers: Array<out Principal>?, socket: Socket?): String? = null
            override fun getServerAliases(keyType: String?, issuers: Array<out Principal>?): Array<String> = arrayOf(ALIAS)
            override fun chooseServerAlias(keyType: String?, issuers: Array<out Principal>?, socket: Socket?): String? =
                ALIAS.takeIf { keyType == null || keyType.startsWith("EC") }
            override fun chooseEngineServerAlias(keyType: String?, issuers: Array<out Principal>?, engine: SSLEngine?): String? =
                ALIAS.takeIf { keyType == null || keyType.startsWith("EC") }
            override fun getCertificateChain(alias: String?): Array<X509Certificate>? = if (alias == ALIAS) arrayOf(cert) else null
            override fun getPrivateKey(alias: String?): PrivateKey? = if (alias == ALIAS) key else null
        }
        return SSLContext.getInstance("TLS").apply { init(arrayOf(km), null, null) }.also { ctx = it }
    }

    /** A TLS 1.3-only server socket on [addr]:[port] (no client certificates). */
    fun serverSocket(phoneId: String, addr: InetAddress, port: Int): ServerSocket {
        val ss = context(phoneId).serverSocketFactory.createServerSocket() as SSLServerSocket
        ss.reuseAddress = true
        ss.bind(java.net.InetSocketAddress(addr, port), 16)
        ss.enabledProtocols = arrayOf("TLSv1.3")
        ss.needClientAuth = false
        ss.wantClientAuth = false
        return ss
    }
}
