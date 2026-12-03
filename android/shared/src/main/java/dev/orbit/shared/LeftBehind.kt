// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable

/**
 * PROTOCOL 32, to "*": a left-behind alert on every device. [on] = the phone that noticed raises it; `on=false` =
 * dismissed ("It's with me / I know where") on some device, [id] "*" = every alert. [snoozeUntil] (with `on=false`)
 * silences new alerts on every device until then — the global snooze for going in and out of range.
 */
@Serializable
data class LeftBehindAlertBody(
    val id: String,
    val on: Boolean,
    val item: String? = null,
    val kind: String? = null, // phone | accessory
    val owner: String? = null,
    val ownerName: String? = null,
    val place: String? = null,
    val lat: Double? = null,
    val lon: Double? = null,
    val at: String = "",
    val by: String? = null,
    val snoozeUntil: String? = null,
    /** Why it counts as left behind ("Left home Wi-Fi without your earbuds · 350 m away"); older senders omit it. */
    val why: String? = null,
)

object LeftBehindAlerts {
    const val TYPE = "left_behind"
    const val ALL = "*"
    const val KIND_PHONE = "phone"
    const val KIND_ACCESSORY = "accessory"
    const val SNOOZE_MS = 60 * 60_000L
    const val SNOOZE_MAX_MS = 24 * 60 * 60_000L
    /** Test alerts from Settings: shown here only, never sent, never mute anything. */
    const val TEST_PREFIX = "test:"

    /** A received snooze end, clamped to [now] + 24 h; null when it is not in the future. */
    fun snoozeEnd(until: Long?, now: Long): Long? = until?.takeIf { it > now }?.coerceAtMost(now + SNOOZE_MAX_MS)
}

/**
 * How this phone sounds a left-behind alert (phone-local settings). [soundEverySec] / [vibrateEverySec]: one beep /
 * buzz burst every that many seconds, [CONTINUOUS] = without pause, [OFF] = none. [durationMin]: both stop after that
 * long, [UNTIL_ANSWERED] = until answered (capped at [MAX_MS]); the alert itself stays until it is answered.
 */
data class LeftBehindStyle(
    val soundEverySec: Int = DEFAULT_SOUND_SEC,
    val vibrateEverySec: Int = DEFAULT_VIBRATE_SEC,
    val durationMin: Int = DEFAULT_DURATION_MIN,
) {
    /** How long sound and vibration run. */
    val runMs: Long get() = if (durationMin == UNTIL_ANSWERED) MAX_MS else durationMin * 60_000L

    /** Re-post (heads-up again) at each beep; with the sound off or continuous every [NAG_MS]. */
    val nagMs: Long get() = if (soundEverySec > 0) soundEverySec * 1000L else NAG_MS

    companion object {
        const val CONTINUOUS = 0
        const val OFF = -1
        const val UNTIL_ANSWERED = 0
        const val DEFAULT_SOUND_SEC = 30
        const val DEFAULT_VIBRATE_SEC = 5
        const val DEFAULT_DURATION_MIN = 3
        const val NAG_MS = 30_000L
        const val MAX_MS = 60 * 60_000L

        val SOUND_OPTIONS = listOf(CONTINUOUS, 15, 30, 60, OFF)
        val VIBRATE_OPTIONS = listOf(CONTINUOUS, 5, 10, OFF)
        val DURATION_OPTIONS = listOf(1, 3, 5, 10, UNTIL_ANSWERED)

        /** "Continuous", "Every 30 s", "Off". */
        fun everyLabel(sec: Int): String = when {
            sec == CONTINUOUS -> "Continuous"
            sec < 0 -> "Off"
            else -> "Every $sec s"
        }

        /** "3 min", "Until answered (max 1 h)" (the cap is [MAX_MS]). */
        fun durationLabel(min: Int): String = if (min == UNTIL_ANSWERED) "Until answered (max ${MAX_MS / 3_600_000L} h)" else "$min min"

        /** A stored value, or the default when it is not one of [options] (a value from an older version). */
        fun pick(stored: Int?, options: List<Int>, default: Int): Int = stored?.takeIf { it in options } ?: default
    }
}
