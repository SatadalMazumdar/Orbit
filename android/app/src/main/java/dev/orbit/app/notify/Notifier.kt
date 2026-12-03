// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.notify

import android.Manifest
import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import dev.orbit.app.BuildConfig
import dev.orbit.app.R
import dev.orbit.app.sync.granted
import dev.orbit.app.ui.MainActivity
import dev.orbit.shared.Palette

/** Notification channels and small helpers shared by the service, message handling and alerts. */
object Notifier {
    /** Ongoing "Orbit · 3 of 6 online" of OrbitService (low importance). */
    const val CH_SERVICE = "orbit_service"
    /** Notifications mirrored from your other phones (PROTOCOL 10 `notification`). */
    const val CH_OTHER = "other_devices"
    /** Links, texts and files sent to this phone. */
    const val CH_RECEIVED = "received"
    /** "Clipboard from Desk PC" (silent). */
    const val CH_CLIPBOARD = "clipboard"
    /** Left-behind, low battery, `alert` messages. */
    const val CH_ALERTS = "alerts"
    /** Find my phone (the sound itself is played by Ringer). */
    const val CH_RING = "ring"
    /** Upload / download progress (silent). */
    const val CH_TRANSFER = "transfer"
    /** Calls ringing on your other phone (PROTOCOL 14 `call`). */
    const val CH_CALLS = "calls"
    /** "Desk PC wants to send an SMS…" (PROTOCOL 19.6 consent, full-screen). */
    const val CH_CONFIRM = "confirm"
    /** "Orbit 2.4.0 is ready — tap to install" (PROTOCOL 21.3). */
    private const val CH_UPDATES = "updates" // removed in 4.7 (no self-updater)
    /** "Playing on Desk PC" with controls (docs/SYNC.md: phones show other devices' media; low, no sound). */
    const val CH_OTHER_MEDIA = "other_media"
    // --- calendar/timers/focus (PROTOCOL 25) ---
    /** Running / paused timers with a countdown (PROTOCOL 25.2; low, no sound). */
    const val CH_TIMERS = "timers"
    /** "Time's up" / "Break time" / "Back to focus" (with sound; counts as an alarm so focus' DND lets it through). */
    const val CH_TIMER_ALERTS = "timer_alerts"
    // --- end calendar/timers/focus ---
    /** PROTOCOL 32: full-screen left-behind alerts (silent channel: [dev.orbit.app.find.LeftBehindAlert] beeps itself). */
    const val CH_LEFT_BEHIND = "left_behind"
    /** "Orbit is using your mic for Desk PC" and the other running PC media links (PROTOCOL 29.5; low, no sound). */
    const val CH_LINKS = "media_links"
    /** ONBOARDING 3: "Pair with DESK?" offered by a PC over Tailscale while Orbit isn't open (high, Pair / Ignore). */
    const val CH_PAIR = "pair_offers"

    // Fixed notification ids; tags separate the per-item ones.
    const val ID_SERVICE = 1
    const val ID_RING = 2
    const val ID_ACCESSORY_RING = 3
    const val ID_TRANSFER = 4
    const val ID_CALL = 5
    const val ID_UPDATE = 6
    const val ID_OTHER_MEDIA = 7
    const val ID_PAIR_OFFER = 8
    const val ID_ITEM = 10
    /** PROTOCOL 29.5: one per running link (mic, listen, speakers, camera). */
    const val ID_LINK_MIC = 21
    const val ID_LINK_LISTEN = 22
    const val ID_LINK_SPEAKERS = 23
    const val ID_LINK_CAMERA = 24

