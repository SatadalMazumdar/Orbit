// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.demo

import android.content.BroadcastReceiver
import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.SystemClock
import dev.orbit.app.data.ActionOutcome
import dev.orbit.app.data.AgentEntry
import dev.orbit.app.data.LiveEvents
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.data.OrbitState
import dev.orbit.app.data.SecretBox
import dev.orbit.app.msg.Inbox
import dev.orbit.app.ui.UiOverrides
import dev.orbit.shared.Actions
import dev.orbit.shared.Battery
import dev.orbit.shared.CallInfo
import dev.orbit.shared.Media
import dev.orbit.shared.MediaControl
import dev.orbit.shared.CustomAction
import dev.orbit.shared.DEFAULT_PORT
import dev.orbit.shared.Device
import dev.orbit.shared.Devices
import dev.orbit.shared.Kinds
import dev.orbit.shared.Location
import dev.orbit.shared.NetInfo
import dev.orbit.shared.PendingAction
import dev.orbit.shared.Scene
import dev.orbit.shared.SceneStep
import dev.orbit.shared.Tags
import dev.orbit.shared.Times
import dev.orbit.shared.Volume
import dev.orbit.shared.WakeInfo
import kotlinx.coroutines.delay
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import java.io.File
import java.time.Instant

/*
 * DEBUG BUILDS ONLY (src/debug): fake devices and action results for product screen recordings. No network.
 *
 *   adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.DemoReceiver --es op on          # seeded, onboarding done
 *   adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.DemoReceiver --es op onboarding  # fresh: no PC paired yet
 *   adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.DemoReceiver --es op pair        # "pair" both PCs now
 *   adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.DemoReceiver --es op call|nocall # call island: Mom ringing on the Pixel
 *   (Answer / End on the island then play the v3 call states: answering → active → ended.)
 *   adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.DemoReceiver --es op off
 *
 * Survives process restarts (marker file, re-installed by [DemoInit]).
 */

private const val DESK = "pc-desk"
private const val LAPTOP = "pc-laptop"
private const val PIXEL = "android-pixel"
private const val WATCH = "acc:bt:36:00:00:00:40:D3"
// V3-API 8: Bluetooth accessories of the PCs.
private const val DESK_HEADPHONES = "acc:bt:F8:DF:15:A1:B2:C3"
private const val DESK_TAG = "acc:bt:14:00:00:00:6A:21"
private const val LAPTOP_PAD = "acc:bt:3C:00:00:00:A1:F2"
private const val BUDS = "acc:bt:38:00:00:00:0B:7F"
// PHONE-LINK 5 tags (demo): a plain Bluetooth tag in range, a Find Hub tag
private const val KEYS_TAG = "acc:bt:140000006A21"
private const val FIND_HUB_TAG = "acc:fh:6a21c47d"

private const val GAMING = "pc-gaming"
private val PC_CAPS = listOf("power", "wake", "media", "volume", "ring", "send", "remote", "notify")

private val PC_ACTIONS = listOf(
    Actions.SHUTDOWN, Actions.RESTART, Actions.SLEEP, Actions.LOCK, Actions.HIBERNATE, Actions.LOGOFF, Actions.SCREEN_OFF,
    Actions.CANCEL, Actions.MUTE, Actions.VOLUME_DOWN, Actions.VOLUME_UP, Actions.PLAY_PAUSE, Actions.PREVIOUS, Actions.NEXT,
    Actions.RING, Actions.RING_STOP, Actions.SCREEN, Actions.KEEP_AWAKE_ON, Actions.KEEP_AWAKE_OFF, Actions.VOLUME_SET,
    Actions.MUTE_ON, Actions.MUTE_OFF,
)

