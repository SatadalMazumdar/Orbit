// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tel

import android.app.KeyguardManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.os.SystemClock
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.app.NotificationCompat
import androidx.core.net.toUri
import dev.orbit.app.data.LiveEvents
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.notify.NotifReplies
import dev.orbit.app.notify.Notifier
import dev.orbit.app.notify.OrbitNotificationListener
import dev.orbit.app.ui.GhostButton
import dev.orbit.app.ui.LogoTile
import dev.orbit.app.ui.Orbit
import dev.orbit.app.ui.OrbitTheme
import dev.orbit.app.ui.PrimaryButton
import dev.orbit.shared.CallActionBody
import dev.orbit.shared.Msg
import dev.orbit.shared.Msgs
import dev.orbit.shared.NotifActions
import dev.orbit.shared.NotificationActionBody
import dev.orbit.shared.PhoneNumbers
import dev.orbit.shared.SmsSendBody
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/**
 * Telephony consent (PROTOCOL 19.6). `sms_send` and `call_action` dial/answer run without asking only when the Msg
 * comes from a paired PC **and** its origin is "local" (typed at that PC's own dashboard) **and** no other PC relayed it
 * (`relayedBy`). Everything else asks on
 * the phone with a full-screen confirm "<PC> wants to …". Numbers must be digits with an optional leading `+`.
 */
object TelConsent {
    /** A request waiting for the user expires after this. */
    private const val TTL_MS = 2 * 60_000L

    private fun trusted(m: Msg, paired: Boolean) = paired && m.isLocalOrigin && !m.isRelayed // relayed: never the PC in `from`

    suspend fun smsSend(ctx: Context, m: Msg, b: SmsSendBody, who: String) {
        val number = PhoneNumbers.sanitize(b.address)
            ?: return Tel.alert(ctx, m.from, "SMS not sent", "Only digits and a leading + are allowed in the number")
        if (b.body.isEmpty() || b.body.length > 5000) return Tel.alert(ctx, m.from, "SMS not sent", "Empty or too long message")
        val req = b.copy(address = number)
        if (trusted(m, OrbitSettings.get(ctx).snapshot().isPaired(m.from))) {
            Sms.send(ctx, m.from, req)?.let { Tel.alert(ctx, m.from, "SMS not sent", it) }
            return
        }
        ask(ctx, Intent(ctx, ConsentActivity::class.java)
            .putExtra(EXTRA_KIND, KIND_SMS).putExtra(EXTRA_FROM, m.from).putExtra(EXTRA_WHO, who)
            .putExtra(EXTRA_NUMBER, number).putExtra(EXTRA_BODY, req.body).putExtra(EXTRA_REQUEST, req.requestId),
            m.id, "$who wants to send an SMS to $number")
    }

    suspend fun callAction(ctx: Context, m: Msg, b: CallActionBody, who: String) {
        val needsConsent = b.action == Msgs.CALL_DIAL || b.action == Msgs.CALL_ANSWER
        val req = if (b.action == Msgs.CALL_DIAL) {
            val n = PhoneNumbers.sanitize(b.number)
                ?: return Tel.alert(ctx, m.from, "Call not placed", "Only digits and a leading + are allowed in the number")
            b.copy(number = n)
        } else b
        if (!needsConsent || trusted(m, OrbitSettings.get(ctx).snapshot().isPaired(m.from))) {
            CallActions.run(ctx, m.from, req)
            return
        }
        val text = if (req.action == Msgs.CALL_DIAL) "$who wants to call ${req.number}" else "$who wants to answer the incoming call"
        ask(ctx, Intent(ctx, ConsentActivity::class.java)
            .putExtra(EXTRA_KIND, KIND_CALL).putExtra(EXTRA_FROM, m.from).putExtra(EXTRA_WHO, who)
            .putExtra(EXTRA_ACTION, req.action).putExtra(EXTRA_NUMBER, req.number).putExtra(EXTRA_CALL, req.callId),
            m.id, text)
    }

