// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.app.ActivityCompat
import androidx.core.net.toUri
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.orbit.app.R
import dev.orbit.app.calendar.PhoneCalendar
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.find.LeftBehindHealth
import dev.orbit.app.find.Locator
import dev.orbit.app.medialink.ScreenshotWatcher
import dev.orbit.app.notify.Notifier
import dev.orbit.app.notify.OrbitNotificationListener
import dev.orbit.app.phonelink.PhoneControls
import dev.orbit.app.service.OrbitService
import dev.orbit.app.sync.BluetoothCollector
import dev.orbit.app.sync.granted
import dev.orbit.app.tel.Tel
import dev.orbit.shared.ApiResult
import dev.orbit.shared.MediaLinks
import dev.orbit.shared.PermPlan
import dev.orbit.shared.PhoneLinkCaps
import dev.orbit.shared.PhoneTrust
import kotlinx.coroutines.launch

// Settings → Permissions: every permission and special access Orbit uses, grouped, each with its live state (re-read
// on resume), what it's for and a Grant button that does the right thing (the runtime prompt, or the exact system
// page; App info once Android stops asking). "Grant all" walks every missing one (:shared PermPlan: runtime ones in
// one prompt, background location alone after location, then the special pages one at a time). Below: what each
// paired PC lets this phone do there (read-only, set on the PC) and what this phone lets each PC / phone do here.
// The per-feature rows elsewhere in Settings stay; they ask for the same permissions in context.

/** One row of the Permissions screen. [perms]: the runtime permissions it asks for (empty = a system page). */
internal data class PermEntry(
    val id: String,
    val group: String,
    val title: String,
    val why: String,
    val icon: Int,
    val granted: Boolean,
    val perms: List<String> = emptyList(),
    val after: String? = null,
    val alone: Boolean = false,
) {
    val kind: PermPlan.Kind get() = if (perms.isEmpty()) PermPlan.Kind.SPECIAL else PermPlan.Kind.RUNTIME
    val plan: PermPlan.Item get() = PermPlan.Item(id, kind, granted, perms, after, alone)
}

private const val G_ESSENTIALS = "Essentials"
private const val G_CALLS = "Calls & SMS"
private const val G_ALERTS = "Notifications & alerts"
private const val G_LOCATION = "Location"
private const val G_BLUETOOTH = "Bluetooth"
private const val G_MEDIA = "Microphone, camera & photos"
private const val G_PEOPLE = "Contacts & calendar"

@SuppressLint("InlinedApi") private const val NOTIF = Manifest.permission.POST_NOTIFICATIONS
@SuppressLint("InlinedApi") private const val BT = Manifest.permission.BLUETOOTH_CONNECT
@SuppressLint("InlinedApi") private const val BG_LOCATION = Manifest.permission.ACCESS_BACKGROUND_LOCATION

