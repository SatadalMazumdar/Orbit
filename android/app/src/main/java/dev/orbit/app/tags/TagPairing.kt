// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tags

import android.annotation.SuppressLint
import android.bluetooth.BluetoothDevice
import android.bluetooth.le.ScanFilter
import android.bluetooth.le.ScanResult
import android.companion.AssociationInfo
import android.companion.AssociationRequest
import android.companion.BluetoothLeDeviceFilter
import android.companion.CompanionDeviceManager
import android.content.Context
import android.content.Intent
import android.content.IntentSender
import android.content.pm.PackageManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.ParcelUuid
import dev.orbit.shared.TagGatt

/**
 * Adding a plain Bluetooth tag through CompanionDeviceManager (docs/PHONE-LINK.md 5): the system dialog does the
 * scan, so Orbit needs neither BLUETOOTH_SCAN nor location, and the association lets Android 12+ report the tag's
 * presence to [TagPresenceService]. Older Androids get the same association and fall back to the background GATT
 * link alone ([TagLink]).
 */
object TagPairing {
    /** What the user picked in the system dialog. */
    data class Picked(val mac: String, val name: String?, val associationId: Int?)

    fun available(context: Context): Boolean =
        context.packageManager.hasSystemFeature(PackageManager.FEATURE_COMPANION_DEVICE_SETUP) && cdm(context) != null

    /**
     * Opens the system chooser. [all] false lists only tags advertising Immediate Alert (0x1802); true lists every
     * nearby Bluetooth LE device, for tags that only reveal the service once connected.
     */
    fun request(context: Context, all: Boolean, onChooser: (IntentSender) -> Unit, onError: (String) -> Unit) {
        val cdm = cdm(context) ?: return onError("This phone can't add Bluetooth tags")
        val filter = BluetoothLeDeviceFilter.Builder().apply {
            if (!all) setScanFilter(ScanFilter.Builder().setServiceUuid(ParcelUuid(TagGatt.IMMEDIATE_ALERT)).build())
        }.build()
        val req = AssociationRequest.Builder().addDeviceFilter(filter).setSingleDevice(false).build()
        val cb = object : CompanionDeviceManager.Callback() {
            override fun onAssociationPending(intentSender: IntentSender) = onChooser(intentSender)

            @Deprecated("Android 12L and older", ReplaceWith("onAssociationPending(intentSender)"))
            override fun onDeviceFound(intentSender: IntentSender) {
                if (Build.VERSION.SDK_INT < 33) onChooser(intentSender)
            }

            override fun onFailure(error: CharSequence?) = onError(error?.toString()?.takeIf { it.isNotBlank() } ?: "No tag found nearby")
        }
        runCatching {
            if (Build.VERSION.SDK_INT >= 33) cdm.associate(req, context.mainExecutor, cb)
            else @Suppress("DEPRECATION") cdm.associate(req, cb, Handler(Looper.getMainLooper()))
        }.onFailure { onError("Can't open the tag picker: ${it.message}") }
    }

    /** The chooser's result intent → the picked tag, null when cancelled or unreadable. */
    @SuppressLint("MissingPermission") // BluetoothDevice.name: the add sheet asks for Nearby devices first
    fun picked(data: Intent?): Picked? {
        data ?: return null
        if (Build.VERSION.SDK_INT >= 33) {
            data.getParcelableExtra(CompanionDeviceManager.EXTRA_ASSOCIATION, AssociationInfo::class.java)?.let { info ->
                val mac = info.deviceMacAddress?.toString() ?: return@let
                return Picked(mac.uppercase(), info.displayName?.toString(), info.id)
            }
        }
        @Suppress("DEPRECATION")
        val dev: BluetoothDevice? = when (val x = data.getParcelableExtra<android.os.Parcelable>(CompanionDeviceManager.EXTRA_DEVICE)) {
            is ScanResult -> x.device
            is BluetoothDevice -> x
            else -> null
        }
        dev ?: return null
        return Picked(dev.address.uppercase(), runCatching { dev.name }.getOrNull(), null)
    }

    /** Android 12+: ask the system to report the tag's presence (wakes [TagPresenceService]). */
    fun observe(context: Context, mac: String) {
        if (Build.VERSION.SDK_INT < 31) return
        val cdm = cdm(context) ?: return
        @Suppress("DEPRECATION") // the request-object variant is Android 16+ only
        runCatching { cdm.startObservingDevicePresence(mac) }
    }

    /** Drops the association (tag removed, or it turned out unsupported). */
    fun disassociate(context: Context, mac: String, associationId: Int?) {
        val cdm = cdm(context) ?: return
        if (Build.VERSION.SDK_INT >= 31) @Suppress("DEPRECATION") runCatching { cdm.stopObservingDevicePresence(mac) }
        if (Build.VERSION.SDK_INT >= 33) {
            val id = associationId ?: runCatching {
                cdm.myAssociations.firstOrNull { it.deviceMacAddress?.toString().equals(mac, ignoreCase = true) }?.id
            }.getOrNull()
            if (id != null) {
                runCatching { cdm.disassociate(id) }
                return
            }
        }
        @Suppress("DEPRECATION") runCatching { cdm.disassociate(mac) }
    }

    private fun cdm(context: Context): CompanionDeviceManager? =
        runCatching { context.getSystemService(CompanionDeviceManager::class.java) }.getOrNull()
}
