// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.phonelink

import android.app.KeyguardManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationCompat
import dev.orbit.app.R
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.notify.Notifier
import dev.orbit.shared.PhoneApart
import dev.orbit.shared.PhoneTrust
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger

/**
 * "Ask" trust (PHONE-LINK 2): a notification "Galaxy wants to turn on the flashlight" with Allow / Deny. No answer
 * within 30 s = Deny. Nothing runs before the user taps Allow.
 */
object PhoneConsent {
    const val TIMEOUT_MS = 30_000L
    private val waiting = ConcurrentHashMap<Int, CompletableDeferred<Boolean>>()
    // Random start: a notification left by a killed process can't answer the new process's request with the same id
    // (FLAG_UPDATE_CURRENT would point its Allow at the new request).
    private val ids = AtomicInteger(kotlin.random.Random.nextInt(1, 1 shl 28))

    suspend fun ask(ctx: Context, from: String, what: String): Boolean {
        val app = ctx.applicationContext
        if (!Notifier.canPost(app)) return false
        val n = ids.incrementAndGet()
        val answer = CompletableDeferred<Boolean>()
        waiting[n] = answer
        val tag = "phone-consent:$n"
        val notif = Notifier.builder(app, Notifier.CH_CONFIRM)
            .setContentTitle("$from wants to $what")
            .setContentText("Allow it on this phone? No answer in 30 s means no.")
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setCategory(NotificationCompat.CATEGORY_REMINDER)
            .setAutoCancel(true)
            .setTimeoutAfter(TIMEOUT_MS)
            .setDeleteIntent(answerIntent(app, n, false))
            // Allow only once unlocked (PhoneTrust.consentAnswer); Deny works from the lock screen.
            .addAction(NotificationCompat.Action.Builder(R.drawable.ic_check, "Allow", answerIntent(app, n, true))
                .setAuthenticationRequired(true).build())
            .addAction(R.drawable.ic_close, "Deny", answerIntent(app, n, false))
            .build()
        Notifier.post(app, tag, Notifier.ID_ITEM, notif)
        return try {
            withTimeoutOrNull(TIMEOUT_MS) { answer.await() } ?: false
        } finally {
            waiting.remove(n)
            Notifier.cancel(app, tag, Notifier.ID_ITEM)
        }
    }

    internal fun answer(id: Int, allow: Boolean) {
        waiting.remove(id)?.complete(allow)
    }

    private fun answerIntent(ctx: Context, id: Int, allow: Boolean): PendingIntent {
        val i = Intent(ctx, PhoneLinkReceiver::class.java).setAction(PhoneLinkReceiver.CONSENT)
            .putExtra(PhoneLinkReceiver.EXTRA_ID, id).putExtra(PhoneLinkReceiver.EXTRA_ALLOW, allow)
        return PendingIntent.getBroadcast(ctx, id * 2 + if (allow) 1 else 0, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }
}

/** Notification buttons of the phone link (not exported): consent answers, left-behind Ring / Snooze. */
class PhoneLinkReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val app = context.applicationContext
        when (intent.action) {
            CONSENT -> {
                val locked = app.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true
                PhoneTrust.consentAnswer(intent.getBooleanExtra(EXTRA_ALLOW, false), locked)?.let { PhoneConsent.answer(intent.getIntExtra(EXTRA_ID, -1), it) }
            }
            RING -> {
                val id = intent.getStringExtra(EXTRA_PHONE) ?: return
                val pending = goAsync()
                scope.launch {
                    try { OrbitRepository.get(app).runAction(id, dev.orbit.shared.Actions.RING) } finally { pending.finish() }
                }
            }
            SNOOZE -> {
                val id = intent.getStringExtra(EXTRA_PHONE) ?: return
                PhoneStore.get(app).editApart(id) { it.copy(snoozeUntil = System.currentTimeMillis() + PhoneApart.SNOOZE_MS) }
                Notifier.cancel(app, PhoneLeftBehind.tag(id), Notifier.ID_ITEM)
            }
        }
    }

    companion object {
        const val CONSENT = "dev.orbit.PHONE_CONSENT"
        const val RING = "dev.orbit.PHONE_LB_RING"
        const val SNOOZE = "dev.orbit.PHONE_LB_SNOOZE"
        const val EXTRA_ID = "id"
        const val EXTRA_ALLOW = "allow"
        const val EXTRA_PHONE = "phone"
        private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

        fun intent(ctx: Context, action: String, phoneId: String): PendingIntent {
            val i = Intent(ctx, PhoneLinkReceiver::class.java).setAction(action).putExtra(EXTRA_PHONE, phoneId)
            return PendingIntent.getBroadcast(ctx, "$action|$phoneId".hashCode(), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        }
    }
}