    fun createChannels(context: Context) {
        val nm = context.getSystemService(NotificationManager::class.java) ?: return
        fun ch(id: String, name: String, importance: Int, desc: String, silent: Boolean = false) =
            NotificationChannel(id, name, importance).apply {
                description = desc
                if (silent) setSound(null, null)
                setShowBadge(id != CH_SERVICE && id != CH_TRANSFER && id != CH_OTHER_MEDIA)
            }
        nm.createNotificationChannels(listOf(
            ch(CH_SERVICE, "Background connection", NotificationManager.IMPORTANCE_LOW,
                "Keeps Orbit connected so messages, rings and files arrive. Safe to hide.", silent = true),
            ch(CH_OTHER, "Other devices", NotificationManager.IMPORTANCE_DEFAULT, "Notifications from your other phones"),
            ch(CH_RECEIVED, "Received", NotificationManager.IMPORTANCE_DEFAULT, "Links, text and files sent to this phone"),
            ch(CH_CLIPBOARD, "Clipboard", NotificationManager.IMPORTANCE_LOW, "Clipboard received from another device", silent = true),
            ch(CH_ALERTS, "Alerts", NotificationManager.IMPORTANCE_HIGH, "Left-behind accessories and low battery"),
            ch(CH_RING, "Find my phone", NotificationManager.IMPORTANCE_HIGH, "Shown while this phone is ringing", silent = true),
            ch(CH_CALLS, "Calls on other phones", NotificationManager.IMPORTANCE_HIGH, "Answer or decline calls ringing on your other phone"),
            ch(CH_CONFIRM, "Requests to confirm", NotificationManager.IMPORTANCE_HIGH, "SMS and calls another device asks this phone to make"),
            ch(CH_OTHER_MEDIA, "Media on other devices", NotificationManager.IMPORTANCE_LOW,
                "What your PCs and other phones play, with controls", silent = true),
            ch(CH_TRANSFER, "File transfers", NotificationManager.IMPORTANCE_LOW, "Upload and download progress", silent = true),
        ))
        // Orbit up to 4.6 updated itself and had an "App updates" channel: gone.
        nm.deleteNotificationChannel(CH_UPDATES)
        // --- calendar/timers/focus (PROTOCOL 25) ---
        nm.createNotificationChannels(listOf(
            ch(CH_TIMERS, "Timers", NotificationManager.IMPORTANCE_LOW, "Running timers and Pomodoros from your devices", silent = true)
                .apply { setShowBadge(false) },
            ch(CH_TIMER_ALERTS, "Timer alerts", NotificationManager.IMPORTANCE_HIGH, "Time's up, break time and back to focus").apply {
                setSound(android.media.RingtoneManager.getDefaultUri(android.media.RingtoneManager.TYPE_NOTIFICATION),
                    android.media.AudioAttributes.Builder().setUsage(android.media.AudioAttributes.USAGE_ALARM)
                        .setContentType(android.media.AudioAttributes.CONTENT_TYPE_SONIFICATION).build())
            },
        ))
        // --- end calendar/timers/focus ---
        nm.createNotificationChannel(
            ch(CH_LEFT_BEHIND, "Left-behind alerts", NotificationManager.IMPORTANCE_HIGH,
                "Full screen with a beep when something is left behind, on every device", silent = true)
                .apply { enableVibration(false); setBypassDnd(true) },
        )
        nm.createNotificationChannel(
            ch(CH_LINKS, "PC media", NotificationManager.IMPORTANCE_LOW,
                "Shown while your mic, camera or audio is linked with a PC, with Stop", silent = true),
        )
        nm.createNotificationChannel(
            ch(CH_PAIR, "Pairing requests", NotificationManager.IMPORTANCE_HIGH, "A PC on your tailnet asks to pair with this phone"),
        )
    }

    fun canPost(context: Context): Boolean =
        (Build.VERSION.SDK_INT < 33 || granted(context, Manifest.permission.POST_NOTIFICATIONS)) &&
            NotificationManagerCompat.from(context).areNotificationsEnabled()

    @SuppressLint("MissingPermission") // checked by canPost
    fun post(context: Context, tag: String?, id: Int, n: Notification) {
        if (!canPost(context)) return
        runCatching { NotificationManagerCompat.from(context).notify(tag, id, n) }
    }

    fun cancel(context: Context, tag: String?, id: Int) = NotificationManagerCompat.from(context).cancel(tag, id)

    /** Builder with the Orbit glyph and accent color. */
    fun builder(context: Context, channel: String): NotificationCompat.Builder =
        NotificationCompat.Builder(context, channel)
            .setSmallIcon(R.drawable.ic_orbit)
            .setColor(Palette.Light.ACCENT)

    // Request codes are derived from the content so distinct notifications keep distinct PendingIntents.

    /** Opens the app (on [deviceId]'s sheet when given). */
    fun openApp(context: Context, deviceId: String? = null): PendingIntent {
        val i = Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        deviceId?.let { i.putExtra(MainActivity.EXTRA_DEVICE, it) }
        return PendingIntent.getActivity(context, deviceId?.hashCode() ?: 0, i,
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /**
     * ACTION_VIEW of [uri]. Links and maps ([mime] null) get no URI grant flags; received files ([mime] set) grant
     * read access to our own saved copy only.
     */
    fun view(context: Context, uri: Uri, mime: String? = null): PendingIntent {
        val i = Intent(Intent.ACTION_VIEW).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (mime != null) i.setDataAndType(uri, mime).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        else i.setData(uri).addCategory(Intent.CATEGORY_BROWSABLE)
        return PendingIntent.getActivity(context, "$uri|$mime".hashCode(), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** The system Downloads list (received files that are never opened directly). */
    fun openDownloads(context: Context): PendingIntent {
        val i = Intent(android.app.DownloadManager.ACTION_VIEW_DOWNLOADS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        return PendingIntent.getActivity(context, 7, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** Broadcast to [ActionReceiver] ([action] + extras). */
    fun broadcast(context: Context, action: String, extras: Map<String, String> = emptyMap()): PendingIntent {
        val i = Intent(context, ActionReceiver::class.java).setAction(action)
        extras.forEach { (k, v) -> i.putExtra(k, v) }
        return PendingIntent.getBroadcast(context, "$action|$extras".hashCode(), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }
}