private val PHRASES = mapOf(
    Actions.SHUTDOWN to ("%s is shutting down" to "%s will shut down in %s"),
    Actions.RESTART to ("%s is restarting" to "%s will restart in %s"),
    Actions.SLEEP to ("%s is going to sleep" to "%s will sleep in %s"),
    Actions.HIBERNATE to ("%s is hibernating" to null),
    Actions.LOCK to ("%s is locked" to null),
    Actions.LOGOFF to ("Signing out of %s" to null),
    Actions.SCREEN_OFF to ("Screen off on %s" to null),
    Actions.CANCEL to ("Cancelled shutdown on %s" to null),
    Actions.MUTE to ("Toggled mute on %s" to null),
    Actions.VOLUME_DOWN to ("Volume down on %s" to null),
    Actions.VOLUME_UP to ("Volume up on %s" to null),
    Actions.PLAY_PAUSE to ("Play/pause on %s" to null),
    Actions.NEXT to ("Next track on %s" to null),
    Actions.PREVIOUS to ("Previous track on %s" to null),
    Actions.RING to ("Ringing %s" to null),
    Actions.RING_STOP to ("Stopped ringing %s" to null),
    Actions.WAKE to ("Magic packet sent to %s" to null),
    Actions.KEEP_AWAKE_ON to ("%s will stay awake" to null),
    Actions.KEEP_AWAKE_OFF to ("%s may sleep again" to null),
    Actions.MUTE_ON to ("Muted %s" to null),
    Actions.MUTE_OFF to ("Unmuted %s" to null),
    Actions.POWER_SAVER_ON to ("Power saver on for %s" to null),
    Actions.POWER_SAVER_OFF to ("Power saver off for %s" to null),
)

object DemoMode {
    private fun marker(ctx: Context) = File(ctx.filesDir, "demo-mode")

    fun active(ctx: Context) = marker(ctx).exists()

    fun install(ctx: Context) {
        val repo = OrbitRepository.get(ctx)
        if (repo.demo == null) repo.demo = DemoBackend(ctx.applicationContext)
        seedInbox(ctx)
    }

    suspend fun handle(ctx: Context, op: String) {
        val s = OrbitSettings.get(ctx)
        when (op) {
            "on", "onboarding" -> {
                marker(ctx).writeText("1")
                s.setPhoneName("Galaxy S24")
                s.setRunInBackground(false)
                s.setInboxSeenAt(System.currentTimeMillis() - 86_400_000L)
                if (op == "on") {
                    pairAll(s)
                    s.setQuickPins(listOf("dev:${Actions.LOCK}:$LAPTOP", "scene:goodnight", "dev:${Actions.PLAY_PAUSE}:$DESK", "dev:${Actions.RING}:$BUDS"))
                    s.setCardPins(DESK, listOf(Actions.SHUTDOWN, Actions.LOCK, Actions.SLEEP))
                    s.setOnboardingDone(true)
                } else {
                    s.editAgents { emptyList() }
                    s.setQuickPins(null)
                    s.setOnboardingDone(false)
                }
                install(ctx)
            }
            "pair" -> pairAll(s)
            "call" -> UiOverrides.calls.value = listOf(demoCall())
            "nocall" -> {
                UiOverrides.calls.value = null
                LiveEvents.setCall(null, PIXEL)
            }
            "off" -> {
                UiOverrides.calls.value = null
                marker(ctx).delete()
                OrbitRepository.get(ctx).demo = null
                s.editAgents { emptyList() }
            }
        }
        OrbitRepository.get(ctx).refresh(manual = true)
    }

    private fun demoCall() = CallInfo(
        phoneId = PIXEL, phoneName = "Pixel", callId = "demo-call", name = "Mom", number = "+91 98765 43210", incoming = true,
        state = CallInfo.STATE_RINGING, since = System.currentTimeMillis(),
    )

    private suspend fun pairAll(s: OrbitSettings) {
        val token = SecretBox.seal("demo-token")
        s.upsertAgent(AgentEntry(DESK, "Desk PC", "100.64.101.4", DEFAULT_PORT, token, Times.now()))
        s.upsertAgent(AgentEntry(LAPTOP, "Laptop", "100.64.101.9", DEFAULT_PORT, token, Times.now()))
    }

