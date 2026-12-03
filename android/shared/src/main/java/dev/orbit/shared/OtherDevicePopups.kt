// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

/**
 * "Notifications from other devices" (PROTOCOL 33), per phone: Pop up (the default, as before) or In Orbit only.
 * In Orbit only, what another device sent stays in Orbit's own Notifications list instead of becoming an Android
 * notification, except what must reach the user anyway: texts, calls, one-time codes, Orbit's own notices (an
 * agent's question, leave prep, left-behind, Find) and the allowed apps. The PC agent decides the same way.
 *
 * Allowed apps are one set of keys per phone: a mirrored notification's Android package, else its app name (an
 * extension's or "Orbit" for a PC's job news).
 */
object OtherDevicePopups {
    /** The phones' text message apps: their notifications are texts, which always pop up (the agent's smsApps). */
    val SMS_APPS = setOf("com.google.android.apps.messaging", "com.samsung.android.messaging", "com.android.mms", "com.android.messaging")

    /** Android's Notification.CATEGORY_CALL: an incoming call on the other phone. */
    const val CATEGORY_CALL = "call"
    const val MAX_APPS = 64
    const val MAX_KEY = 128

    /** The allowlist key of a notification from [pkg] / [app] ("" = none to allow). */
    fun key(pkg: String?, app: String?): String = (pkg?.trim().orEmpty().ifEmpty { app?.trim().orEmpty() }).take(MAX_KEY)

    /** A mirrored notification ([Msgs.NOTIFICATION]) from another device also becomes an Android notification. */
    fun notificationPopsUp(inOrbitOnly: Boolean, allowed: Set<String>, b: NotificationBody): Boolean {
        if (!inOrbitOnly) return true
        if (b.pkg in SMS_APPS || b.category == CATEGORY_CALL || Otp.looksLikeOtp("${b.title}\n${b.text}")) return true
        return key(b.pkg, b.app).let { it.isNotEmpty() && it in allowed }
    }

    /** An [Msgs.ALERT] from another device also becomes an Android notification: always unless it's app-like. */
    fun alertPopsUp(inOrbitOnly: Boolean, allowed: Set<String>, b: AlertBody): Boolean {
        if (!inOrbitOnly || b.kind != Msgs.ALERT_APP) return true
        if (Otp.looksLikeOtp("${b.title}\n${b.text}")) return true
        return key(null, b.app).let { it.isNotEmpty() && it in allowed }
    }
}
