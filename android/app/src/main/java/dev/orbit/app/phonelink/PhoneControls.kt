// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.phonelink

import android.app.NotificationManager
import android.content.Context
import androidx.core.app.NotificationManagerCompat

/**
 * This phone's Do Not Disturb and notification-access state, as the sync features and Settings read it. There are no
 * phone-to-phone controls (dev.orbit.shared.PhoneScope): another phone can't ring this one, play / pause, change the
 * volume, sound mode, Do Not Disturb or flashlight, or locate it.
 */
object PhoneControls {
    /** Called when something a paired phone sees changed (Do Not Disturb, focus). */
    @Volatile var onChange: (() -> Unit)? = null

    private fun nm(ctx: Context) = ctx.getSystemService(NotificationManager::class.java)

    /** "Do Not Disturb access" (Settings → Notifications → Do Not Disturb access → Orbit). */
    fun dndAccess(ctx: Context): Boolean = runCatching { nm(ctx)?.isNotificationPolicyAccessGranted == true }.getOrDefault(false)

    /** Notification access (media sessions of other apps). */
    fun notificationAccess(ctx: Context): Boolean =
        NotificationManagerCompat.getEnabledListenerPackages(ctx).contains(ctx.packageName)

    fun dnd(ctx: Context): Boolean? = runCatching { nm(ctx)?.currentInterruptionFilter?.let { it != NotificationManager.INTERRUPTION_FILTER_ALL && it != NotificationManager.INTERRUPTION_FILTER_UNKNOWN } }.getOrNull()
}
