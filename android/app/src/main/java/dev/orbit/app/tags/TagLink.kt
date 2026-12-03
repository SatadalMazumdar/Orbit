// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tags

import android.bluetooth.BluetoothManager
import android.content.Context
import android.os.Handler
import android.os.Looper
import androidx.core.app.NotificationCompat
import dev.orbit.app.R
import dev.orbit.app.find.LastSeen
import dev.orbit.app.find.Ringer
import dev.orbit.app.notify.ActionReceiver
import dev.orbit.app.notify.Notifier
import dev.orbit.app.sync.BluetoothCollector
import dev.orbit.app.sync.SyncWorker
import dev.orbit.shared.Kinds
import dev.orbit.shared.TagGatt
import dev.orbit.shared.Times
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/**
 * Links to this phone's plain Bluetooth tags (docs/PHONE-LINK.md 5). Each tag gets one background GATT link
 * (`autoConnect`: the Bluetooth stack reconnects whenever the tag is in range; Orbit holds no wake lock and never
 * scans). On Android 12+ [TagPresenceService] also wakes Orbit when an associated tag appears or leaves, which
 * re-arms the link after the process was gone. Connect → battery read + Link Loss setting, "connected"; drop →
 * "Last seen" spot and the left-behind rules of [LastSeen] (kind tag).
 *
 * Ring: Immediate Alert level 2 on the held link, or a short direct link when the background one isn't up yet;
 * level 0 stops it. At most [Ringer.MAX_MS], with a Stop notification like the earbud tone.
 */
object TagLink {
    private val held = ConcurrentHashMap<String, TagGattClient>()
    /** Direct links made for ringing while the background link wasn't up; kept until the background one takes over. */
    private val direct = ConcurrentHashMap<String, TagGattClient>()
    /** The link each ringing tag was started on. */
    private val ringing = ConcurrentHashMap<String, TagGattClient>()
    private val batteryAt = ConcurrentHashMap<String, Long>()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val main = Handler(Looper.getMainLooper())
    private var appContext: Context? = null
    private val timeout = Runnable { appContext?.let { stopAll(it) } }

    private const val DIRECT_TIMEOUT_MS = 12_000L
    private const val BATTERY_EVERY_MS = 30 * 60_000L

    /** Arms the background link of every plain tag (idempotent; called on each sync and on presence events). */
    fun watchAll(context: Context) {
        val app = context.applicationContext
        if (!BluetoothCollector.hasPermission(app)) return
        if (!bluetoothOn(app)) {
            // links die with the radio and autoConnect doesn't survive it: start over once Bluetooth is back. Not a
            // "disconnect" for Last seen / left-behind: the tag didn't move away, the radio went off.
            synchronized(held) { held.values.forEach { it.close(notify = false) }; held.clear() }
            direct.values.forEach { it.close(notify = false) }
            direct.clear()
            for (t in TagStore.all(app)) if (t.connected) TagStore.update(app, t.id) { it.copy(connected = false) }
            return
        }
        for (t in TagStore.all(app)) if (!t.findHub) watch(app, t.id)
        // battery drifts slowly: refresh it on links that are up, at most every 30 min
        val now = System.currentTimeMillis()
        for ((id, c) in held) if (c.ready && now - (batteryAt[id] ?: 0L) > BATTERY_EVERY_MS) scope.launch { readBattery(app, id, c) }
    }

    private fun bluetoothOn(app: Context): Boolean =
        runCatching { app.getSystemService(BluetoothManager::class.java)?.adapter?.isEnabled == true }.getOrDefault(false)

    fun watch(context: Context, id: String) {
        val app = context.applicationContext
        val mac = TagGatt.macOf(id) ?: return
        if (!BluetoothCollector.hasPermission(app)) return
        synchronized(held) {
            if (held.containsKey(id)) return
            val c = TagGattClient(app, mac, auto = true) { client, up -> onLink(app, id, client, up) }
            if (c.start()) held[id] = c
        }
    }

    /** CompanionDeviceService: [mac] came into range / went away. */
    fun onPresence(context: Context, mac: String, present: Boolean) {
        val app = context.applicationContext
        val id = TagGatt.accessoryId(mac) ?: return
        if (TagStore.get(app, id) == null) return
        if (present) {
            watch(app, id)
            return
        }
        // Gone: the GATT drop normally said so already; this covers a link that never came up.
        if (held[id]?.ready != true && direct[id]?.ready != true) markDown(app, id)
    }

    /** Closes everything for [id] (the tag was removed). */
    fun forget(context: Context, id: String) {
        held.remove(id)?.close(notify = false)
        direct.remove(id)?.close(notify = false)
        ringing.remove(id)
        batteryAt.remove(id)
    }

