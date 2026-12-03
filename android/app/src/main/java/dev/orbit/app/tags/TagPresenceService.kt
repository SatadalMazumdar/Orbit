// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tags

import android.companion.AssociationInfo
import android.companion.CompanionDeviceService
import android.companion.DevicePresenceEvent
import androidx.annotation.RequiresApi

/**
 * Android 12+: the system binds this while an associated tag is in range and calls it when the tag appears or
 * leaves (docs/PHONE-LINK.md 5) — Orbit itself neither scans nor holds wake locks for it. Every Android version's
 * callback lands in [TagLink.onPresence], which is idempotent (several of them may fire for one event).
 */
@RequiresApi(31)
class TagPresenceService : CompanionDeviceService() {
    @Deprecated("Android 12L and older", ReplaceWith("onDeviceAppeared(associationInfo)"))
    override fun onDeviceAppeared(address: String) = TagLink.onPresence(this, address, true)

    @Deprecated("Android 12L and older", ReplaceWith("onDeviceDisappeared(associationInfo)"))
    override fun onDeviceDisappeared(address: String) = TagLink.onPresence(this, address, false)

    @RequiresApi(33)
    override fun onDeviceAppeared(associationInfo: AssociationInfo) {
        associationInfo.deviceMacAddress?.toString()?.let { TagLink.onPresence(this, it, true) }
    }

    @RequiresApi(33)
    override fun onDeviceDisappeared(associationInfo: AssociationInfo) {
        associationInfo.deviceMacAddress?.toString()?.let { TagLink.onPresence(this, it, false) }
    }

    @RequiresApi(36)
    override fun onDevicePresenceEvent(event: DevicePresenceEvent) {
        val present = when (event.event) {
            DevicePresenceEvent.EVENT_BLE_APPEARED, DevicePresenceEvent.EVENT_BT_CONNECTED -> true
            DevicePresenceEvent.EVENT_BLE_DISAPPEARED, DevicePresenceEvent.EVENT_BT_DISCONNECTED -> false
            else -> return
        }
        val tag = TagStore.all(this).firstOrNull { it.associationId == event.associationId } ?: return
        dev.orbit.shared.TagGatt.macOf(tag.id)?.let { TagLink.onPresence(this, it, present) }
    }
}