    private fun seedInbox(ctx: Context) {
        val now = System.currentTimeMillis()
        val min = 60_000L
        listOf(
            Inbox.Item("demo-alert", Inbox.ALERT, "Desk PC", "Backup finished", "Nightly backup to D:\\ completed · 12.4 GB", time = now - 190 * min, fromId = DESK),
            Inbox.Item("demo-clip", Inbox.CLIP, "Laptop", "Clipboard", "Meeting moved to 4:30 — room 3B", time = now - 75 * min, fromId = LAPTOP),
            Inbox.Item("demo-file", Inbox.FILE, "Laptop", "Q3-roadmap.pdf", "2.4 MB", mime = "application/pdf", time = now - 42 * min, fromId = LAPTOP),
            Inbox.Item("demo-link", Inbox.LINK, "Desk PC", "github.com", "https://github.com/orbit-app/orbit/releases/tag/v2.0.0",
                url = "https://github.com/orbit-app/orbit/releases/tag/v2.0.0", time = now - 18 * min, fromId = DESK),
            Inbox.Item("n:$PIXEL|slack", Inbox.NOTIFICATION, "Pixel", "Slack · #design", "Priya: new onboarding mockups are up", time = now - 6 * min, fromId = PIXEL),
            Inbox.Item("n:$PIXEL|sms", Inbox.NOTIFICATION, "Pixel", "Mom", "Dinner at 8? Bring the charger you borrowed", time = now - 2 * min, fromId = PIXEL),
        ).forEach { Inbox.add(ctx, it) }
    }
}

/** The canned devices: two PCs (when "paired") with their Bluetooth accessories, this phone with its watch + earbuds, and another phone. */
private class DemoBackend(private val ctx: Context) : OrbitRepository.Demo {
    private val pending = HashMap<String, PendingAction>()
    private val volume = hashMapOf(DESK to Volume(42), LAPTOP to Volume(30))
    private val keepAwake = HashMap<String, Boolean>()
    private val saver = HashMap<String, Boolean>()
    /** Desk PC's player; play/pause toggles it. */
    private var playing = true
    private var trackStart = System.currentTimeMillis() - 74_000L
    /** The laptop sleeps on Sleep / Shut down and wakes on Wake, so the ring drains and ignites on camera. */
    private var laptopAsleep = false
    // The other phone's controls (PHONE-LINK 3).
    private var pixelVolume = Volume(60)
    private var pixelSound = dev.orbit.shared.SoundModes.RING
    private var pixelDnd = false
    private var pixelTorch = false
    private var pixelPlaying = false
    private var pixelFix: Location? = null

    override suspend fun phoneAction(deviceId: String, req: dev.orbit.shared.ActionRequest): ActionOutcome {
        delay(500)
        when (req.action) {
            dev.orbit.shared.PhoneActions.SOUND_MODE -> pixelSound = req.mode ?: pixelSound
            dev.orbit.shared.PhoneActions.DND -> pixelDnd = req.on == true
            dev.orbit.shared.PhoneActions.TORCH -> pixelTorch = req.on == true
            dev.orbit.shared.PhoneActions.VOLUME_SET -> pixelVolume = pixelVolume.copy(level = req.value ?: 0)
            dev.orbit.shared.PhoneActions.MUTE -> pixelVolume = pixelVolume.copy(muted = req.on == true)
            dev.orbit.shared.PhoneActions.MEDIA_PLAY_PAUSE -> pixelPlaying = !pixelPlaying
            dev.orbit.shared.PhoneActions.LOCATE -> pixelFix = Location(12.9352, 77.6245, 18, Times.now(), "gps")
        }
        return ActionOutcome(true, "Pixel: ${dev.orbit.shared.PhoneActions.describe(req)}")
    }