/** Every permission / special access that applies on this phone and Android version, with its current state. */
internal fun permissionEntries(context: Context): List<PermEntry> = buildList {
    val notifRuntime = Build.VERSION.SDK_INT >= 33 && !granted(context, NOTIF)
    add(PermEntry("notifications", G_ESSENTIALS, "Notifications", "Rings, received files and links, calls and confirmations",
        R.drawable.ic_bell, Notifier.canPost(context), if (notifRuntime) listOf(NOTIF) else emptyList()))
    add(PermEntry("battery", G_ESSENTIALS, "Unrestricted battery", "Find my phone and sends arrive while the phone sleeps",
        R.drawable.ic_battery, context.getSystemService(PowerManager::class.java)?.isIgnoringBatteryOptimizations(context.packageName) == true))

    if (Tel.hasFeature(context)) {
        add(PermEntry("sms", G_CALLS, "SMS", "Read, receive and send texts from your PCs", R.drawable.ic_send,
            Tel.allGranted(context, Tel.SMS_PERMISSIONS), Tel.SMS_PERMISSIONS.toList()))
        add(PermEntry("phone", G_CALLS, "Phone", "Call state, and placing calls from your PCs", R.drawable.ic_phone,
            Tel.allGranted(context, Tel.PHONE_PERMISSIONS), Tel.PHONE_PERMISSIONS.toList()))
        add(PermEntry("answer", G_CALLS, "Answer calls", "Answer, decline and hang up from a PC or another phone", R.drawable.ic_phone,
            granted(context, Tel.ANSWER), listOf(Tel.ANSWER)))
        add(PermEntry("call_log", G_CALLS, "Call log", "The caller's number while it rings", R.drawable.ic_phone,
            granted(context, Tel.CALL_LOG), listOf(Tel.CALL_LOG)))
    }

    add(PermEntry("listener", G_ALERTS, "Notification access", "Send notifications to your PCs, control what's playing, pause on calls",
        R.drawable.ic_key, OrbitNotificationListener.isEnabled(context)))
    if (Build.VERSION.SDK_INT >= 34) add(PermEntry("full_screen", G_ALERTS, "Full-screen alerts",
        "Left-behind alerts, calls and SMS confirmations over the lock screen", R.drawable.ic_bell, LeftBehindHealth.fullScreenAllowed(context)))
    add(PermEntry("dnd", G_ALERTS, "Do Not Disturb access", "Sync Do Not Disturb; Silent from your other phone",
        R.drawable.ic_bell_off, PhoneControls.dndAccess(context)))

    add(PermEntry("location", G_LOCATION, "Location", "Wi-Fi name, where earbuds were left behind, Locate",
        R.drawable.ic_map_pin, Locator.hasPermission(context),
        listOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION)))
    if (Build.VERSION.SDK_INT >= 29) add(PermEntry("bg_location", G_LOCATION, "Location all the time",
        "Left-behind alerts and Locate with Orbit closed (choose “Allow all the time”)", R.drawable.ic_radar,
        Locator.hasBackground(context), listOf(BG_LOCATION), after = "location", alone = true))

    if (Build.VERSION.SDK_INT >= 31) add(PermEntry("bluetooth", G_BLUETOOTH, "Nearby devices",
        "Earbud and watch battery, left-behind alerts, Bluetooth tags", R.drawable.ic_bluetooth,
        BluetoothCollector.hasPermission(context), listOf(BT)))

    add(PermEntry("mic", G_MEDIA, "Microphone", "Use this phone as a PC microphone", R.drawable.ic_mic,
        granted(context, Manifest.permission.RECORD_AUDIO), listOf(Manifest.permission.RECORD_AUDIO)))
    add(PermEntry("camera", G_MEDIA, "Camera", "When a PC asks to use this phone's camera", R.drawable.ic_camera,
        granted(context, Manifest.permission.CAMERA), listOf(Manifest.permission.CAMERA)))
    add(PermEntry("photos", G_MEDIA, "Photos", "Send new screenshots, and browse your photos from your PCs", R.drawable.ic_file,
        ScreenshotWatcher.hasPermission(context), listOf(ScreenshotWatcher.permission)))
    // PROTOCOL 45: videos too, for "Share photos with"
    if (Build.VERSION.SDK_INT >= 33) add(PermEntry("videos", G_MEDIA, "Videos", "Browse your videos from your PCs", R.drawable.ic_file,
        granted(context, Manifest.permission.READ_MEDIA_VIDEO), listOf(Manifest.permission.READ_MEDIA_VIDEO)))

    add(PermEntry("contacts", G_PEOPLE, "Contacts", "Caller names, and “call mom” from a PC's palette", R.drawable.ic_phone,
        granted(context, Tel.CONTACTS), listOf(Tel.CONTACTS)))
    add(PermEntry("calendar", G_PEOPLE, "Calendar", "Your next meetings on your PCs", R.drawable.ic_bell,
        PhoneCalendar.hasPermission(context), listOf(Manifest.permission.READ_CALENDAR)))

}

