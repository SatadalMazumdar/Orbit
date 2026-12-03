// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.find

import android.Manifest
import android.annotation.SuppressLint
import android.app.PendingIntent
import android.bluetooth.BluetoothDevice
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import com.google.android.gms.location.Geofence
import com.google.android.gms.location.GeofencingEvent
import com.google.android.gms.location.GeofencingRequest
import com.google.android.gms.location.LocationServices
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.data.SettingsData
import dev.orbit.app.notify.Notifier
import dev.orbit.app.rules.HomeAway
import dev.orbit.app.sync.BluetoothCollector
import dev.orbit.app.tags.OwnTags
import dev.orbit.app.tags.TagStore
import dev.orbit.app.sync.NetworkCollector
import dev.orbit.app.sync.SyncWorker
import dev.orbit.app.sync.granted
import dev.orbit.shared.Alerts
import dev.orbit.shared.Format
import dev.orbit.shared.Geo
import dev.orbit.shared.Kinds
import dev.orbit.shared.LeftBehindSignals
import dev.orbit.shared.Location
import dev.orbit.shared.Times
import dev.orbit.shared.WifiPrint
import java.time.Instant
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.tasks.await

/**
 * Last seen + left-behind (PROTOCOL 12). On a disconnect of a tracked accessory the phone stores its own position
 * (source "disconnect"), the time and the Wi-Fi it is on (access point, fingerprint, name). With the left-behind alert
 * on, a geofence (exit, 200 m + accuracy, 2 h) around that spot does the watching: Play services batches it with other
 * fences and Orbit takes no fixes of its own. Without background location the [LeftBehindWorker] fallback polls
 * instead, and a network change ([onNetworkChanged], from OrbitService) checks at once. [LeftBehindSignals] weighs
 * the free signals before any fix: the Bluetooth link back, or the accessory now on another Orbit device (a laptop,
 * the other phone) = not left; still on that Wi-Fi = not now; off that Wi-Fi = a fix decides (without one, 15 min).
 */
object LastSeen {
    /** Kinds whose last-seen spot is recorded even when they are not shown in the list. */
    private val TRACKED = Alerts.LEFT_BEHIND_KINDS + Kinds.SPEAKER + Kinds.TAG

    suspend fun onDisconnected(context: Context, accessoryId: String, name: String, kind: String) {
        val settings = OrbitSettings.get(context)
        val s = settings.snapshot()
        val id = accessoryId
        // ---- Smart triggers (PROTOCOL 26) ---- the "Left-behind alerts" master switch gates arming
        val leftBehind = s.leftBehindActive(id, kind)
        // ---- end Smart triggers ----
        if (kind !in TRACKED && id !in s.shownBluetooth && !leftBehind) return
        val now = System.currentTimeMillis()
        val loc = Locator.current(context, "disconnect", timeoutMs = 8000)
        val wifi = WifiHere.now(context)
        settings.editMemo(id) {
            it.copy(name = name, kind = kind, location = loc ?: it.location, lastConnected = Times.formatMillis(now),
                disconnectedAt = now, wifi = wifi.bssid, wifiPrint = wifi.print, ssid = wifi.ssid, alertedAt = null)
        }
        if (!leftBehind || loc == null && !wifi.known) return
        // No fix: the Wi-Fi alone watches (network changes + the short poll).
        if (loc == null || !LeftBehindFence.add(context, id, loc)) {
            LeftBehindWorker.schedule(context, id, Alerts.LEFT_BEHIND_STEP_MS, until = now + Alerts.LEFT_BEHIND_POLL_MS)
        }
    }

    /** Back in range: clears the disconnect, un-mutes ("until next connect"), drops pending checks and the alert. */
    suspend fun onConnected(context: Context, accessoryId: String, name: String?, kind: String?) {
        val settings = OrbitSettings.get(context)
        val s = settings.snapshot()
        val id = accessoryId
        if (id !in s.memos) return // never disconnected while tracked: nothing to clear
        settings.editMemo(id) { m ->
            if (m.disconnectedAt == null && !m.muted) m
            else m.copy(name = name ?: m.name, kind = kind ?: m.kind, disconnectedAt = null, muted = false,
                lastConnected = Times.now(), wifi = null, wifiPrint = null, ssid = null)
        }
        stopWatching(context, id)
    }