    private fun deskMedia() = Media(
        app = "Spotify", title = "Midnight City", artist = "M83", state = if (playing) MediaControl.PLAYING else MediaControl.PAUSED,
        positionMs = (System.currentTimeMillis() - trackStart).coerceIn(0, 243_000), durationMs = 243_000, at = Times.now(),
        canPrev = true, canNext = true, canSeek = true, output = "Speakers (Realtek)",
    )

    private val scenes = listOf(
        Scene("goodnight", "Goodnight", "moon", listOf(SceneStep(DESK, Actions.SLEEP), SceneStep(LAPTOP, Actions.LOCK))),
        Scene("movie", "Movie night", "play", listOf(SceneStep(DESK, Actions.PLAY_PAUSE))),
        Scene("focus", "Focus", "lock", listOf(SceneStep(LAPTOP, Actions.MUTE_ON))),
    )

    override suspend fun state(): OrbitState {
        val s = OrbitSettings.get(ctx).snapshot()
        val selfId = OrbitSettings.get(ctx).phoneId()
        val now = Times.now()
        val ago = { sec: Long -> Times.format(Instant.now().minusSeconds(sec)) }
        val clock = System.currentTimeMillis()
        pending.entries.removeAll { (Times.parse(it.value.at)?.toEpochMilli() ?: 0) < clock }
        val pcs = listOfNotNull(
            Device(DESK, "Desk PC", Kinds.PC, "windows", "agent", agent = true, online = true, lastSeen = now, host = "100.64.101.4",
                port = DEFAULT_PORT, network = NetInfo("ethernet", lanIp = "192.168.1.20", tailscaleIp = "100.64.101.4", latencyMs = 6),
                wake = WakeInfo("24:00:00:00:9A:44", "192.168.1.255"), actions = PC_ACTIONS + "custom:steam",
                customActions = listOf(CustomAction("steam", "Open Steam")), updatedAt = now, pending = pending[DESK],
                keepAwake = keepAwake[DESK] ?: false, volume = volume[DESK], media = deskMedia(), caps = PC_CAPS, trust = "full",
                primary = if (playing) Actions.PLAY_PAUSE else Actions.LOCK).takeIf { s.isPaired(DESK) },
            Device(LAPTOP, "Laptop", Kinds.LAPTOP, "windows", "agent", agent = true, online = true, lastSeen = now, host = "100.64.101.9",
                port = DEFAULT_PORT, battery = Battery(64, charging = false), network = NetInfo("wifi", "Home-5G", 82, "192.168.1.34", "100.64.101.9", 14),
                wake = WakeInfo("28:00:00:00:22:90", "192.168.1.255"), actions = PC_ACTIONS + Actions.POWER_SAVER_ON + Actions.POWER_SAVER_OFF,
                updatedAt = now, pending = pending[LAPTOP], keepAwake = keepAwake[LAPTOP] ?: false, volume = volume[LAPTOP],
                powerSaver = saver[LAPTOP] ?: false, caps = PC_CAPS - "remote", trust = "control",
                primary = Actions.LOCK).takeIf { s.isPaired(LAPTOP) && !laptopAsleep },
            Device(LAPTOP, "Laptop", Kinds.LAPTOP, "windows", "agent", agent = true, online = false, lastSeen = ago(600), host = "100.64.101.9",
                port = DEFAULT_PORT, battery = Battery(64), wake = WakeInfo("28:00:00:00:22:90", "192.168.1.255"), caps = listOf("wake"),
                trust = "control", primary = Actions.WAKE).takeIf { s.isPaired(LAPTOP) && laptopAsleep },
            Device(GAMING, "Gaming PC", Kinds.PC, "windows", "agent", agent = true, online = false, lastSeen = ago(7200), host = "100.64.101.12",
                port = DEFAULT_PORT, wake = WakeInfo("30:00:00:00:12:AB", "192.168.1.255"), caps = listOf("wake"), primary = Actions.WAKE,
                trust = "full").takeIf { s.isPaired(DESK) },
        )
        val self = Device(selfId, s.phoneName.ifBlank { "Galaxy S24" }, Kinds.PHONE, "android", "self", online = true, lastSeen = now,
            host = "100.64.101.21", battery = Battery(92, charging = false), network = NetInfo("wifi", "Home-5G", 90, "192.168.1.41", "100.64.101.21"),
            updatedAt = now)
        val ring = listOf(Actions.RING, Actions.RING_STOP)
        val own = listOf(
            Device(WATCH, "Galaxy Watch", Kinds.WATCH, source = "accessory", online = true, lastSeen = now, parentId = selfId, connected = true,
                battery = Battery(58, charging = true, plugged = true), updatedAt = now, lastConnected = now),
            Device(BUDS, "Buds", Kinds.EARBUDS, source = "accessory", online = true, lastSeen = now, parentId = selfId, connected = true,
                battery = Battery(12), actions = ring, updatedAt = now, lastConnected = now, caps = listOf("ring"), primary = Actions.RING),
        )
        val pixel = Device(PIXEL, "Pixel", Kinds.PHONE, "android", "report", online = true, lastSeen = ago(40), host = "100.64.101.30",
            battery = Battery(81, charging = true, plugged = true), network = NetInfo("cellular", signal = 70, tailscaleIp = "100.64.101.30"),
            actions = listOf(Actions.RING, Actions.RING_STOP, "call", "sms"), updatedAt = ago(40),
            // PHONE-LINK 3: paired directly with "Let my other phones control this phone" on.
            caps = listOf("ring", "send", "calls", "media", "volume", "sound", "dnd", "torch", "locate"),
            primary = Actions.RING, volume = pixelVolume, soundMode = pixelSound, dnd = pixelDnd, dndSettable = true, torch = pixelTorch,
            media = Media(app = "YouTube Music", title = "Strobe", artist = "deadmau5", state = if (pixelPlaying) MediaControl.PLAYING else MediaControl.PAUSED,
                positionMs = 132_000, durationMs = 634_000, at = Times.now(), canPrev = true, canNext = true, canSeek = true),
            location = pixelFix)
        val ids = pcs.filter { it.online }.map { it.id }.toSet()
        val pcAccessories = listOfNotNull(
            Device(DESK_HEADPHONES, "WH-1000XM5", Kinds.HEADPHONES, source = "accessory", online = true, parentId = DESK, connected = true,
                battery = Battery(70), lastConnected = now, actions = ring, caps = listOf("ring"), primary = Actions.RING, updatedAt = now)
                .takeIf { DESK in ids },
            Device(DESK_TAG, "Keys", Kinds.TAG, source = "accessory", online = false, parentId = DESK, connected = false,
                lastConnected = ago(26 * 3600), updatedAt = now).takeIf { DESK in ids },
            Device(LAPTOP_PAD, "Xbox Wireless Controller", Kinds.CONTROLLER, source = "accessory", online = false, parentId = LAPTOP,
                connected = false, lastConnected = ago(5400), updatedAt = now,
                location = Location(12.9716, 77.6412, 40, ago(5400), "disconnect")).takeIf { pcs.any { it.id == LAPTOP } },
        )
        val hidden = s.hiddenIds
        val all = (listOf(self) + own + demoTags(selfId, now) + pcs + pcAccessories + pixel).map { if (it.id in hidden) it.copy(hidden = true) else it }
        return OrbitState(Devices.sorted(all, selfId), selfId, lastSyncAt = now, scenes = if (pcs.isEmpty()) emptyList() else scenes).withCounts()
    }