    /**
     * High-priority notification with a full-screen intent to [ConsentActivity] (heads-up when FSI isn't allowed). Also
     * used by the PC media confirm (PROTOCOL 29.5, [dev.orbit.app.medialink.MediaConsentActivity]); [noHistory] off
     * there, since that screen asks for a runtime permission / the screen-capture consent before it finishes.
     */
    internal fun ask(ctx: Context, intent: Intent, msgId: String, text: String, noHistory: Boolean = true) {
        val tag = "consent:$msgId"
        intent.putExtra(EXTRA_TAG, tag).putExtra(EXTRA_TEXT, text).putExtra(EXTRA_AT, SystemClock.elapsedRealtime())
            .setData("orbit-consent://$msgId".toUri())
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or (if (noHistory) Intent.FLAG_ACTIVITY_NO_HISTORY else 0))
        val pi = PendingIntent.getActivity(ctx, msgId.hashCode(), intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val n = Notifier.builder(ctx, Notifier.CH_CONFIRM)
            .setContentTitle("Allow?")
            .setContentText(text)
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setPriority(NotificationCompat.PRIORITY_MAX)
            .setFullScreenIntent(pi, true)
            .setContentIntent(pi)
            .setAutoCancel(true)
            .setTimeoutAfter(TTL_MS)
            .build()
        Notifier.post(ctx, tag, Notifier.ID_ITEM, n)
        LiveEvents.addConsent(LiveEvents.Consent(tag, text, intent, SystemClock.elapsedRealtime()))
    }

    internal fun expired(at: Long) = at == 0L || SystemClock.elapsedRealtime() - at > TTL_MS

    internal const val EXTRA_KIND = "kind"
    internal const val EXTRA_FROM = "from"
    internal const val EXTRA_WHO = "who"
    internal const val EXTRA_NUMBER = "number"
    internal const val EXTRA_BODY = "body"
    internal const val EXTRA_REQUEST = "request"
    internal const val EXTRA_ACTION = "action"
    internal const val EXTRA_CALL = "call"
    internal const val EXTRA_TAG = "tag"
    internal const val EXTRA_TEXT = "text"
    internal const val EXTRA_AT = "at"
    internal const val KIND_SMS = "sms"
    internal const val KIND_CALL = "call"
    /** PROTOCOL 47: a notification's reply or button ([dev.orbit.app.notify.NotifReplies]). */
    internal const val KIND_NOTIF = "notif"
    internal const val EXTRA_KEY = "key"
    internal const val EXTRA_INDEX = "index"
    internal val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
}