    /** "They're with me": no left-behind alert until the next connect. */
    suspend fun mute(context: Context, accessoryId: String) {
        OrbitSettings.get(context).editMemo(accessoryId) { it.copy(muted = true) }
        stopWatching(context, accessoryId)
    }

    /** Drops the fence, pending checks and the alert of [accessoryId] (reconnected, muted, alert turned off). */
    suspend fun stopWatching(context: Context, accessoryId: String) {
        LeftBehindFence.remove(context, accessoryId)
        LeftBehindWorker.cancel(context, accessoryId)
        Notifier.cancel(context, LeftBehindWorker.tag(accessoryId), Notifier.ID_ITEM)
    }

    enum class Verdict { ALERTED, CLEARED, WAIT }

    /**
     * One left-behind decision for [id]. [here] is a fix already at hand (the geofence trigger's); otherwise one is
     * taken, but only once the free signals could not settle it. Once it alerted for a disconnect it stays CLEARED
     * until the next one (a later network change or poll must not raise it on every device again). Each check that
     * got as far as the signals is recorded for Settings ([LeftBehindHealth.recordCheck]).
     */
    suspend fun evaluate(ctx: Context, id: String, here: Location? = null): Verdict {
        val s = OrbitSettings.get(ctx).snapshot()
        val memo = s.memos[id] ?: return Verdict.CLEARED
        val since = memo.disconnectedAt ?: return Verdict.CLEARED // reconnected
        if (memo.alertedAt != null && memo.alertedAt >= since) return Verdict.CLEARED // already alerted this time
        val spot = memo.location
        if (spot == null && memo.wifi == null && memo.wifiPrint == null) return Verdict.CLEARED // nothing to compare with
        // ---- Smart triggers (PROTOCOL 26) ---- master switch off: no alert
        if (memo.muted || !s.leftBehindActive(id, memo.kind)) return Verdict.CLEARED
        // ---- end Smart triggers ----
        val now = System.currentTimeMillis()
        if (now - since > Alerts.LEFT_BEHIND_WINDOW_MS) return Verdict.CLEARED
        val linked = id.startsWith("bt:") && BluetoothCollector.bonded(ctx).any { it.id == id && it.connected } ||
            TagStore.get(ctx, id)?.connected == true // a plain tag back on its link (PHONE-LINK 5)
        val wifiNow = WifiHere.now(ctx)
        val name = memo.name.ifBlank { "Accessory" }
        fun signals(fix: Location?) = LeftBehindSignals.Signals(
            what = name, linked = linked,
            wifi = LeftBehindSignals.wifi(memo.wifi, memo.wifiPrint, wifiNow.bssid, wifiNow.print),
            wifiLabel = WifiHere.label(s, memo.wifiPrint, memo.ssid),
            distanceM = if (spot != null && fix != null) Geo.distanceM(spot, fix) else null,
            accuracyM = fix?.accuracyM, sinceMs = now - since,
        )
        fun record(a: LeftBehindSignals.Assessment) = LeftBehindHealth.recordCheck(ctx, name, LeftBehindHealth.outcomeOf(a.decision), a.reason)
        var a = LeftBehindSignals.decide(signals(here))
        if (a.decision == LeftBehindSignals.Decision.TOGETHER) record(a)
        if (a.definite) return Verdict.CLEARED
        if (a.decision == LeftBehindSignals.Decision.TOGETHER) return Verdict.WAIT // still on that Wi-Fi / close by

        val repo = OrbitRepository.get(ctx)
        val st = runCatching { repo.refresh() }.getOrElse { repo.state.value }
        Alerts.heldElsewhere(st.devices, id, st.selfId)?.let { by -> // with the laptop / other phone
            LeftBehindHealth.recordCheck(ctx, name, LeftBehindHealth.Outcome.TOGETHER, "Connected to ${by.name}")
            return Verdict.CLEARED
        }

        var fix = here
        if (a.needsFix && spot != null) {
            fix = Locator.current(ctx)
            if (fix != null) a = LeftBehindSignals.decide(signals(fix))
        }
        record(a)
        if (a.decision != LeftBehindSignals.Decision.LEFT_BEHIND) return Verdict.WAIT
        OrbitSettings.get(ctx).editMemo(id) { it.copy(alertedAt = now) }
        notify(ctx, id, name, since, a.reason, if (spot != null && fix != null) Geo.distanceM(spot, fix) else null, spot)
        return Verdict.ALERTED
    }