    /** Starts the alert on tag [id]; false when it can't be reached. */
    suspend fun ring(context: Context, id: String, name: String?): Boolean {
        val app = context.applicationContext
        val tag = TagStore.get(app, id) ?: return false
        val mac = TagGatt.macOf(tag.id) ?: return false
        if (!BluetoothCollector.hasPermission(app)) return false
        val link = held[tag.id]?.takeIf { it.ready } ?: direct[tag.id]?.takeIf { it.ready } ?: connectDirect(app, tag.id, mac) ?: return false
        if (!link.write(TagGatt.IMMEDIATE_ALERT, TagGatt.ALERT_LEVEL, TagGatt.alertLevel(TagGatt.ALERT_HIGH), withResponse = false)) return false
        ringing[tag.id] = link
        main.post { notifyRinging(app, name ?: tag.name) }
        return true
    }

    /** Stops tag [id] (null = every ringing tag). */
    fun stop(context: Context, id: String?) {
        val app = context.applicationContext
        val ids = if (id == null) ringing.keys.toList() else listOf(id.removePrefix("acc:"))
        for (i in ids) {
            val link = ringing.remove(i) ?: continue
            scope.launch { link.write(TagGatt.IMMEDIATE_ALERT, TagGatt.ALERT_LEVEL, TagGatt.alertLevel(TagGatt.ALERT_NONE), withResponse = false) }
        }
        if (ringing.isEmpty()) main.post {
            main.removeCallbacks(timeout)
            Notifier.cancel(app, null, Notifier.ID_ACCESSORY_RING)
        }
    }

    fun stopAll(context: Context) = stop(context, null)

    /** A short-lived direct link (connect within [DIRECT_TIMEOUT_MS]) for ringing a tag the background link hasn't reached yet. */
    private suspend fun connectDirect(app: Context, id: String, mac: String): TagGattClient? {
        val c = TagGattClient(app, mac, auto = false) { client, up -> onLink(app, id, client, up) }
        if (!c.start()) return null
        direct.put(id, c)?.close(notify = false)
        if (c.awaitReady(DIRECT_TIMEOUT_MS)) return c
        direct.remove(id, c)
        c.close(notify = false)
        return null
    }

    private fun onLink(app: Context, id: String, client: TagGattClient, up: Boolean) {
        if (up) {
            // the background link is up: a direct one isn't needed any more (unless it is ringing right now)
            if (client === held[id]) direct[id]?.takeIf { ringing[id] !== it }?.let { d -> direct.remove(id, d); d.close(notify = false) }
            scope.launch { configure(app, id, client) }
            return
        }
        ringing.remove(id, client)
        direct.remove(id, client)
        // another link to the same tag still up: still connected
        if (held[id]?.ready == true || direct[id]?.ready == true) return
        markDown(app, id)
    }

    /** Connected: state, battery, Link Loss level, clear "Last seen", tell the PCs. */
    private suspend fun configure(app: Context, id: String, c: TagGattClient) {
        val f = TagGatt.features(c.services())
        val before = TagStore.get(app, id) ?: return
        val tag = TagStore.update(app, id) {
            it.copy(connected = true, lastConnected = Times.now(), hasBattery = f.battery, hasLinkLoss = f.linkLoss)
        } ?: return
        if (f.linkLoss) {
            // off = level 0, so a cheap tag doesn't shriek every time the phone walks off unless asked to
            val level = if (tag.linkLoss) TagGatt.ALERT_HIGH else TagGatt.ALERT_NONE
            c.write(TagGatt.LINK_LOSS, TagGatt.ALERT_LEVEL, TagGatt.alertLevel(level), withResponse = true)
        }
        if (f.battery) readBattery(app, id, c)
        if (!before.connected) {
            runCatching { LastSeen.onConnected(app, id, tag.name, Kinds.TAG) }
            SyncWorker.refreshNow(app)
        }
    }

    private suspend fun readBattery(app: Context, id: String, c: TagGattClient) {
        val level = TagGatt.parseBattery(c.read(TagGatt.BATTERY, TagGatt.BATTERY_LEVEL)) ?: return
        batteryAt[id] = System.currentTimeMillis()
        TagStore.update(app, id) { it.copy(battery = level) }
    }

    private fun markDown(app: Context, id: String) {
        val was = TagStore.get(app, id) ?: return
        if (!was.connected) return
        val tag = TagStore.update(app, id) { it.copy(connected = false, lastConnected = Times.now()) } ?: return
        scope.launch {
            runCatching { LastSeen.onDisconnected(app, id, tag.name, Kinds.TAG) }
            SyncWorker.refreshNow(app)
        }
    }

    private fun notifyRinging(app: Context, name: String) {
        appContext = app
        main.removeCallbacks(timeout)
        main.postDelayed(timeout, Ringer.MAX_MS)
        val stop = Notifier.broadcast(app, ActionReceiver.STOP_ACCESSORY_RING)
        Notifier.post(app, null, Notifier.ID_ACCESSORY_RING, Notifier.builder(app, Notifier.CH_RING)
            .setContentTitle("Ringing $name")
            .setContentText("The tag is beeping")
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(stop)
            .setTimeoutAfter(Ringer.MAX_MS + 2000)
            .addAction(R.drawable.ic_ring_off, "Stop", stop)
            .build())
    }
}
