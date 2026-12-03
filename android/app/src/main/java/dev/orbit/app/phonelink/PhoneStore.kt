// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.phonelink

import android.content.Context
import dev.orbit.app.data.SecretBox
import dev.orbit.shared.PHONE_PORT
import dev.orbit.shared.PhoneApart
import dev.orbit.shared.PhoneTrust
import dev.orbit.shared.decodeJsonOrNull
import dev.orbit.shared.encodeJson
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.Serializable
import java.io.File

/**
 * Another of the user's phones paired directly (PHONE-LINK 2). [outToken] = this phone's token for it, sealed with
 * [SecretBox] (Keystore AES-GCM); [inHash] = SHA-256 (hex) of the token it uses here — the token itself is never stored.
 * [pin] pins its TLS key; [tsIp] / [lanIps] are where it was last reachable. [trust]: full | control | ask.
 */
@Serializable
data class PairedPhone(
    val id: String,
    val name: String,
    val pin: String,
    val outToken: String,
    val inHash: String,
    val tsIp: String = "",
    val lanIps: List<String> = emptyList(),
    val port: Int = PHONE_PORT,
    val trust: String = PhoneTrust.FULL,
    val pairedAt: String? = null,
    /** "Left behind?" alerts for this phone (PHONE-LINK 4). */
    val leftBehind: Boolean = true,
) {
    fun token(): String? = SecretBox.open(outToken)
}

/**
 * Phone-link settings (one JSON file, separate from the PC settings): paired phones, "Let my other phones control this
 * phone", "Share my location with my other phones" and the left-behind memos.
 */
@Serializable
data class PhoneLinkData(
    val phones: List<PairedPhone> = emptyList(),
    /** "Let my other phones control this phone" (PHONE-LINK 3); off by default. */
    val controlOn: Boolean = false,
    /** Coarse location to paired phones with full trust (left-behind, Find); off by default. */
    val shareLocation: Boolean = false,
    val apart: Map<String, PhoneApart.Memo> = emptyMap(),
) {
    fun phone(id: String?): PairedPhone? = id?.let { i -> phones.firstOrNull { it.id == i } }
}

class PhoneStore private constructor(private val app: Context) {
    private val file = File(app.filesDir, "phone_link.json")
    private val _data = MutableStateFlow(load())
    val data: StateFlow<PhoneLinkData> = _data.asStateFlow()
    val value: PhoneLinkData get() = _data.value

    private fun load(): PhoneLinkData = decodeJsonOrNull<PhoneLinkData>(runCatching { file.readText() }.getOrNull()) ?: PhoneLinkData()

    @Synchronized
    fun edit(transform: (PhoneLinkData) -> PhoneLinkData): PhoneLinkData {
        val next = transform(_data.value)
        if (next != _data.value) {
            _data.value = next
            runCatching {
                val tmp = File(app.filesDir, "phone_link.json.tmp")
                tmp.writeText(encodeJson(next))
                tmp.renameTo(file)
            }
        }
        return next
    }

    fun upsert(p: PairedPhone) = edit { d -> d.copy(phones = d.phones.filterNot { it.id == p.id } + p) }
    fun remove(id: String) = edit { d -> d.copy(phones = d.phones.filterNot { it.id == id }, apart = d.apart - id) }
    fun editPhone(id: String, f: (PairedPhone) -> PairedPhone) = edit { d -> d.copy(phones = d.phones.map { if (it.id == id) f(it) else it }) }
    fun setControl(on: Boolean) = edit { it.copy(controlOn = on) }
    fun setShareLocation(on: Boolean) = edit { it.copy(shareLocation = on) }
    fun editApart(id: String, f: (PhoneApart.Memo) -> PhoneApart.Memo) = edit { d -> d.copy(apart = d.apart + (id to f(d.apart[id] ?: PhoneApart.Memo()))) }

    companion object {
        @android.annotation.SuppressLint("StaticFieldLeak") // holds the application context only
        @Volatile private var instance: PhoneStore? = null
        fun get(context: Context): PhoneStore = instance ?: synchronized(this) {
            instance ?: PhoneStore(context.applicationContext).also { instance = it }
        }
    }
}
