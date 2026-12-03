// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

/** Device kinds (PROTOCOL 3) → icon / label, plus the Bluetooth kind guess. */
object Kinds {
    const val PC = "pc"; const val LAPTOP = "laptop"; const val SERVER = "server"; const val PHONE = "phone"
    const val TABLET = "tablet"; const val WATCH = "watch"; const val EARBUDS = "earbuds"; const val HEADPHONES = "headphones"
    const val MOUSE = "mouse"; const val KEYBOARD = "keyboard"; const val CONTROLLER = "controller"
    const val SPEAKER = "speaker"; const val TAG = "tag"; const val OTHER = "other"

    /** All kinds with a display label, in picker order. */
    val labels: List<Pair<String, String>> = listOf(
        PC to "PC", LAPTOP to "Laptop", SERVER to "Server", PHONE to "Phone", TABLET to "Tablet", WATCH to "Watch",
        EARBUDS to "Earbuds", HEADPHONES to "Headphones", MOUSE to "Mouse", KEYBOARD to "Keyboard",
        CONTROLLER to "Controller", SPEAKER to "Speaker", TAG to "Tag", OTHER to "Other",
    )

    fun label(kind: String?): String = labels.firstOrNull { it.first == kind }?.second ?: "Other"

    fun icon(kind: String?): Int = when (kind) {
        PC -> R.drawable.ic_pc
        LAPTOP -> R.drawable.ic_laptop
        SERVER -> R.drawable.ic_server
        PHONE -> R.drawable.ic_phone
        TABLET -> R.drawable.ic_tablet
        WATCH -> R.drawable.ic_watch
        EARBUDS, HEADPHONES -> R.drawable.ic_headphones
        MOUSE -> R.drawable.ic_mouse
        KEYBOARD -> R.drawable.ic_keyboard
        CONTROLLER -> R.drawable.ic_gamepad
        SPEAKER -> R.drawable.ic_speaker
        TAG -> R.drawable.ic_tag
        else -> R.drawable.ic_other
    }

    /**
     * Accessory kind from the Bluetooth name and Class of Device ([BluetoothClass.getDeviceClass], major|minor bits,
     * null if unknown). Name hints win because many earbuds advertise a generic headset class.
     */
    fun fromBluetooth(name: String?, deviceClass: Int?): String {
        val n = name.orEmpty().lowercase()
        fun has(vararg words: String) = words.any { it in n }
        when {
            has("airpods max", "headphone", "wh-1000", "quietcomfort", "momentum") -> return HEADPHONES
            has("buds", "airpods", "earbud", "earphone", "in-ear", "wf-") -> return EARBUDS
            has("watch", "fitbit") -> return WATCH
            has("controller", "gamepad", "xbox", "dualsense", "dualshock", "joy-con", "8bitdo") -> return CONTROLLER
            has("keyboard") -> return KEYBOARD
            has("mouse", "mx master", "trackball") -> return MOUSE
            has("speaker", "soundlink", "soundcore", "jbl flip", "jbl charge", "boombox") -> return SPEAKER
            has("headset") -> return HEADPHONES
        }
        val c = deviceClass ?: return OTHER
        return when (c and 0x1F00) {
            0x0400 -> when (c and 0x1FFC) {                       // AUDIO_VIDEO
                0x0418 -> HEADPHONES                              // HEADPHONES
                0x0404, 0x0408 -> EARBUDS                         // WEARABLE_HEADSET, HANDSFREE
                0x0414, 0x041C, 0x0428 -> SPEAKER                 // LOUDSPEAKER, PORTABLE_AUDIO, HIFI_AUDIO
                else -> OTHER
            }
            0x0500 -> when {                                      // PERIPHERAL
                c and 0x40 != 0 -> KEYBOARD
                c and 0x80 != 0 -> MOUSE
                c and 0x3C == 0x04 || c and 0x3C == 0x08 -> CONTROLLER // joystick, gamepad
                else -> OTHER
            }
            0x0700 -> if (c and 0x1FFC == 0x0704) WATCH else OTHER // WEARABLE / WRIST_WATCH
            else -> OTHER                                         // accessory kinds only (PROTOCOL 3)
        }
    }
}

/** Icons for network type and battery state (R.drawable.ic_* of :shared). */
object Icons {
    fun kind(kind: String?): Int = Kinds.icon(kind)

    /** wifi / ethernet / cellular / vpn; ic_wifi_off when offline, none or unknown. */
    fun network(net: NetInfo?, online: Boolean = true): Int = if (!online) R.drawable.ic_wifi_off else when (net?.type) {
        "wifi" -> R.drawable.ic_wifi
        "ethernet" -> R.drawable.ic_ethernet
        "cellular" -> R.drawable.ic_cellular
        "vpn" -> R.drawable.ic_globe
        else -> R.drawable.ic_wifi_off
    }

    /** Charging bolt, full ≥ 80, medium ≥ 30, low; ic_plug when there is no battery (desktop on AC). */
    fun battery(b: Battery?): Int = when {
        b == null -> R.drawable.ic_plug
        b.charging -> R.drawable.ic_battery_charging
        b.level >= 80 -> R.drawable.ic_battery_full
        b.level >= 30 -> R.drawable.ic_battery_medium
        else -> R.drawable.ic_battery_low
    }
}
