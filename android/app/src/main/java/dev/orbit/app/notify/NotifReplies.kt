// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.notify

import android.content.Context
import android.content.Intent
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.msg.Messenger
import dev.orbit.app.tel.ConsentActivity
import dev.orbit.app.tel.TelConsent
import dev.orbit.shared.Decision
import dev.orbit.shared.Msg
import dev.orbit.shared.Msgs
import dev.orbit.shared.NotifActions
import dev.orbit.shared.NotificationActionBody
import dev.orbit.shared.NotificationActionResultBody
import dev.orbit.shared.Times

/**
 * `notification_action` on the phone (PROTOCOL 47): a paired PC replies to or presses a button of one of this phone's
 * notifications. Gated like `sms_send` (PROTOCOL 19.6): typed at a paired PC's own dashboard (origin local, not relayed)
 * → pressed at once; a paired PC otherwise → a full-screen confirm on the phone; anyone else → dropped. Every request
 * from a paired PC gets a `notification_action_result`.
 */
object NotifReplies {
    suspend fun onRequest(ctx: Context, m: Msg, b: NotificationActionBody, pairedPc: Boolean, who: String) {
        val decision = NotifActions.decide(pairedPc, m.isLocalOrigin, m.isRelayed)
        if (decision == Decision.DENY) return
        val s = OrbitSettings.get(ctx).snapshot()
        when {
            NotifActions.expired(Times.parse(m.time)?.toEpochMilli(), System.currentTimeMillis()) -> return answer(ctx, m.from, b, NotifActions.ERR_EXPIRED)
            !s.notifActions -> return answer(ctx, m.from, b, NotifActions.ERR_OFF)
            !s.sendNotifications -> return answer(ctx, m.from, b, NotifActions.ERR_SYNC_OFF)
        }
        if (decision == Decision.ALLOW) return answer(ctx, m.from, b, OrbitNotificationListener.press(ctx, b))
        // Asking: the request must still be one the phone would press, else say why now instead of asking.
        NotifActions.check(OrbitNotificationListener.offered(b.key), b)?.let { return answer(ctx, m.from, b, it) }
        val text = b.text?.trim().orEmpty()
        val what = if (text.isNotEmpty()) "$who wants to reply from this phone" else "$who wants to press “${b.title}” on a notification"
        TelConsent.ask(ctx, Intent(ctx, ConsentActivity::class.java)
            .putExtra(TelConsent.EXTRA_KIND, TelConsent.KIND_NOTIF).putExtra(TelConsent.EXTRA_FROM, m.from).putExtra(TelConsent.EXTRA_WHO, who)
            .putExtra(TelConsent.EXTRA_KEY, b.key).putExtra(TelConsent.EXTRA_INDEX, b.index).putExtra(TelConsent.EXTRA_ACTION, b.title)
            .putExtra(TelConsent.EXTRA_REQUEST, b.requestId).apply { if (text.isNotEmpty()) putExtra(TelConsent.EXTRA_BODY, text) },
            m.id, what)
    }

    /** `notification_action_result` to [to]: done when [error] is null. */
    suspend fun answer(ctx: Context, to: String, b: NotificationActionBody, error: String?) {
        val r = NotificationActionResultBody(b.requestId, b.key, error == null, error)
        runCatching { Messenger.send(ctx, Messenger.create(ctx, Msgs.NOTIFICATION_ACTION_RESULT, to, r)) }
    }
}