    /**
     * The phone's networks changed (OrbitService, debounced): accessories that disconnected on a Wi-Fi are checked now
     * instead of at the next geofence exit or poll; off that Wi-Fi and still unsure, the short poll follows.
     */
    suspend fun onNetworkChanged(ctx: Context) {
        val s = OrbitSettings.get(ctx).snapshot()
        val now = System.currentTimeMillis()
        val wifiNow = WifiHere.now(ctx)
        for ((id, m) in s.memos) {
            val since = m.disconnectedAt ?: continue
            if (m.wifi == null && m.wifiPrint == null) continue
            if (m.muted || !s.leftBehindActive(id, m.kind) || now - since > Alerts.LEFT_BEHIND_WINDOW_MS) continue
            runCatching {
                val left = LeftBehindSignals.wifi(m.wifi, m.wifiPrint, wifiNow.bssid, wifiNow.print) == LeftBehindSignals.Wifi.LEFT
                if (evaluate(ctx, id) == Verdict.WAIT && left) {
                    LeftBehindWorker.schedule(ctx, id, Alerts.LEFT_BEHIND_STEP_MS, until = now + Alerts.LEFT_BEHIND_POLL_MS)
                }
            }
        }
    }

    private fun notify(ctx: Context, id: String, name: String, since: Long, why: String, meters: Double?, spot: Location?) {
        val at = Format.clock(Instant.ofEpochMilli(since))
        // PROTOCOL 32: full screen with a beep on every device, answered on any one ("It's with me" mutes it here)
        LeftBehindAlert.raise(ctx, dev.orbit.shared.LeftBehindAlertBody(
            id = "acc:$id", on = true, item = name, kind = dev.orbit.shared.LeftBehindAlerts.KIND_ACCESSORY,
            place = "where it disconnected at $at" + (meters?.let { ", ${LeftBehindSignals.away(it)} away" } ?: ""),
            lat = spot?.lat, lon = spot?.lon, at = Times.now(), why = why), local = true)
    }
}

/**
 * The phone's Wi-Fi as the left-behind signals see it: the network's fingerprint (no permission needed), the access
 * point and the name (both only with location).
 */
data class WifiHere(val print: WifiPrint?, val bssid: String?, val ssid: String?) {
    val known: Boolean get() = print != null || bssid != null

    companion object {
        fun now(ctx: Context) = WifiHere(HomeAway.currentPrint(ctx), NetworkCollector.bssid(ctx), NetworkCollector.ssid(ctx))

        /** "home Wi-Fi" for one of the home networks (Settings → Home Wi-Fi), else its name; null = unnamed. */
        fun label(s: SettingsData, print: WifiPrint?, ssid: String?): String? = when {
            print != null && s.homeWifi.entries.any { it.print.matches(print) } -> "home Wi-Fi"
            !ssid.isNullOrBlank() -> ssid
            else -> null
        }
    }
}

/** Exit geofences around disconnect spots, one per accessory (request id = accessory id). */
object LeftBehindFence {
    /** Play services may batch exits this long: saves power, still early in a walk away. */
    private const val RESPONSIVE_MS = 2 * 60_000

    private fun intent(ctx: Context): PendingIntent = PendingIntent.getBroadcast(
        ctx, 0, Intent(ctx, GeofenceReceiver::class.java),
        // Mutable: Play services fills in the GeofencingEvent.
        PendingIntent.FLAG_UPDATE_CURRENT or (if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0),
    )

    /** false when no fence could be added (no fine + background location, Play services error). */
    @SuppressLint("MissingPermission") // checked below
    suspend fun add(ctx: Context, id: String, spot: Location): Boolean {
        if (!granted(ctx, Manifest.permission.ACCESS_FINE_LOCATION) || !Locator.hasBackground(ctx)) return false
        val fence = Geofence.Builder()
            .setRequestId(id)
            .setCircularRegion(spot.lat, spot.lon, Alerts.fenceRadiusM(spot))
            .setExpirationDuration(Alerts.LEFT_BEHIND_WINDOW_MS)
            .setTransitionTypes(Geofence.GEOFENCE_TRANSITION_EXIT)
            .setNotificationResponsiveness(RESPONSIVE_MS)
            .build()
        val req = GeofencingRequest.Builder().setInitialTrigger(0).addGeofence(fence).build()
        return runCatching { LocationServices.getGeofencingClient(ctx).addGeofences(req, intent(ctx)).await() }.isSuccess
    }

