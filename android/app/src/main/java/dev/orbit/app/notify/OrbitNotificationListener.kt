// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.notify

import android.app.Notification
import android.app.PendingIntent
import android.app.RemoteInput
import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.os.Build
import android.os.Bundle
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification
import androidx.core.app.NotificationManagerCompat
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.data.SettingsData
import dev.orbit.app.media.PhoneMedia
import dev.orbit.app.msg.Messenger
import dev.orbit.shared.Msgs
import dev.orbit.shared.NotifActionInfo
import dev.orbit.shared.NotifActionStore
import dev.orbit.shared.NotifActions
import dev.orbit.shared.NotificationActionBody
import dev.orbit.shared.NotificationBody
import dev.orbit.shared.NotificationKeyBody
import dev.orbit.shared.Otp
import dev.orbit.shared.ProtectedApps
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch

/**
 * Notification sync (PROTOCOL 12): sends this phone's notifications as `notification` / `notification_removed`
 * Msgs to every device, dismisses them on `notification_dismiss`, and (optional) pauses PC media on calls.
 */
class OrbitNotificationListener : NotificationListenerService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var settingsJob: Job? = null
    @Volatile private var settings: SettingsData? = null

    /** key → hash of title + text last sent (skips unchanged repeats; presence = "we sent it"). */
    private val sent = HashMap<String, Int>()
    /** Call notification keys already handled (one pause per call). */
    private val calls = HashSet<String>()
    private val labels = HashMap<String, String>()

    override fun onListenerConnected() {
        instance = this
        settingsJob?.cancel()
        settingsJob = scope.launch { OrbitSettings.get(this@OrbitNotificationListener).data.collect { settings = it } }
        PhoneMedia.start(this) // PROTOCOL 22: media sessions are visible to an enabled listener only
    }

    override fun onListenerDisconnected() {
        if (instance === this) instance = null
        settingsJob?.cancel()
        PhoneMedia.stop()
    }

    override fun onDestroy() {
        if (instance === this) { instance = null; PhoneMedia.stop() }
        scope.cancel()
        super.onDestroy()
    }

    override fun onNotificationPosted(sbn: StatusBarNotification) {
        val s = settings ?: return
        val n = sbn.notification ?: return
        if (n.category == Notification.CATEGORY_CALL && s.pauseOnCall && synchronized(calls) { calls.add(sbn.key) }) {
            scope.launch { Messenger.pauseMediaEverywhere(applicationContext) }
        }
        if (!s.sendNotifications || skip(sbn, n, s) || sensitive(sbn, n)) return forgetActions(sbn.key)

        val extras = n.extras
        var title = (extras.getCharSequence(Notification.EXTRA_TITLE_BIG) ?: extras.getCharSequence(Notification.EXTRA_TITLE))
            ?.toString().orEmpty().trim()
        var text = (extras.getCharSequence(Notification.EXTRA_BIG_TEXT) ?: extras.getCharSequence(Notification.EXTRA_TEXT))
            ?.toString().orEmpty().trim()
        if (sbn.packageName in DELIVERY_PACKAGES) { // PROTOCOL 38: order trackers often draw their own layout
            val (dt, dx) = deliveryText(n, title, text)
            title = dt; text = dx
        }
        if (title.isEmpty() && text.isEmpty()) return forgetActions(sbn.key)
        // PROTOCOL 38: a delivery app's ongoing tracking notification goes out live, with its bar if it has one.
        val live = sbn.isOngoing
        val pMax = if (live && !extras.getBoolean(Notification.EXTRA_PROGRESS_INDETERMINATE)) extras.getInt(Notification.EXTRA_PROGRESS_MAX) else 0
        val prog = if (pMax > 0) extras.getInt(Notification.EXTRA_PROGRESS).coerceIn(0, pMax) else 0
        // Title and text decided together: a code in the text under a "Verification code" title is still a code.
        val (t, x) = if (s.forwardOtp) title.take(500) to text.take(4000) else Otp.redact(title.take(500), text.take(4000))
        // PROTOCOL 47: the buttons a paired PC may press, kept here (fresh handles on every post) for notification_action
        val acts = offerActions(sbn, n, s, codeHidden = t != title.take(500) || x != text.take(4000) ||
            !s.forwardOtp && NotifActions.labelsLeakCode(title, text, n.actions.orEmpty().map { it.title?.toString().orEmpty() }))
        val sig = (title + "\u0000" + text + "\u0000" + prog + "/" + pMax + "\u0000" + acts.joinToString { it.title }).hashCode()
        synchronized(sent) {
            if (sent[sbn.key] == sig) return
            sent[sbn.key] = sig
        }
        val body = NotificationBody(sbn.key, sbn.packageName, appLabel(sbn.packageName), t, x, n.category, live, prog, pMax, acts)
        noteSent(sbn.key, sbn.packageName)
        scope.launch {
            val ctx = applicationContext
            runCatching { Messenger.send(ctx, Messenger.create(ctx, Msgs.NOTIFICATION, Msgs.ALL, body)) }
        }
    }

    override fun onNotificationRemoved(sbn: StatusBarNotification) {
        synchronized(calls) { calls.remove(sbn.key) }
        forgetActions(sbn.key)
        val wasSent = synchronized(sent) { sent.remove(sbn.key) != null }
        if (!wasSent || settings?.sendNotifications != true) return
        scope.launch {
            val ctx = applicationContext
            runCatching { Messenger.send(ctx, Messenger.create(ctx, Msgs.NOTIFICATION_REMOVED, Msgs.ALL, NotificationKeyBody(sbn.key))) }
        }
    }

    /**
     * PROTOCOL 47: [n]'s buttons a paired PC may press ([NotifActions.choose]), stored with their `Notification.Action`
     * under the key; none (and the key forgotten) when replies from PCs are off, for an app that looks like banking or
     * security, or when a one-time code was hidden from the notification.
     */
    private fun offerActions(sbn: StatusBarNotification, n: Notification, s: SettingsData, codeHidden: Boolean): List<NotifActionInfo> {
        val all = n.actions.orEmpty()
        val offered = if (all.isEmpty() || !NotifActions.offered(s.notifActions, isProtectedCached(this, sbn.packageName), codeHidden)) emptyList()
        else NotifActions.choose(all.map(::candidate))
        synchronized(actions) {
            actions.put(sbn.key, sbn.packageName, offered, all.withIndex().associate { (i, a) -> i to a }, System.currentTimeMillis())
        }
        return offered
    }

    /** A notification that isn't sent (any more) has no buttons a PC can press. */
    private fun forgetActions(key: String) { synchronized(actions) { actions.remove(key) } }

    private fun candidate(a: Notification.Action): NotifActions.Candidate {
        val inputs = a.remoteInputs.orEmpty()
        return NotifActions.Candidate(
            title = a.title?.toString().orEmpty(),
            hasIntent = a.actionIntent != null,
            freeForm = inputs.any { it.allowFreeFormInput },
            otherInput = inputs.isNotEmpty(),
            contextual = Build.VERSION.SDK_INT >= 29 && a.isContextual,
            authRequired = Build.VERSION.SDK_INT >= 31 && a.isAuthenticationRequired,
            opensActivity = Build.VERSION.SDK_INT >= 31 && a.actionIntent?.isActivity == true,
            semantic = if (Build.VERSION.SDK_INT >= 28) a.semanticAction else 0,
            activityKnown = Build.VERSION.SDK_INT >= 31,
        )
    }

    /**
     * PROTOCOL 38: the words of a delivery app's order notification. Trackers (Blinkit, Zomato, Swiggy…) often draw a
     * custom layout with little or nothing in the standard fields, so the fallbacks are the other standard fields
     * (lines, sub text, a Live Update's short critical text, the ticker) and then the text views of its own layout.
     */
    private fun deliveryText(n: Notification, title0: String, text0: String): Pair<String, String> {
        val e = n.extras
        fun cs(k: String) = e.getCharSequence(k)?.toString()?.trim().orEmpty()
        var title = title0
        val parts = LinkedHashSet<String>()
        if (text0.isNotEmpty()) parts += text0
        e.getCharSequenceArray(Notification.EXTRA_TEXT_LINES)?.forEach { it?.toString()?.trim()?.takeIf(String::isNotEmpty)?.let(parts::add) }
        listOf(Notification.EXTRA_SUB_TEXT, Notification.EXTRA_INFO_TEXT, Notification.EXTRA_SUMMARY_TEXT, "android.shortCriticalText")
            .map(::cs).filter { it.isNotEmpty() }.forEach { parts += it }
        n.tickerText?.toString()?.trim()?.takeIf { it.isNotEmpty() }?.let { parts += it }
        if (title.isEmpty() || parts.isEmpty()) {
            val views = remoteTexts(n)
            if (title.isEmpty()) views.firstOrNull()?.let { title = it }
            views.filter { it != title }.forEach { parts += it }
        }
        return title.take(500) to parts.filter { it != title }.joinToString("\n").take(4000)
    }

    /** The text views of a notification's own layout (big, else normal, else heads-up), in order; empty on any failure. */
    @Suppress("DEPRECATION")
    private fun remoteTexts(n: Notification): List<String> {
        val rv = n.bigContentView ?: n.contentView ?: n.headsUpContentView ?: return emptyList()
        return runCatching {
            val root = rv.apply(applicationContext, android.widget.FrameLayout(applicationContext))
            val out = ArrayList<String>()
            fun walk(v: android.view.View) {
                if (v.visibility != android.view.View.VISIBLE) return
                if (v is android.widget.TextView) v.text?.toString()?.trim()?.takeIf { it.isNotEmpty() && it !in out }?.let(out::add)
                if (v is android.view.ViewGroup) for (i in 0 until v.childCount) walk(v.getChildAt(i))
            }
            walk(root)
            out.take(12)
        }.getOrDefault(emptyList())
    }

    /**
     * Flagged sensitive by the app (VISIBILITY_SECRET: hidden even on a locked screen) or by the user's channel
     * setting (lock-screen visibility secret): never forwarded.
     */
    private fun sensitive(sbn: StatusBarNotification, n: Notification): Boolean {
        if (n.visibility == Notification.VISIBILITY_SECRET) return true
        if (Build.VERSION.SDK_INT < 31) return false
        val r = Ranking()
        return runCatching {
            currentRanking?.getRanking(sbn.key, r) == true && r.lockscreenVisibilityOverride == Notification.VISIBILITY_SECRET
        }.getOrDefault(false)
    }

    /** Own package, ongoing (except a delivery app's order tracking), group summaries, system UI, Tailscale, user-excluded apps. */
    private fun skip(sbn: StatusBarNotification, n: Notification, s: SettingsData): Boolean =
        sbn.packageName == packageName || sbn.isOngoing && sbn.packageName !in DELIVERY_PACKAGES ||
            n.flags and Notification.FLAG_GROUP_SUMMARY != 0 ||
            sbn.packageName in SKIP_PACKAGES || sbn.packageName in s.excludedApps

    private fun appLabel(pkg: String): String = synchronized(labels) {
        labels.getOrPut(pkg) {
            runCatching { packageManager.getApplicationLabel(packageManager.getApplicationInfo(pkg, 0)).toString() }.getOrDefault(pkg)
        }
    }

    companion object {
        private val SKIP_PACKAGES = setOf("com.android.systemui", "com.tailscale.ipn", "android")
        /** Food, grocery and parcel apps whose ongoing order tracking PCs show live (PROTOCOL 38; agent delivery_island.go). */
        val DELIVERY_PACKAGES = setOf(
            "com.application.zomato", "in.swiggy.android", "com.grofers.customerapp", "com.zeptoconsumerapp",
            "com.bigbasket.mobileapp", "com.dunzo.user", "com.done.faasos", "com.flipkart.android",
            "in.amazon.mShop.android.shopping", "com.myntra.android", "com.jio.jiomart", "com.ubercab.eats",
            "com.dd.doordash", "com.grubhub.android", "com.deliveroo.orderapp", "com.instacart.client",
            "com.global.foodpanda.android",
        )

        @Volatile private var instance: OrbitNotificationListener? = null

        /** PROTOCOL 47: key → the buttons offered to PCs and their actions (bounded, 24 h, gone with the notification). */
        private val actions = NotifActionStore<Notification.Action>()
        /** Package → [isProtected], decided once per run. */
        private val protectedApps = HashMap<String, Boolean>()

        /** The buttons offered for [key] while its notification shows (null: none, or gone). */
        fun offered(key: String) = synchronized(actions) { actions.get(key, System.currentTimeMillis())?.offered }

        private fun isProtectedCached(ctx: Context, pkg: String): Boolean =
            synchronized(protectedApps) { protectedApps[pkg] } ?: isProtected(ctx, pkg).also { synchronized(protectedApps) { protectedApps[pkg] = it } }

        /**
         * `notification_action` (PROTOCOL 47): press button [NotificationActionBody.index] of a notification this phone
         * sent and still shows, with the reply text filled into its RemoteInputs for a reply. null = done, else why not.
         */
        fun press(ctx: Context, b: NotificationActionBody): String? {
            if (instance == null) return NotifActions.ERR_NO_ACCESS
            val e = synchronized(actions) { actions.get(b.key, System.currentTimeMillis()) }
            NotifActions.check(e?.offered, b)?.let { return it }
            val info = e!!.offered.first { it.index == b.index }
            val a = e.handles[b.index] ?: return NotifActions.ERR_BUTTON
            val pi = a.actionIntent ?: return NotifActions.ERR_BUTTON
            return try {
                if (info.reply) {
                    val inputs = a.remoteInputs.orEmpty()
                    val results = Bundle().apply { inputs.filter { it.allowFreeFormInput }.forEach { putCharSequence(it.resultKey, b.text.orEmpty().trim()) } }
                    val fill = Intent().addFlags(Intent.FLAG_RECEIVER_FOREGROUND)
                    RemoteInput.addResultsToIntent(inputs, fill, results)
                    if (Build.VERSION.SDK_INT >= 28) RemoteInput.setResultsSource(fill, RemoteInput.SOURCE_FREE_FORM_INPUT)
                    pi.send(ctx, 0, fill)
                } else {
                    pi.send()
                }
                null
            } catch (_: PendingIntent.CanceledException) {
                synchronized(actions) { actions.remove(b.key) }
                NotifActions.ERR_DEAD
            } catch (_: RuntimeException) {
                NotifActions.ERR_FAILED
            }
        }

        private const val DISMISS_WINDOW_MS = 24 * 3600_000L
        /** key → (package, sent at) of notifications this phone sent in the last 24 h. */
        private val sentAt = LinkedHashMap<String, Pair<String, Long>>()

        private fun noteSent(key: String, pkg: String) = synchronized(sentAt) {
            val now = System.currentTimeMillis()
            sentAt.remove(key)
            sentAt[key] = pkg to now
            val it = sentAt.entries.iterator()
            while (it.hasNext()) { val e = it.next(); if (now - e.value.second > DISMISS_WINDOW_MS || sentAt.size > 2000) it.remove() else break }
        }

        /**
         * `notification_dismiss` (PROTOCOL 19.6): only keys this phone sent in the last 24 h, never for system apps
         * or anything that looks like security / banking / authenticator apps.
         */
        fun dismiss(key: String) {
            val l = instance ?: return
            val (pkg, at) = synchronized(sentAt) { sentAt[key] } ?: return
            if (System.currentTimeMillis() - at > DISMISS_WINDOW_MS || isProtected(l, pkg)) return
            runCatching { l.cancelNotification(key) }
        }

        private fun isProtected(ctx: Context, pkg: String): Boolean {
            if (pkg == "android" || pkg.startsWith("com.android.") || pkg in SKIP_PACKAGES) return true
            if (ProtectedApps.byName(pkg)) return true // curated finance / payment / auth packages, then name words
            val p = pkg.lowercase()
            val info = runCatching { ctx.packageManager.getApplicationInfo(pkg, 0) }.getOrNull() ?: return true
            if (info.flags and (ApplicationInfo.FLAG_SYSTEM or ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) != 0) return true
            if (Build.VERSION.SDK_INT >= 26 && info.category == ApplicationInfo.CATEGORY_PRODUCTIVITY && "auth" in p) return true
            val label = runCatching { ctx.packageManager.getApplicationLabel(info).toString().lowercase() }.getOrDefault("")
            return ProtectedApps.byName(pkg, label)
        }

        /** Whether the user granted notification access to this listener. */
        fun isEnabled(context: Context): Boolean =
            context.packageName in NotificationManagerCompat.getEnabledListenerPackages(context)
    }
}
