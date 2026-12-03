// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tel

import android.Manifest
import android.annotation.SuppressLint
import android.bluetooth.BluetoothManager
import android.content.Context
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.ContactsContract
import dev.orbit.app.msg.Messenger
import dev.orbit.app.sync.BluetoothCollector
import dev.orbit.app.sync.granted
import dev.orbit.shared.AlertBody
import dev.orbit.shared.Msgs

/** Shared bits of PROTOCOL 14 on the phone: feature/permission checks, contact names, the Bluetooth name. */
object Tel {
    val SMS_PERMISSIONS = arrayOf(Manifest.permission.RECEIVE_SMS, Manifest.permission.READ_SMS, Manifest.permission.SEND_SMS)
    val PHONE_PERMISSIONS = arrayOf(Manifest.permission.READ_PHONE_STATE, Manifest.permission.CALL_PHONE)
    const val CALL_LOG = Manifest.permission.READ_CALL_LOG
    const val CONTACTS = Manifest.permission.READ_CONTACTS
    const val ANSWER = Manifest.permission.ANSWER_PHONE_CALLS

    fun hasFeature(context: Context): Boolean = context.packageManager.hasSystemFeature(PackageManager.FEATURE_TELEPHONY)

    fun allGranted(context: Context, perms: Array<String>) = perms.all { granted(context, it) }

    /** Report `telephony`: the phone can do SMS and calls for the other devices. */
    fun capable(context: Context): Boolean =
        hasFeature(context) && allGranted(context, SMS_PERMISSIONS) && allGranted(context, PHONE_PERMISSIONS)

    /** Report `btName`: the adapter name (what Windows calls the paired phone). */
    @SuppressLint("MissingPermission") // BluetoothCollector.hasPermission checks BLUETOOTH_CONNECT
    fun btName(context: Context): String? {
        if (!BluetoothCollector.hasPermission(context)) return null
        return runCatching { context.getSystemService(BluetoothManager::class.java)?.adapter?.name }.getOrNull()?.takeIf { it.isNotBlank() }
    }

    /** Contact display name for [number] (null without READ_CONTACTS or no match). */
    fun contactName(context: Context, number: String?): String? {
        if (number.isNullOrBlank() || !granted(context, CONTACTS)) return null
        val uri = Uri.withAppendedPath(ContactsContract.PhoneLookup.CONTENT_FILTER_URI, Uri.encode(number))
        return runCatching {
            context.contentResolver.query(uri, arrayOf(ContactsContract.PhoneLookup.DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst()) c.getString(0) else null
            }
        }.getOrNull()?.takeIf { it.isNotBlank() }
    }

    // --- calendar/timers/focus (PROTOCOL 25.3) ---
    /** [number] belongs to a starred contact (PhoneLookup STARRED); false without READ_CONTACTS or a match. */
    fun isStarred(context: Context, number: String?): Boolean {
        if (number.isNullOrBlank() || !granted(context, CONTACTS)) return false
        val uri = Uri.withAppendedPath(ContactsContract.PhoneLookup.CONTENT_FILTER_URI, Uri.encode(number))
        return runCatching {
            context.contentResolver.query(uri, arrayOf(ContactsContract.PhoneLookup.STARRED), null, null, null)?.use { c ->
                var any = false
                while (!any && c.moveToNext()) any = c.getInt(0) != 0
                any
            }
        }.getOrNull() == true
    }
    // --- end calendar/timers/focus ---

    /** `alert` back to whoever asked for an SMS / call action. */
    suspend fun alert(context: Context, to: String, title: String, text: String) {
        val self = Messenger.identity(context).first
        runCatching { Messenger.send(context, Messenger.create(context, Msgs.ALERT, to, AlertBody(title, text, self))) }
    }
}