/** Opens the system page of special access [id]. */
private fun openSpecial(context: Context, id: String) {
    fun open(i: Intent) = runCatching { context.startActivity(i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.isSuccess
    when (id) {
        "notifications" -> openNotificationSettings(context)
        "battery" -> requestUnrestricted(context)
        "listener" -> openListenerSettings(context)
        "full_screen" -> LeftBehindHealth.open(context, LeftBehindHealth.Fix.FULL_SCREEN)
        "dnd" -> if (!open(Intent(Settings.ACTION_NOTIFICATION_POLICY_ACCESS_SETTINGS))) openAppInfo(context)
        else -> openAppInfo(context)
    }
}

/**
 * Asking for one permission row, shared by the Permissions screen and onboarding's checklist (ONBOARDING 4). Special
 * access opens its system page; a runtime permission Android no longer prompts for goes to App info.
 *
 * "Blocked" (Android no longer shows its prompt) is only known from a request's result: denied with no rationale
 * after a denial that had one (the second "Don't allow"), or twice in a row (the first may be a dismissed prompt).
 * Persisted per permission: perm_denied:<id> = one such result, perm_blocked:<id> = send to App info.
 */
internal class PermAsker(
    private val context: Context, private val activity: Activity?, private val prefs: UiPrefs,
    /** Location, notification access, SMS and calls show their prominent disclosure first (Disclosure.kt). */
    val gate: DisclosureGate,
) {
    /** id → rationale shown before asking. */
    private var asking by mutableStateOf(mapOf<String, Boolean>())

    fun rationale(e: PermEntry) = activity != null &&
        e.perms.any { !granted(context, it) && ActivityCompat.shouldShowRequestPermissionRationale(activity, it) }

    fun ask(list: List<PermEntry>) { asking = asking + list.associate { it.id to rationale(it) } }

    /** After a request came back: record refusals (see the class comment). */
    fun noteResults() {
        if (activity == null) { asking = emptyMap(); return }
        val now = permissionEntries(context).associateBy { it.id }
        asking.forEach { (id, before) ->
            val e = now[id] ?: return@forEach
            when {
                e.granted || rationale(e) -> { prefs.clearFlag("perm_denied:$id"); prefs.clearFlag("perm_blocked:$id") }
                before || prefs.flag("perm_denied:$id") -> prefs.setFlag("perm_blocked:$id")
                else -> prefs.setFlag("perm_denied:$id")
            }
        }
        asking = emptyMap()
    }

    /** Grant / Open / Allow on row [e]; runtime permissions go through [launch] (a RequestMultiplePermissions launcher). */
    fun grant(e: PermEntry, launch: (Array<String>) -> Unit) {
        if (e.kind == PermPlan.Kind.SPECIAL) return openPage(e.id)
        gate.request(e.perms.toTypedArray()) { ok ->
            if (ok.isEmpty()) return@request // "Not now" on the disclosure: nothing asked, nothing recorded
            // A request came back refused without its prompt ("Don't ask again", or a restricted setting): App info.
            val blocked = prefs.flag("perm_blocked:${e.id}") && !rationale(e)
            prefs.setFlag("perm_asked:${e.id}")
            if (blocked && e.id != "bg_location") openAppInfo(context)
            else { ask(listOf(e)); launch(ok) }
        }
    }

    /** The system page of special access [id]; notification access after its disclosure ([declined] on "Not now"). */
    fun openPage(id: String, declined: () -> Unit = {}) =
        if (id == "listener") gate.openNotificationAccess(declined) else openSpecial(context, id)
}

@Composable
internal fun rememberPermAsker(): PermAsker {
    val context = LocalContext.current
    val activity = LocalActivity.current
    val gate = rememberDisclosureGate()
    return remember(activity) { PermAsker(context, activity, UiPrefs.get(context), gate) }
}

/** A permission changed: report it and (re)start what depends on it. */
internal fun permissionsChanged(context: Context, vm: MainViewModel) {
    vm.refresh() // report Bluetooth, telephony …
    OrbitService.ensureRunning(context) // the call watcher
    ScreenshotWatcher.permissionChanged(context)
    PhoneCalendar.permissionChanged(context)
}

/** "4 of 15 allowed" style summary for the Settings row. */
@Composable
internal fun rememberPermissionSummary(): Pair<Int, Int> {
    val context = LocalContext.current
    val tick = rememberResumeTick()
    return remember(tick) { permissionEntries(context).let { l -> l.count { it.granted } to l.size } }
}

/** Full-screen Permissions over whatever opened it (onboarding, Quick start). */
@Composable
fun PermissionsDialog(vm: MainViewModel, onDismiss: () -> Unit) {
    Dialog(onDismiss, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        PermissionsScreen(vm, onDismiss)
    }
}

@Composable
fun PermissionsScreen(vm: MainViewModel, onBack: () -> Unit) {
    val c = Orbit.colors
    val context = LocalContext.current
    val prefs = remember { UiPrefs.get(context) }
    var tick by remember { mutableIntStateOf(0) }
    val resume = rememberResumeTick()
    val entries = remember(tick, resume) { permissionEntries(context) }
    val plan = entries.map { it.plan }
    val toast by vm.toast.collectAsStateWithLifecycle()

    // Grant all: ids asked during this walk (a refusal isn't asked again), and the special page waiting for the user.
    var walking by rememberSaveable { mutableStateOf(false) }
    var tried by rememberSaveable { mutableStateOf(listOf<String>()) }
    var pendingPage by rememberSaveable { mutableStateOf<String?>(null) }

    val asker = rememberPermAsker()

    val afterGrant: () -> Unit = {
        asker.noteResults()
        tick++
        permissionsChanged(context, vm)
    }
    var walkNext: () -> Unit = {}
    val single = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { afterGrant() }
    val walkLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        afterGrant()
        walkNext()
    }
    walkNext = {
        val list = permissionEntries(context).map { it.plan }
        when (val s = PermPlan.next(list, tried.toSet())) {
            null -> {
                walking = false; pendingPage = null; tried = emptyList()
                val left = PermPlan.missing(list)
                vm.toast(if (left == 0) "Everything is allowed" else "$left not allowed · tap Grant to try again", left == 0)
            }
            is PermPlan.Step.Runtime -> {
                tried = tried + s.ids
                // Sensitive groups show their disclosure first; "Not now" drops them from this prompt (an empty
                // prompt comes straight back, so the walk goes on).
                asker.gate.request(s.perms.toTypedArray()) { ok ->
                    val asked = permissionEntries(context).filter { it.id in s.ids && it.perms.any { p -> p in ok } }
                    asked.forEach { prefs.setFlag("perm_asked:${it.id}") }
                    asker.ask(asked)
                    walkLauncher.launch(ok)
                }
            }
            // A system page: say which one is next and let the user open it (one at a time).
            is PermPlan.Step.Special -> pendingPage = s.id
        }
    }
    // Back from a special page: its state is re-read; move on.
    LaunchedEffect(resume) {
        val p = pendingPage
        if (walking && p != null && p in tried) { pendingPage = null; walkNext() }
    }

    val grant: (PermEntry) -> Unit = { e -> asker.grant(e) { single.launch(it) } }

    BackHandler { if (walking) { walking = false; pendingPage = null; tried = emptyList() } else onBack() }

    Box(Modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            val allowed = entries.count { it.granted }
            ScreenHeader("Permissions", "$allowed of ${entries.size} allowed", onBack = onBack)
            LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 0.dp, bottom = 48.dp),
            ) {
                item(key = "all") {
                    val left = PermPlan.missing(plan)
                    Panel {
                        val page = pendingPage?.let { id -> entries.firstOrNull { it.id == id } }
                        when {
                            walking && page != null -> {
                                SettingRow("Next: ${page.title}", "Orbit opens the system page. Turn Orbit on there, then come back.", icon = page.icon)
                                Row(Modifier.fillMaxWidth().padding(12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    PrimaryButton("Open", {
                                        tried = tried + page.id
                                        asker.openPage(page.id) { pendingPage = null; walkNext() }
                                    }, Modifier.weight(1f))
                                    GhostButton("Skip", { tried = tried + page.id; pendingPage = null; walkNext() }, Modifier.weight(1f))
                                }
                                Row(Modifier.padding(start = 4.dp, bottom = 4.dp)) {
                                    TextBtn("Stop", { walking = false; pendingPage = null; tried = emptyList() }, c.muted)
                                }
                            }
                            left == 0 -> SettingRow("Everything is allowed", "Orbit can do all it does on this phone", icon = R.drawable.ic_check)
                            else -> {
                                SettingRow("Grant all", "$left to allow · asks for each in turn; skip what you don't use", icon = R.drawable.ic_key)
                                Row(Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 12.dp)) {
                                    PrimaryButton("Grant all", { walking = true; tried = emptyList(); walkNext() }, Modifier.fillMaxWidth(), busy = walking)
                                }
                            }
                        }
                    }
                    if (Build.VERSION.SDK_INT >= 33) Hint("SMS, call log or notification access refused without asking? Sideloaded apps need App info → ⋮ → Allow restricted settings first.")
                }
                entries.groupBy { it.group }.forEach { (group, rows) ->
                    item(key = "g:$group") {
                        Column {
                            SectionLabel(group)
                            Panel {
                                rows.forEachIndexed { i, e ->
                                    if (i > 0) Divider()
                                    val waiting = e.after?.let { a -> entries.firstOrNull { it.id == a }?.granted == false } == true
                                    SettingRow(
                                        e.title, if (e.granted) e.why else if (waiting) "Allow ${entries.first { it.id == e.after }.title} first" else e.why,
                                        icon = e.icon, subtitleColor = c.muted,
                                    ) {
                                        when {
                                            e.granted -> Tag("Allowed", c.live)
                                            waiting -> Tag("Off", c.muted)
                                            else -> TextBtn(if (e.kind == PermPlan.Kind.SPECIAL) "Open" else "Grant", { grant(e) })
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
                item(key = "devices") { DevicePermissions(vm) }
                item(key = "end") {
                    Column {
                        Spacer(Modifier.height(8.dp))
                        Panel { SettingRow("App info", "Everything Android lists for Orbit", { openAppInfo(context) }, icon = R.drawable.ic_settings) }
                        Spacer(Modifier.navigationBarsPadding())
                    }
                }
            }
        }
        ToastHost(toast, Modifier.align(Alignment.BottomCenter).navigationBarsPadding())
    }
}

/**
 * "PC and phone permissions": per paired PC what it lets this phone do there (PROTOCOL 19.5 `mic`, `listen`, `media`:
 * allow / ask / deny, read from `GET /api/phone/link`, changed in Orbit on that PC) and the mic / camera "Always allow"
 * this phone gave it (revocable); per paired phone its trust level here.
 */
@Composable
private fun DevicePermissions(vm: MainViewModel) {
    val c = Orbit.colors
    val context = LocalContext.current
    val settings by remember { OrbitSettings.get(context).data }.collectAsStateWithLifecycle(null)
    val phones by vm.phoneStore.data.collectAsStateWithLifecycle()
    val state by vm.state.collectAsStateWithLifecycle()
    val repo = remember { OrbitRepository.get(context) }
    val caps = remember { mutableStateMapOf<String, PhoneLinkCaps?>() }
    // PCs whose answer failed (an older agent without the endpoint, or gone offline mid-call): said, not "Checking…".
    val failed = remember { mutableStateMapOf<String, Boolean>() }
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    val s = settings ?: return
    if (s.agents.isEmpty() && phones.phones.isEmpty()) return
    val online = s.agents.filter { state.device(it.id)?.online == true }.map { it.id }
    LaunchedEffect(online) {
        online.forEach { id ->
            if (caps[id] != null) return@forEach
            when (val r = repo.callAgentById(id, 4000) { phoneLink() }) {
                is ApiResult.Ok -> { caps[id] = r.value; failed.remove(id) }
                is ApiResult.Err -> failed[id] = true
            }
        }
    }
    Column {
        SectionLabel("PC and phone permissions")
        Panel {
            s.agents.forEachIndexed { i, a ->
                if (i > 0) Divider()
                val k = caps[a.id]
                val there = if (k == null) {
                    when {
                        a.id !in online -> "Offline · open it to see what ${a.name} allows"
                        failed[a.id] == true -> "Couldn't read · ${a.name} may need an Orbit update"
                        else -> "Checking…"
                    }
                } else listOf("mic" to "Microphone", "listen" to "Listen", "media" to "Media & speakers")
                    .joinToString(" · ") { (p, label) -> "$label: " + PermPlan.pcPermLabel(k.perms[p]).lowercase() }
                SettingRow(a.name, "On ${a.name}: $there", icon = R.drawable.ic_pc)
                listOf(MediaLinks.MIC, MediaLinks.CAMERA).forEach { kind ->
                    val key = MediaLinks.allowKey(a.id, kind)
                    if (key in s.mediaAllow) {
                        SettingRow("Your ${MediaLinks.label(kind)} · always allowed", "${a.name} starts it without asking while Orbit is open",
                            icon = if (kind == MediaLinks.CAMERA) R.drawable.ic_camera else R.drawable.ic_mic) {
                            TextBtn("Revoke", { scope.launch { OrbitSettings.get(context).setMediaAllow(key, false) } })
                        }
                    }
                }
            }
            if (s.agents.isNotEmpty()) Hint("What a PC allows this phone is set on that PC: Orbit → Settings → Devices → this phone. Each PC asks before starting your mic or camera unless you chose Always allow.")
            phones.phones.forEachIndexed { i, p ->
                if (i > 0 || s.agents.isNotEmpty()) Divider()
                SettingRow(p.name, "What ${p.name} may do on this phone", icon = R.drawable.ic_phone)
                Row(Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    PhoneTrust.LEVELS.forEach { t -> Box(Modifier.weight(1f)) { TextChip(trustLabel(t), selected = p.trust == t) { vm.setPhoneTrust(p.id, t) } } }
                }
            }
        }
    }
}
