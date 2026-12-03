// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.data

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import java.util.concurrent.ConcurrentHashMap
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Agent tokens at rest (PROTOCOL 19): AES-256-GCM with a non-exportable Android Keystore key. A sealed value is
 * base64(iv ‖ ciphertext+tag). Decrypted values are cached in memory only.
 */
object SecretBox {
    private const val ALIAS = "orbit_agent_tokens"
    private const val TRANSFORM = "AES/GCM/NoPadding"
    private const val IV_LEN = 12
    private val cache = ConcurrentHashMap<String, String>()

    @Synchronized
    private fun key(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        gen.init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .setRandomizedEncryptionRequired(true)
                .build(),
        )
        return gen.generateKey()
    }

    /** Encrypts [plain]; null when the keystore is unusable (the caller then refuses to store the secret). */
    fun seal(plain: String): String? = runCatching {
        val c = Cipher.getInstance(TRANSFORM).apply { init(Cipher.ENCRYPT_MODE, key()) }
        val out = c.iv + c.doFinal(plain.encodeToByteArray())
        Base64.encodeToString(out, Base64.NO_WRAP).also { cache[it] = plain }
    }.getOrNull()

    /** Decrypts a value from [seal]; null when it can't be (key lost, e.g. after a restore onto another phone). */
    fun open(sealed: String?): String? {
        if (sealed.isNullOrEmpty()) return null
        cache[sealed]?.let { return it }
        return runCatching {
            val raw = Base64.decode(sealed, Base64.NO_WRAP)
            if (raw.size <= IV_LEN) return null
            val c = Cipher.getInstance(TRANSFORM)
            c.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, raw, 0, IV_LEN))
            c.doFinal(raw, IV_LEN, raw.size - IV_LEN).decodeToString()
        }.getOrNull()?.also { cache[sealed] = it }
    }
}
