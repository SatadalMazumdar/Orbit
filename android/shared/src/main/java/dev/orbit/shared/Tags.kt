// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.util.Locale
import java.util.UUID

/**
 * Tags (docs/PHONE-LINK.md 5). Find Hub tags (JioTag Go, Chipolo/Pebblebee in Find Hub mode) are only listed:
 * their ring key lives encrypted in the Google account and they advertise rotating unlinkable ids, so "Find" hands
 * over to Find Hub. Plain Bluetooth tags speak standard GATT ([TagGatt]) and are rung by the phone.
 */
object Tags {
    /** [Accessory.source] of a Find Hub tag. */
    const val SOURCE_FIND_HUB = "findhub"
    /** Device cap of a Find Hub tag (agents add it; the phone adds it to its own). */
    const val CAP_FIND_HUB = "findhub"
    /** The tile's primary for a Find Hub tag: UIs open Find Hub, nothing is sent anywhere. */
    const val ACTION_FIND = "find"
    const val FIND_HUB_PACKAGE = "com.google.android.apps.adm"
    const val FIND_HUB_WEB = "https://www.google.com/android/find"

    /** Find Hub tag accessory ids: "fh:" + 8 lowercase hex (no Bluetooth address is known for them). */
    private val FIND_HUB_ID = Regex("^fh:[0-9a-f]{8}$")

    fun isFindHubId(accessoryId: String?): Boolean = accessoryId != null && FIND_HUB_ID.matches(accessoryId.removePrefix("acc:"))
    fun findHubId(hex8: String): String = "fh:" + hex8.lowercase(Locale.ROOT).also { require(Regex("^[0-9a-f]{8}$").matches(it)) }

    /** A Find Hub tag row, from any source (this phone's own, or another phone's through an agent). */
    fun isFindHub(d: Device): Boolean = CAP_FIND_HUB in d.caps || isFindHubId(d.id)
}

/** Standard GATT of plain Bluetooth tags: services, characteristics and their byte encodings. */
object TagGatt {
    /** Immediate Alert: write [ALERT_LEVEL] to beep now (required for Orbit to support a tag). */
    val IMMEDIATE_ALERT: UUID = uuid16(0x1802)
    /** Link Loss: [ALERT_LEVEL] the tag beeps at when the connection drops (optional). */
    val LINK_LOSS: UUID = uuid16(0x1803)
    val BATTERY: UUID = uuid16(0x180F)
    val ALERT_LEVEL: UUID = uuid16(0x2A06)
    val BATTERY_LEVEL: UUID = uuid16(0x2A19)

    const val ALERT_NONE = 0
    const val ALERT_MILD = 1
    const val ALERT_HIGH = 2

    private const val BASE_SUFFIX = "-0000-1000-8000-00805f9b34fb"

    /** The full 128-bit UUID of a 16-bit Bluetooth SIG id. */
    fun uuid16(id: Int): UUID {
        require(id in 0..0xFFFF) { "not a 16-bit id: $id" }
        return UUID.fromString(String.format(Locale.ROOT, "0000%04x%s", id, BASE_SUFFIX))
    }

    /** The 16-bit id of a SIG-base UUID, null for any other UUID. */
    fun shortOf(uuid: UUID): Int? {
        val s = uuid.toString().lowercase(Locale.ROOT)
        if (!s.startsWith("0000") || !s.endsWith(BASE_SUFFIX)) return null
        return s.substring(4, 8).toIntOrNull(16)
    }

    /** Alert Level value (0 none, 1 mild, 2 high): one unsigned byte. */
    fun alertLevel(level: Int): ByteArray {
        require(level in ALERT_NONE..ALERT_HIGH) { "alert level must be 0..2: $level" }
        return byteArrayOf(level.toByte())
    }

    /** One byte 0..2, else null (malformed or a vendor value). */
    fun parseAlertLevel(value: ByteArray?): Int? = value?.singleOrNull()?.toInt()?.and(0xFF)?.takeIf { it in ALERT_NONE..ALERT_HIGH }

    /** Battery Level: first byte, percent 0..100; anything else (empty, > 100) is unknown. */
    fun parseBattery(value: ByteArray?): Int? = value?.firstOrNull()?.toInt()?.and(0xFF)?.takeIf { it in 0..100 }

    /** What a tag offers, from its discovered services. [ring] false → "uses its own app", not supported. */
    data class Features(val ring: Boolean, val linkLoss: Boolean, val battery: Boolean)

    fun features(services: Collection<UUID>): Features {
        val ids = services.mapNotNullTo(HashSet()) { shortOf(it) }
        return Features(ring = 0x1802 in ids, linkLoss = 0x1803 in ids, battery = 0x180F in ids)
    }

    /** "AA:BB:CC:DD:EE:FF" / "aabbccddeeff" → accessory id "bt:AABBCCDDEEFF"; null if not a MAC. */
    fun accessoryId(mac: String?): String? {
        val hex = mac.orEmpty().filter { it.isLetterOrDigit() }.uppercase(Locale.ROOT)
        return if (hex.length == 12 && hex.all { it in '0'..'9' || it in 'A'..'F' }) "bt:$hex" else null
    }

    /** "bt:AABBCCDDEEFF" (or "acc:bt:…") → "AA:BB:CC:DD:EE:FF" for BluetoothAdapter.getRemoteDevice; null otherwise. */
    fun macOf(accessoryId: String?): String? {
        val id = accessoryId?.removePrefix("acc:") ?: return null
        if (!id.startsWith("bt:")) return null
        val norm = accessoryId(id.removePrefix("bt:")) ?: return null
        return norm.removePrefix("bt:").chunked(2).joinToString(":")
    }
}
