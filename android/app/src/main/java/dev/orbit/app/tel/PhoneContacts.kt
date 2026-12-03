// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tel

import android.content.Context
import android.provider.CallLog
import android.provider.ContactsContract.CommonDataKinds.Phone
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.msg.Messenger
import dev.orbit.app.sync.granted
import dev.orbit.shared.Contacts
import dev.orbit.shared.ContactsSyncBody
import dev.orbit.shared.Msgs
import dev.orbit.shared.RecentCall
import dev.orbit.shared.Times
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * PROTOCOL 17 on the phone: `contacts_sync` from ContactsContract (contacts with a number, no photos) and the call
 * log (newest [Contacts.MAX_RECENTS]). No READ_CONTACTS → empty contacts; no READ_CALL_LOG → no recents.
 */
object PhoneContacts {
    private const val MAX_LOG_ROWS = 500

    @Volatile private var lastPush = 0L
    private var pending: Job? = null

    suspend fun sync(context: Context): ContactsSyncBody = withContext(Dispatchers.IO) {
        ContactsSyncBody(contacts(context), recents(context))
    }

    private fun contacts(context: Context) = if (!granted(context, Tel.CONTACTS)) emptyList() else runCatching {
        val proj = arrayOf(Phone.CONTACT_ID, Phone.DISPLAY_NAME_PRIMARY, Phone.STARRED, Phone.NUMBER, Phone.TYPE, Phone.LABEL)
        context.contentResolver.query(Phone.CONTENT_URI, proj, null, null, "${Phone.DISPLAY_NAME_PRIMARY} COLLATE NOCASE ASC")?.use { c ->
            val res = context.resources
            val labels = HashMap<Pair<Int, String?>, String>()
            Contacts.merge(generateSequence { if (c.moveToNext()) c else null }.map {
                val type = it.getInt(4)
                val custom = it.getString(5)
                Contacts.Row(
                    id = it.getLong(0).toString(),
                    name = it.getString(1).orEmpty(),
                    starred = it.getInt(2) != 0,
                    number = it.getString(3).orEmpty(),
                    label = labels.getOrPut(type to custom) { Phone.getTypeLabel(res, type, custom)?.toString().orEmpty() },
                )
            })
        }
    }.getOrNull().orEmpty()

    private fun recents(context: Context): List<RecentCall> = if (!granted(context, Tel.CALL_LOG)) emptyList() else runCatching {
        val proj = arrayOf(CallLog.Calls.NUMBER, CallLog.Calls.CACHED_NAME, CallLog.Calls.TYPE, CallLog.Calls.DATE, CallLog.Calls.DURATION)
        val out = ArrayList<RecentCall>()
        val names = HashMap<String, String?>()
        context.contentResolver.query(CallLog.Calls.CONTENT_URI, proj, null, null, "${CallLog.Calls.DATE} DESC")?.use { c ->
            var rows = 0
            while (out.size < Contacts.MAX_RECENTS && rows++ < MAX_LOG_ROWS && c.moveToNext()) {
                val number = c.getString(0)?.trim().orEmpty()
                val type = typeOf(c.getInt(2)) ?: continue
                if (Contacts.digits(number).isEmpty()) continue // private / unknown caller: nothing to call back
                val name = c.getString(1)?.takeIf { it.isNotBlank() } ?: names.getOrPut(number) { Tel.contactName(context, number) }
                out += RecentCall(number, name, type, Times.formatMillis(c.getLong(3)), c.getLong(4))
            }
        }
        out
    }.getOrNull().orEmpty()

    private fun typeOf(t: Int): String? = when (t) {
        CallLog.Calls.INCOMING_TYPE, CallLog.Calls.ANSWERED_EXTERNALLY_TYPE -> Msgs.RECENT_IN
        CallLog.Calls.OUTGOING_TYPE -> Msgs.RECENT_OUT
        CallLog.Calls.MISSED_TYPE, CallLog.Calls.REJECTED_TYPE -> Msgs.RECENT_MISSED
        else -> null // voicemail, blocked
    }

    /** `contacts_sync` reply to [to] (the agent that sent `contacts_request`). */
    suspend fun reply(context: Context, to: String) {
        runCatching { Messenger.send(context, Messenger.create(context, Msgs.CONTACTS_SYNC, to, sync(context))) }
    }

    /**
     * A call just ended: push fresh recents to `*`, at most once per [Contacts.PUSH_INTERVAL_MS]; calls ending
     * inside the window share one trailing push.
     */
    @Synchronized
    fun afterCall(context: Context, scope: CoroutineScope) {
        if (pending?.isActive == true) return
        pending = scope.launch {
            delay(Contacts.pushDelayMs(lastPush, System.currentTimeMillis()))
            val s = OrbitSettings.get(context).snapshot()
            if (!s.shareTelephony || s.agents.isEmpty()) return@launch
            lastPush = System.currentTimeMillis()
            reply(context, Msgs.ALL)
        }
    }
}
