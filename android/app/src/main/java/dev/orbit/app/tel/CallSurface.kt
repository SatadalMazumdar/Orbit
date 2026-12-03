// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tel

import android.annotation.SuppressLint
import android.content.Context
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.Person
import dev.orbit.app.R
import dev.orbit.app.notify.ActionReceiver
import dev.orbit.app.notify.Notifier
import dev.orbit.shared.CallInfo
import dev.orbit.shared.Msgs

/**
 * One notification per call on ANOTHER of the user's phones (REDESIGN §6.1: "phone: Notification.CallStyle for the
 * second phone"). Driven only by [dev.orbit.app.data.OrbitRepository.calls] — from the PCs' event streams or the
 * other phone's own `call` Msgs — so it morphs in place: ringing (Answer / Decline) → in call (Hang up) → gone.
 * The audio of such a call stays on that phone; answering here only picks it up there.
 */
object CallSurface {
    private val shown = HashMap<String, CallInfo>()

    /** Posts / updates / cancels the notifications for [calls]. [enabled]: the Calls module is on. */
    @Synchronized
    fun sync(context: Context, calls: List<CallInfo>, selfId: String, enabled: Boolean) {
        val want = if (!enabled) emptyMap() else calls
            .filter { it.phoneId != selfId && !it.ended }
            .associateBy { it.phoneId }
        for (phoneId in shown.keys - want.keys) Notifier.cancel(context, RemoteCalls.tag(phoneId), Notifier.ID_CALL)
        shown.keys.retainAll(want.keys)
        for ((phoneId, c) in want) {
            if (shown[phoneId] == c) continue
            shown[phoneId] = c
            post(context, c)
        }
    }

    private fun post(context: Context, c: CallInfo) {
        val phone = c.phoneName.ifBlank { "Your other phone" }
        val who = c.label
        fun act(action: String) = Notifier.broadcast(context, ActionReceiver.CALL_ACTION, mapOf(
            ActionReceiver.EXTRA_TO to c.phoneId, ActionReceiver.EXTRA_NAME to phone,
            ActionReceiver.EXTRA_CALL to c.callId, ActionReceiver.EXTRA_ACTION to action,
        ))
        val ringing = c.ringing
        val text = when {
            ringing -> "Incoming call on $phone · answering here picks up on $phone"
            c.state == CallInfo.STATE_ANSWERING -> "Answering on $phone…"
            c.incoming -> "In call on $phone"
            else -> "Calling from $phone"
        }
        val open = Notifier.openApp(context, c.phoneId)
        val base = Notifier.builder(context, Notifier.CH_CALLS)
            .setContentTitle(who)
            .setContentText(text)
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setOnlyAlertOnce(true)
            .setSilent(!ringing)
            .setOngoing(true)
            .setTimeoutAfter(if (ringing) 2 * 60_000L else 4 * 3600_000L) // in case the end never arrives
            .setContentIntent(open)
        if (!ringing && c.since > 0) base.setUsesChronometer(true).setWhen(c.since).setShowWhen(true)

        val person = Person.Builder().setName(who).setImportant(true).build()
        val styled = base.setStyle(
            if (ringing) NotificationCompat.CallStyle.forIncomingCall(person, act(Msgs.CALL_DECLINE), act(Msgs.CALL_ANSWER))
            else NotificationCompat.CallStyle.forOngoingCall(person, act(Msgs.CALL_HANGUP))
        )
            // Android 12+ only posts a CallStyle with a full-screen intent (or from a foreground service). While
            // ringing it opens Orbit over the lock screen when the system allows it; silent updates never launch it.
            .setFullScreenIntent(open, true)
            .build()
        if (tryPost(context, RemoteCalls.tag(c.phoneId), styled)) return

        // Fallback: a plain high-priority notification with the same buttons.
        val plain = Notifier.builder(context, Notifier.CH_CALLS)
            .setContentTitle(if (ringing) "$phone: incoming call from $who" else "$phone: on a call with $who")
            .setContentText(text)
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setOnlyAlertOnce(true)
            .setSilent(!ringing)
            .setTimeoutAfter(if (ringing) 2 * 60_000L else 4 * 3600_000L)
            .setContentIntent(open)
        if (ringing) {
            plain.addAction(R.drawable.ic_check, "Answer", act(Msgs.CALL_ANSWER))
            plain.addAction(R.drawable.ic_close, "Decline", act(Msgs.CALL_DECLINE))
        } else plain.addAction(R.drawable.ic_close, "Hang up", act(Msgs.CALL_HANGUP))
        Notifier.post(context, RemoteCalls.tag(c.phoneId), Notifier.ID_CALL, plain.build())
    }

    @SuppressLint("MissingPermission") // Notifier.canPost checks POST_NOTIFICATIONS
    private fun tryPost(context: Context, tag: String, n: android.app.Notification): Boolean {
        if (!Notifier.canPost(context)) return true // nothing to fall back to either
        return runCatching { NotificationManagerCompat.from(context).notify(tag, Notifier.ID_CALL, n) }.isSuccess
    }
}
