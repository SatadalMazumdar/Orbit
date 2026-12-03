// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.data

import android.content.Intent
import android.os.SystemClock
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

/**
 * v2 UX "incoming events first": things happening right now that Home pins to the top with their actions. Fed by the
 * notification code paths (they keep posting their notifications too); memory only.
 */
object LiveEvents {
    /** A call on another of the user's phones (PROTOCOL 14 `call`). [at] elapsedRealtime of the last update. */
    data class RemoteCall(
        val phoneId: String, val phoneName: String, val callId: String, val who: String,
        val ringing: Boolean, val incoming: Boolean, val at: Long,
    )

    /** A telephony consent waiting on this phone (PROTOCOL 19.6); [intent] opens its ConsentActivity. */
    data class Consent(val tag: String, val text: String, val intent: Intent, val at: Long)

    /** This phone's own call (CallWatcher): shown in Calls. */
    data class OwnCall(val state: String, val who: String?, val incoming: Boolean)

    private val _calls = MutableStateFlow<Map<String, RemoteCall>>(emptyMap())
    val calls: StateFlow<Map<String, RemoteCall>> = _calls.asStateFlow()

    private val _consents = MutableStateFlow<List<Consent>>(emptyList())
    val consents: StateFlow<List<Consent>> = _consents.asStateFlow()

    /** Find my phone is ringing this phone. */
    val ringing = MutableStateFlow(false)

    val ownCall = MutableStateFlow<OwnCall?>(null)

    fun setCall(c: RemoteCall?, phoneId: String) = _calls.update { if (c == null) it - phoneId else it + (phoneId to c) }

    fun addConsent(c: Consent) = _consents.update { list -> list.filterNot { it.tag == c.tag } + c }
    fun removeConsent(tag: String?) = _consents.update { list -> list.filterNot { it.tag == tag } }

    /** Calls without news for longer than the notification's own timeout are dropped from view. */
    fun liveCalls(all: Map<String, RemoteCall>, now: Long = SystemClock.elapsedRealtime()): List<RemoteCall> =
        all.values.filter { now - it.at < if (it.ringing) 2 * 60_000L else 4 * 3600_000L }.sortedByDescending { it.ringing }
}