/** Full-screen "Desk PC wants to call +4930…" with Allow / Deny. Not exported; extras come from our own PendingIntent. */
class ConsentActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.decorView.filterTouchesWhenObscured = true // no taps through another app's overlay (tapjacking)
        val i = intent
        val tag = i.getStringExtra(TelConsent.EXTRA_TAG)
        tag?.let { Notifier.cancel(this, it, Notifier.ID_ITEM) }
        LiveEvents.removeConsent(tag)
        if (TelConsent.expired(i.getLongExtra(TelConsent.EXTRA_AT, 0L))) return finish()
        if (Build.VERSION.SDK_INT >= 27) { setShowWhenLocked(true); setTurnScreenOn(true) }
        else @Suppress("DEPRECATION") window.addFlags(WindowManager.LayoutParams.FLAG_SHOW_WHEN_LOCKED or WindowManager.LayoutParams.FLAG_TURN_SCREEN_ON)
        window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        val text = i.getStringExtra(TelConsent.EXTRA_TEXT).orEmpty()
        val preview = i.getStringExtra(TelConsent.EXTRA_BODY)
        setContent {
            OrbitTheme {
                val c = Orbit.colors
                Column(
                    Modifier.fillMaxSize().background(c.bg).padding(24.dp),
                    horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
                ) {
                    LogoTile(44.dp)
                    Spacer(Modifier.height(20.dp))
                    Text(text, style = MaterialTheme.typography.titleLarge, color = c.text, textAlign = TextAlign.Center)
                    preview?.let {
                        Spacer(Modifier.height(12.dp))
                        Text("“${it.take(300)}”", style = MaterialTheme.typography.bodyMedium, color = c.muted, textAlign = TextAlign.Center)
                    }
                    Spacer(Modifier.height(8.dp))
                    Text("Only allow this if you just asked for it.", style = MaterialTheme.typography.bodySmall, color = c.faint)
                    Spacer(Modifier.height(28.dp))
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        GhostButton("Deny", { decide(false) }, Modifier.weight(1f))
                        PrimaryButton("Allow", { decide(true) }, Modifier.weight(1f))
                    }
                }
            }
        }
    }

    private fun decide(allow: Boolean) {
        val i = intent
        val app = applicationContext
        val from = i.getStringExtra(TelConsent.EXTRA_FROM).orEmpty()
        val expired = TelConsent.expired(i.getLongExtra(TelConsent.EXTRA_AT, 0L))
        if (allow && !expired && from.isNotEmpty()) {
            val kind = i.getStringExtra(TelConsent.EXTRA_KIND)
            val number = i.getStringExtra(TelConsent.EXTRA_NUMBER)
            val type = when (kind) {
                TelConsent.KIND_SMS -> Msgs.SMS_SEND
                TelConsent.KIND_NOTIF -> Msgs.NOTIFICATION_ACTION
                else -> Msgs.CALL_ACTION
            }
            val unlockNeeded = getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true &&
                Msgs.unlockToAllow(type, i.getStringExtra(TelConsent.EXTRA_ACTION))
            if (unlockNeeded && Build.VERSION.SDK_INT >= 26) {
                // Texting or dialing on someone's behalf from a locked phone: unlock first.
                getSystemService(KeyguardManager::class.java)?.requestDismissKeyguard(this, object : KeyguardManager.KeyguardDismissCallback() {
                    override fun onDismissSucceeded() { run(app, kind, from, number, i); finish() }
                    override fun onDismissCancelled() = finish()
                    override fun onDismissError() = finish()
                })
                return
            }
            run(app, kind, from, number, i)
        } else if (from.isNotEmpty() && i.getStringExtra(TelConsent.EXTRA_KIND) == TelConsent.KIND_NOTIF) {
            TelConsent.scope.launch { NotifReplies.answer(app, from, notifRequest(i), if (expired) "The request expired" else NotifActions.ERR_DECLINED) }
        } else if (from.isNotEmpty()) {
            TelConsent.scope.launch { Tel.alert(app, from, "Declined on the phone", if (expired) "The request expired" else "The phone's user declined") }
        }
        finish()
    }

    private fun run(app: Context, kind: String?, from: String, number: String?, i: Intent) {
        TelConsent.scope.launch {
            when (kind) {
                TelConsent.KIND_SMS -> {
                    val body = i.getStringExtra(TelConsent.EXTRA_BODY).orEmpty()
                    val b = SmsSendBody(i.getStringExtra(TelConsent.EXTRA_REQUEST).orEmpty(), PhoneNumbers.sanitize(number) ?: return@launch, body)
                    Sms.send(app, from, b)?.let { Tel.alert(app, from, "SMS not sent", it) }
                }
                TelConsent.KIND_CALL -> {
                    val action = i.getStringExtra(TelConsent.EXTRA_ACTION) ?: return@launch
                    CallActions.run(app, from, CallActionBody(i.getStringExtra(TelConsent.EXTRA_CALL), action, number))
                }
                TelConsent.KIND_NOTIF -> {
                    val b = notifRequest(i)
                    NotifReplies.answer(app, from, b, OrbitNotificationListener.press(app, b))
                }
            }
        }
    }

    /** The `notification_action` this confirm is about, rebuilt from our own PendingIntent's extras. */
    private fun notifRequest(i: Intent) = NotificationActionBody(
        i.getStringExtra(TelConsent.EXTRA_REQUEST).orEmpty(), i.getStringExtra(TelConsent.EXTRA_KEY).orEmpty(),
        i.getIntExtra(TelConsent.EXTRA_INDEX, -1), i.getStringExtra(TelConsent.EXTRA_ACTION).orEmpty(), i.getStringExtra(TelConsent.EXTRA_BODY),
    )
}