    override suspend fun action(deviceId: String, action: String, delaySec: Int, value: Int?): ActionOutcome {
        delay(450)
        val st = OrbitRepository.get(ctx).state.value
        val d = st.device(deviceId) ?: return ActionOutcome(false, "Unknown device")
        when (action) {
            Actions.PLAY_PAUSE -> playing = !playing
            Actions.NEXT, Actions.PREVIOUS -> trackStart = System.currentTimeMillis()
            Actions.WAKE -> if (deviceId == LAPTOP) laptopAsleep = false
            Actions.SLEEP -> if (deviceId == LAPTOP && delaySec == 0) laptopAsleep = true
        }
        when (action) {
            Actions.SHUTDOWN, Actions.RESTART, Actions.SLEEP -> if (delaySec > 0) {
                pending[deviceId] = PendingAction(action, Times.formatMillis(System.currentTimeMillis() + delaySec * 1000L))
            }
            Actions.CANCEL -> pending.remove(deviceId)
            Actions.VOLUME_SET -> {
                volume[deviceId] = Volume(value ?: 0, false)
                return ActionOutcome(true, "Volume on ${d.name} set to ${value ?: 0} %")
            }
            Actions.MUTE_ON, Actions.MUTE_OFF -> volume[deviceId] = (volume[deviceId] ?: Volume()).copy(muted = action == Actions.MUTE_ON)
            Actions.KEEP_AWAKE_ON, Actions.KEEP_AWAKE_OFF -> keepAwake[deviceId] = action == Actions.KEEP_AWAKE_ON
            Actions.POWER_SAVER_ON, Actions.POWER_SAVER_OFF -> saver[deviceId] = action == Actions.POWER_SAVER_ON
        }
        if (Actions.isCustom(action)) return ActionOutcome(true, "Started ${Actions.info(action, d.customActions).label} on ${d.name}")
        val (nowText, laterText) = PHRASES[action] ?: return ActionOutcome(true, "${Actions.info(action).label}: sent")
        val delayText = if (delaySec < 60) "$delaySec s" else "${(delaySec + 30) / 60} min"
        return ActionOutcome(true, if (delaySec > 0 && laterText != null) laterText.format(d.name, delayText) else nowText.format(d.name))
    }