    suspend fun remove(ctx: Context, id: String) {
        runCatching { LocationServices.getGeofencingClient(ctx).removeGeofences(listOf(id)).await() }
    }
}

/** Geofence exits: the trigger's own fix decides, no extra location request. */
class GeofenceReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val event = GeofencingEvent.fromIntent(intent) ?: return
        if (event.hasError() || event.geofenceTransition != Geofence.GEOFENCE_TRANSITION_EXIT) return
        val ids = event.triggeringGeofences.orEmpty().map { it.requestId }
        val here = event.triggeringLocation?.let { Locator.from(it, null) }
        val app = context.applicationContext
        val pending = goAsync()
        scope.launch {
            try {
                for (id in ids) when (LastSeen.evaluate(app, id, here)) {
                    // Already outside, so the fence won't fire again: a short poll (free while on the same Wi-Fi)
                    // catches the real walk away.
                    LastSeen.Verdict.WAIT -> LeftBehindWorker.schedule(app, id, Alerts.LEFT_BEHIND_STEP_MS,
                        until = System.currentTimeMillis() + Alerts.LEFT_BEHIND_POLL_MS)
                    else -> LeftBehindFence.remove(app, id)
                }
            } finally {
                pending.finish()
            }
        }
    }

    private companion object {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    }
}

/** Fallback / follow-up check: re-enqueues itself every 5 min until the `until` time while undecided. */
class LeftBehindWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val ctx = applicationContext
        val id = inputData.getString(KEY_ID) ?: return Result.success()
        val until = inputData.getLong(KEY_UNTIL, 0L)
        if (LastSeen.evaluate(ctx, id) == LastSeen.Verdict.WAIT &&
            System.currentTimeMillis() + Alerts.LEFT_BEHIND_STEP_MS <= until) {
            schedule(ctx, id, Alerts.LEFT_BEHIND_STEP_MS, until)
        }
        return Result.success()
    }

    companion object {
        private const val KEY_ID = "id"
        private const val KEY_UNTIL = "until"
        private fun work(id: String) = "left-behind-$id"
        fun tag(id: String) = "left:$id"

        fun schedule(context: Context, id: String, delayMs: Long, until: Long) {
            val req = OneTimeWorkRequestBuilder<LeftBehindWorker>()
                .setInitialDelay(delayMs, TimeUnit.MILLISECONDS)
                .setInputData(workDataOf(KEY_ID to id, KEY_UNTIL to until))
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork(work(id), ExistingWorkPolicy.REPLACE, req)
        }

        fun cancel(context: Context, id: String) {
            WorkManager.getInstance(context).cancelUniqueWork(work(id))
        }
    }
}

/** ACL_CONNECTED / ACL_DISCONNECTED of bonded devices (manifest receiver; both are exempt from implicit-broadcast limits). */
class BluetoothReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val connected = when (intent.action) {
            BluetoothDevice.ACTION_ACL_CONNECTED -> true
            BluetoothDevice.ACTION_ACL_DISCONNECTED -> false
            else -> return
        }
        val device: BluetoothDevice = (if (Build.VERSION.SDK_INT >= 33) {
            intent.getParcelableExtra(BluetoothDevice.EXTRA_DEVICE, BluetoothDevice::class.java)
        } else {
            @Suppress("DEPRECATION") intent.getParcelableExtra(BluetoothDevice.EXTRA_DEVICE)
        }) ?: return
        if (!BluetoothCollector.hasPermission(context)) return
        val app = context.applicationContext
        val pending = goAsync()
        scope.launch {
            try {
                val id = BluetoothCollector.idOf(device)
                // this phone's plain tags: their GATT link (TagLink) reports connects and drops itself
                if (OwnTags.isPlainTag(app, id)) return@launch
                val name = BluetoothCollector.nameOf(device)
                val kind = BluetoothCollector.kindOf(device)
                // ---- Smart triggers (PROTOCOL 26) ---- accessory_state to the PCs, in parallel (fire-and-forget)
                launch { dev.orbit.app.rules.AccessoryEvents.onAcl(app, id, name, kind, connected) }
                // ---- end Smart triggers ----
                if (connected) LastSeen.onConnected(app, id, name, kind) else LastSeen.onDisconnected(app, id, name, kind)
                SyncWorker.refreshNow(app) // agents see the change soon (debounced by WorkManager KEEP)
            } finally {
                pending.finish()
            }
        }
    }

    private companion object {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    }
}