    override suspend fun scene(sceneId: String): ActionOutcome {
        delay(700)
        val sc = scenes.firstOrNull { it.id == sceneId } ?: return ActionOutcome(false, "Scene not found")
        return ActionOutcome(true, "${sc.label}: ${sc.steps.size} of ${sc.steps.size} done")
    }
}

/** `adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.DemoReceiver --es op on` (see top of file). */
class DemoReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val pending = goAsync()
        val ctx = context.applicationContext
        val op = intent.getStringExtra("op") ?: "on"
        CoroutineScope(Dispatchers.IO).launch {
            try {
                DemoMode.handle(ctx, op)
            } finally {
                pending.finish()
            }
        }
    }
}

/** Re-installs demo mode at process start while the marker file exists (widgets, tiles, restarts). */
class DemoInit : ContentProvider() {
    override fun onCreate(): Boolean {
        val ctx = context?.applicationContext ?: return true
        if (DemoMode.active(ctx)) DemoMode.install(ctx)
        return true
    }

    override fun query(uri: Uri, p: Array<out String>?, s: String?, a: Array<out String>?, o: String?) = null
    override fun getType(uri: Uri): String? = null
    override fun insert(uri: Uri, values: ContentValues?): Uri? = null
    override fun delete(uri: Uri, s: String?, a: Array<out String>?) = 0
    override fun update(uri: Uri, v: ContentValues?, s: String?, a: Array<out String>?) = 0
}

/** PHONE-LINK 5: this phone's tags in demo mode (additive block). */
private fun demoTags(selfId: String, now: String) = listOf(
    Device(KEYS_TAG, "Keys", Kinds.TAG, source = "accessory", online = true, lastSeen = now, parentId = selfId, connected = true,
        battery = Battery(80), actions = listOf(Actions.RING, Actions.RING_STOP), caps = listOf("ring"), primary = Actions.RING,
        updatedAt = now, lastConnected = now),
    Device(FIND_HUB_TAG, "JioTag Go", Kinds.TAG, source = "accessory", online = false, parentId = selfId, connected = false,
        caps = listOf(Tags.CAP_FIND_HUB), primary = Tags.ACTION_FIND, updatedAt = now),
)
