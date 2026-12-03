// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import dev.orbit.app.R
import dev.orbit.app.data.OrbitState
import dev.orbit.app.data.SettingsData
import dev.orbit.app.find.Locator
import dev.orbit.app.lock.AppLock
import dev.orbit.app.notify.Notifier
import dev.orbit.app.notify.OrbitNotificationListener
import dev.orbit.app.service.OrbitService
import dev.orbit.app.sync.NetworkCollector
import dev.orbit.app.sync.granted
import dev.orbit.app.tel.Tel
import dev.orbit.shared.Kinds
import dev.orbit.shared.Tailnet
import dev.orbit.shared.Transport
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

// Settings for PROTOCOL 11/12/14: background, notification sync, calls & SMS, location, alerts. System states (permissions, battery
// optimisation, notification access) are re-read whenever the screen resumes.

/** Re-read system state on every resume (the user comes back from a settings page). */
@Composable
internal fun rememberResumeTick(): Int {
    var tick by remember { mutableIntStateOf(0) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { tick++ }
    return tick
}

@Composable
fun BackgroundPanel(vm: MainViewModel, settings: SettingsData) {
    val c = Orbit.colors
    val context = LocalContext.current
    val tick = rememberResumeTick()
    val unrestricted = remember(tick) {
        context.getSystemService(PowerManager::class.java)?.isIgnoringBatteryOptimizations(context.packageName) == true
    }
    val notifOk = remember(tick) { Notifier.canPost(context) }
    val notifLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        if (!ok) openNotificationSettings(context)
    }
    Column {
        SettingRow("Run in background", "Receive rings, clipboard and files when Orbit is closed",
            { vm.setRunInBackground(!settings.runInBackground) }) { OrbitSwitch(settings.runInBackground, vm::setRunInBackground) }
        Divider()
        SettingRow(
            "Battery", if (unrestricted) "Unrestricted" else "Optimised · Android may pause Orbit",
            subtitleColor = if (unrestricted) c.muted else c.warn,
        ) { if (!unrestricted) TextBtn("Allow", { requestUnrestricted(context) }) }
        Divider()
        SettingRow("Notifications", if (notifOk) "Allowed" else "Off · rings and files can't show",
            subtitleColor = if (notifOk) c.muted else c.warn) {
            if (!notifOk) TextBtn("Allow", {
                if (Build.VERSION.SDK_INT >= 33 && !granted(context, NOTIFICATIONS)) notifLauncher.launch(NOTIFICATIONS)
                else openNotificationSettings(context)
            })
        }
        Hint("Xiaomi, OPPO, realme, vivo: also turn on Autostart for Orbit in the phone's app settings.")
    }
}

@Composable
fun NotificationSyncPanel(vm: MainViewModel, settings: SettingsData, onExcluded: () -> Unit) {
    val c = Orbit.colors
    val context = LocalContext.current
    val tick = rememberResumeTick()
    val access = remember(tick) { OrbitNotificationListener.isEnabled(context) }
    val disclose = rememberDisclosureGate()
    Column {
        SettingRow("Notification access", if (access) "On" else "Off · needed to send notifications and pause on calls",
            subtitleColor = if (access) c.muted else c.warn) {
            if (!access) TextBtn("Open", { disclose.openNotificationAccess() })
        }
        if (!access && Build.VERSION.SDK_INT >= 33) {
            Row(Modifier.padding(start = 14.dp, end = 4.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(
                    "Greyed out or \"restricted setting\"? Sideloaded apps need: App info → ⋮ → Allow restricted settings.",
                    style = MaterialTheme.typography.bodySmall, color = c.faint, modifier = Modifier.weight(1f),
                )
                TextBtn("App info", { openAppInfo(context) }, c.muted)
            }
        }
        Divider()
        SettingRow("Send my notifications", "Show this phone's notifications on your PCs and phones",
            { vm.setSendNotifications(!settings.sendNotifications) }) { OrbitSwitch(settings.sendNotifications, vm::setSendNotifications) }
        Divider()
        SettingRow("Forward one-time codes", "Off: codes in sent notifications and SMS are hidden (••••••)",
            { vm.setForwardOtp(!settings.forwardOtp) }) { OrbitSwitch(settings.forwardOtp, vm::setForwardOtp) }
        Divider()
        SettingRow("Replies from PCs", "Reply to messages and press notification buttons from your PCs",
            { vm.setNotifActions(!settings.notifActions) }) { OrbitSwitch(settings.notifActions, vm::setNotifActions) }
        Divider()
        SettingRow("Show other devices' notifications","Mirror notifications from your other phone here",
            { vm.setShowOtherNotifications(!settings.showOtherNotifications) }) {
            OrbitSwitch(settings.showOtherNotifications, vm::setShowOtherNotifications)
        }
        Divider()
        SettingRow("Excluded apps", if (settings.excludedApps.isEmpty()) "None" else "${settings.excludedApps.size} apps never sent",
            onExcluded, trailing = { Glyph(R.drawable.ic_chevron_right, c.muted, 16.dp) })
        Divider()
        SettingRow("Pause PC media on incoming call", "Sends Stop to every online PC",
            { vm.setPauseOnCall(!settings.pauseOnCall) }) { OrbitSwitch(settings.pauseOnCall, vm::setPauseOnCall) }
    }
}

/** PROTOCOL 20.4 warning texts (the PC dashboard shows the same). */
const val LAN_WARNING = "Encrypted and paired-only, but your home network is shared with every device on it. Turn this on " +
    "only on networks you trust, never forward the port on your router, and prefer Tailscale whenever you can."
/**
 * Connections (PROTOCOL 20.4, V3-API 5): Tailscale first and recommended; the home network is the fallback (on by
 * itself when a PC has no Tailscale). The Bluetooth data link is parked.
 */
@Composable
fun ConnectionsPanel(vm: MainViewModel, state: OrbitState, settings: SettingsData) {
    val c = Orbit.colors
    val context = LocalContext.current
    val tick = rememberResumeTick()
    // On = the Tailscale VPN network is up (an IPv6-only tailnet has no IPv4 to show).
    val ts = remember(tick, state.lastSyncAt) { NetworkCollector.tailnetNetwork(context) }
    val tsOn = ts != null
    val tsIp = ts?.let { Tailnet.ownIpv4(it) ?: it.addresses.firstOrNull(Tailnet::isTailnet)?.hostAddress?.substringBefore('%') }
    fun names(ready: (dev.orbit.app.data.AgentEntry) -> Boolean): String =
        settings.agents.filter(ready).joinToString(", ") { it.name }
    val inUse = { t: Transport -> settings.agents.filter { state.via[it.id] == t }.joinToString(", ") { it.name } }
    Column {
        SettingRow(
            "Tailscale", if (tsOn) "Recommended · On" + (tsIp?.let { " · $it" } ?: "") else "Recommended · Off on this phone",
            icon = R.drawable.ic_globe, subtitleColor = if (tsOn) c.muted else c.warn,
        ) { if (!tsOn) TextBtn("Open", { openTailscale(context) }) }
        Divider()
        val lanReady = names { it.links.lanUsable }
        SettingRow(
            "Home network",
            when {
                !settings.lanEnabled -> "Off"
                inUse(Transport.LAN).isNotEmpty() -> "On · in use for ${inUse(Transport.LAN)}"
                lanReady.isNotEmpty() -> "On · ready for $lanReady"
                else -> "On · also turn on Home network in Orbit on your PC"
            },
            { vm.setLanEnabled(!settings.lanEnabled) }, icon = R.drawable.ic_wifi,
        ) { OrbitSwitch(settings.lanEnabled, vm::setLanEnabled) }
        Hint(LAN_WARNING)
        Divider()
        // ONBOARDING 3: the pair-offer listener on the Tailscale address while Orbit runs in the background.
        SettingRow(
            "Pairing requests from PCs",
            if (settings.pairOffers) "On · a PC on your tailnet can offer to pair; you choose Pair or Ignore" else "Off · pair by scanning the PC's QR",
            { vm.setPairOffers(!settings.pairOffers) }, icon = R.drawable.ic_qr,
        ) { OrbitSwitch(settings.pairOffers, vm::setPairOffers) }
    }
}

/**
 * "Use this phone from your PC" (PROTOCOL 24): the PC shows and controls this screen over adb, which needs Wireless
 * debugging. Explains where to pair and which address to type on the PC; Orbit itself changes no setting here.
 */
@Composable
fun AdbHelpPanel(state: OrbitState) {
    val c = Orbit.colors
    val context = LocalContext.current
    val tick = rememberResumeTick()
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) {
        Hint("Needs Android 11 or newer (Wireless debugging).")
        return
    }
    val ip = remember(tick, state.lastSyncAt) {
        NetworkCollector.tailscaleIp(context) ?: NetworkCollector.read(context, showSsid = false).lanIp
    }
    val devOn = remember(tick) {
        Settings.Global.getInt(context.contentResolver, Settings.Global.DEVELOPMENT_SETTINGS_ENABLED, 0) != 0
    }
    Column {
        Hint(
            "On this phone: Developer options → Wireless debugging → turn it on, then Pair device with pairing code. " +
                "In Orbit on your PC, open this phone and enter this address with the port and code shown here.",
        )
        SettingRow(
            "Address for your PC", ip ?: "Turn on Tailscale or join Wi-Fi first", icon = R.drawable.ic_globe,
            subtitleColor = if (ip != null) c.text else c.warn,
        )
        Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp)) {
            GhostButton("Open Developer options", { openDeveloperOptions(context) }, Modifier.weight(1f), icon = R.drawable.ic_settings)
        }
        Hint(
            (if (devOn) "" else "No Developer options yet? Settings → About phone → tap Build number 7 times. ") +
                "Turn Wireless debugging off when you're done.",
        )
    }
}

private fun openDeveloperOptions(context: Context) {
    if (!launch(context, Intent(Settings.ACTION_APPLICATION_DEVELOPMENT_SETTINGS))) launch(context, Intent(Settings.ACTION_SETTINGS))
}

@Composable
fun LocationPanel() {
    val c = Orbit.colors
    val context = LocalContext.current
    var tick by remember { mutableIntStateOf(0) }
    val resume = rememberResumeTick()
    val fg = remember(tick, resume) { Locator.hasPermission(context) }
    val bg = remember(tick, resume) { Locator.hasBackground(context) }
    val fgLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { tick++ }
    val bgLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok -> tick++; if (!ok) openAppInfo(context) }
    val disclose = rememberDisclosureGate()
    Column {
        SettingRow("Location", if (fg) "Allowed" else "Off · no last-seen spots or left-behind alerts",
            subtitleColor = if (fg) c.muted else c.warn) {
            if (!fg) TextBtn("Allow", {
                disclose.request(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION)) {
                    if (it.isNotEmpty()) fgLauncher.launch(it)
                }
            })
        }
        if (Build.VERSION.SDK_INT >= 29) {
            Divider()
            SettingRow("Background location", if (bg) "Allowed all the time" else "Needed when an accessory disconnects with Orbit closed",
                subtitleColor = if (bg || !fg) c.muted else c.warn) {
                if (fg && !bg) TextBtn("Allow", { disclose.request(BACKGROUND_LOCATION) { bgLauncher.launch(BACKGROUND_LOCATION) } })
            }
        }
    }
}

@Composable
fun AlertsPanel(vm: MainViewModel, state: OrbitState, settings: SettingsData) {
    val c = Orbit.colors
    // This phone's accessories, plus remembered ones that are not in the list right now.
    val own = state.devices.filter { state.selfId.isNotEmpty() && it.parentId == state.selfId }
        .map { Triple(it.id.removePrefix("acc:"), it.name, it.kind) }
    val remembered = settings.memos.filterKeys { id -> own.none { it.first == id } }
        .map { (id, m) -> Triple(id, m.name.ifBlank { id }, m.kind) }
    val accessories = (own + remembered).distinctBy { it.first }
    Column {
        SettingRow("Low battery", "Any device at 15 % or less",
            { vm.setLowBatteryAlerts(!settings.lowBatteryAlerts) }) { OrbitSwitch(settings.lowBatteryAlerts, vm::setLowBatteryAlerts) }
        Divider()
        SettingRow("Fully charged", "Any device at 100 % while plugged in",
            { vm.setFullChargeAlerts(!settings.fullChargeAlerts) }) { OrbitSwitch(settings.fullChargeAlerts, vm::setFullChargeAlerts) }
        Divider()
        Text(
            "LEFT BEHIND · alert when you leave its Wi-Fi or go 200 m away while it stayed disconnected",
            style = MaterialTheme.typography.labelSmall, color = c.muted,
            modifier = Modifier.padding(start = 14.dp, end = 14.dp, top = 12.dp, bottom = 2.dp),
        )
        // ---- Smart triggers (PROTOCOL 26) ----
        LeftBehindMasterRow(settings)
        // ---- end Smart triggers ----
        if (settings.leftBehindAll) LeftBehindAlertRows(vm, settings)
        if (accessories.isEmpty()) SettingRow("No earbuds or watch yet", "Connect them once to this phone")
        accessories.forEach { (id, name, kind) ->
            val on = settings.leftBehindOn(id, kind)
            SettingRow(name, Kinds.label(kind), { vm.setLeftBehind(id, !on) }, icon = Kinds.icon(kind)) {
                OrbitSwitch(on) { vm.setLeftBehind(id, it) }
            }
        }
    }
}

/** Launcher apps with a checkbox each; checked = never sent by the notification listener. */
@Composable
fun ExcludedAppsDialog(vm: MainViewModel, settings: SettingsData, onDismiss: () -> Unit) {
    val c = Orbit.colors
    val context = LocalContext.current
    var apps by remember { mutableStateOf<List<Pair<String, String>>?>(null) }
    LaunchedEffect(Unit) { apps = withContext(Dispatchers.IO) { launcherApps(context) } }
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = { TextBtn("Done", onDismiss) },
        title = { Text("Excluded apps", style = MaterialTheme.typography.titleLarge) },
        text = {
            val list = apps
            if (list == null) {
                Row(Modifier.fillMaxWidth().padding(24.dp), horizontalArrangement = androidx.compose.foundation.layout.Arrangement.Center) {
                    CircularProgressIndicator(color = c.muted, strokeWidth = 1.5.dp)
                }
            } else {
                val sorted = remember(list) { list.sortedWith(compareBy({ it.first !in settings.excludedApps }, { it.second.lowercase() })) }
                LazyColumn(Modifier.heightIn(max = 420.dp)) {
                    items(sorted, key = { it.first }) { (pkg, label) ->
                        val excluded = pkg in settings.excludedApps
                        Row(
                            Modifier.fillMaxWidth().heightIn(min = 48.dp)
                                .toggleable(excluded, role = androidx.compose.ui.semantics.Role.Checkbox) { vm.setExcludedApp(pkg, it) },
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            OrbitCheckbox(excluded, null)
                            Spacer(Modifier.width(10.dp))
                            Text(label, style = MaterialTheme.typography.bodyMedium, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                    }
                }
            }
        },
        containerColor = c.panel, titleContentColor = c.text, textContentColor = c.muted,
        shape = MaterialTheme.shapes.medium, tonalElevation = 0.dp,
    )
}

/** PROTOCOL 14: "Calls & SMS" — the share toggle and the permissions it needs. */
@Composable
fun TelephonyPanel(vm: MainViewModel, settings: SettingsData) {
    val c = Orbit.colors
    val context = LocalContext.current
    var tick by remember { mutableIntStateOf(0) }
    val resume = rememberResumeTick()
    val feature = remember { Tel.hasFeature(context) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { res ->
        tick++
        if (res.values.any { !it }) openAppInfo(context) // denied for good, or a restricted setting
        OrbitService.ensureRunning(context) // starts the call watcher
        vm.refresh() // report "telephony"
    }
    val disclose = rememberDisclosureGate() // SMS / calls: prominent disclosure before Android asks
    Column {
        SettingRow("Share calls & SMS with my devices", "See and send texts, answer and place calls from your PCs",
            { vm.setShareTelephony(!settings.shareTelephony) }) { OrbitSwitch(settings.shareTelephony, vm::setShareTelephony) }
        if (!feature) {
            Divider()
            SettingRow("No phone service", "This device can't send SMS or make calls")
        } else {
            val rows = listOf(
                Triple("SMS", Tel.SMS_PERMISSIONS, "Read, receive and send texts"),
                Triple("Phone", Tel.PHONE_PERMISSIONS, "Call state and placing calls"),
                Triple("Answer calls", arrayOf(Tel.ANSWER), "Answer, decline and hang up"),
                Triple("Call log", arrayOf(Tel.CALL_LOG), "The caller's number"),
                Triple("Contacts", arrayOf(Tel.CONTACTS), "Names instead of numbers"),
            )
            var missing = false
            rows.forEach { (title, perms, what) ->
                val ok = remember(tick, resume) { Tel.allGranted(context, perms) }
                if (!ok) missing = true
                Divider()
                SettingRow(title, if (ok) "Allowed" else "Off · $what", subtitleColor = if (ok) c.muted else c.warn) {
                    if (!ok) TextBtn("Allow", { disclose.request(perms) { if (it.isNotEmpty()) launcher.launch(it) } })
                }
            }
            if (missing && Build.VERSION.SDK_INT >= 33) {
                Row(Modifier.padding(start = 14.dp, end = 4.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        "SMS or call log refused without asking? Sideloaded apps need: App info → ⋮ → Allow restricted settings, then Allow here again.",
                        style = MaterialTheme.typography.bodySmall, color = c.faint, modifier = Modifier.weight(1f),
                    )
                    TextBtn("App info", { openAppInfo(context) }, c.muted)
                }
            }
        }
        Hint("Calls are always answered on this phone. Orbit carries the texts and call controls, only inside your tailnet.")
    }
}

/** "Clipboard sync": copy here, paste on your PCs and back while Orbit is open (or from the tile / notification). */
@Composable
fun ClipboardPanel(vm: MainViewModel, settings: SettingsData) {
    Column {
        SettingRow("Clipboard sync", "Copy here, paste on your PCs and back. Sent while Orbit is open, or with the Send clipboard tile",
            { vm.setClipboardSync(!settings.clipboardSync) }) { OrbitSwitch(settings.clipboardSync, vm::setClipboardSync) }
    }
}

/** "Lock Orbit" and its sub-option (PROTOCOL 15). Turning the lock on asks for the fingerprint / PIN once. */
@Composable
fun LockPanel(vm: MainViewModel, settings: SettingsData) {
    val c = Orbit.colors
    val context = LocalContext.current
    val activity = LocalActivity.current as? FragmentActivity
    val tick = rememberResumeTick()
    val available = remember(tick) { AppLock.available(context) }
    val setLock: (Boolean) -> Unit = { on ->
        when {
            !on -> vm.setAppLock(false)
            !available -> vm.toast("Set a screen lock on this phone first", false)
            activity != null -> AppLock.authenticate(activity, "Turn on Orbit lock") { ok -> if (ok) vm.setAppLock(true) }
        }
    }
    Column {
        SettingRow("Lock Orbit", if (available) "Fingerprint, face or phone PIN when Orbit opens" else "Off · set a screen lock on this phone first",
            { setLock(!settings.appLock) }, subtitleColor = if (available || !settings.appLock) c.muted else c.warn) {
            OrbitSwitch(settings.appLock, setLock)
        }
        if (settings.appLock) {
            Divider()
            SettingRow("Also for power actions & screen control", "Shut down, restart, sign out and screen control ask first, also from widgets",
                { vm.setLockActions(!settings.lockActions) }) { OrbitSwitch(settings.lockActions, vm::setLockActions) }
        }
        Hint("Orbit locks again after a minute in the background.")
    }
}

@Composable
internal fun Hint(text: String) = Text(
    text, style = MaterialTheme.typography.bodySmall, color = Orbit.colors.faint,
    modifier = Modifier.padding(start = 14.dp, end = 14.dp, top = 2.dp, bottom = 12.dp),
)

@SuppressLint("InlinedApi") private const val NOTIFICATIONS = Manifest.permission.POST_NOTIFICATIONS
@SuppressLint("InlinedApi") private const val BACKGROUND_LOCATION = Manifest.permission.ACCESS_BACKGROUND_LOCATION

private fun launcherApps(context: Context): List<Pair<String, String>> {
    val pm = context.packageManager
    val main = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
    return pm.queryIntentActivities(main, 0).asSequence()
        .map { it.activityInfo.packageName to it.loadLabel(pm).toString() }
        .filter { it.first != context.packageName }
        .distinctBy { it.first }
        .toList()
}

private fun launch(context: Context, i: Intent): Boolean =
    runCatching { context.startActivity(i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.isSuccess

/** System dialog "Let Orbit always run in background?" (PROTOCOL 11); falls back to the optimisation list. */
@SuppressLint("BatteryLife") // a background long-poll app is the documented use case
internal fun requestUnrestricted(context: Context) {
    val ok = launch(context, Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, "package:${context.packageName}".toUri()))
    if (!ok) launch(context, Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
}

internal fun openListenerSettings(context: Context) {
    if (!launch(context, Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS))) openAppInfo(context)
}

internal fun openNotificationSettings(context: Context) {
    val i = Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
    if (!launch(context, i)) openAppInfo(context)
}

fun openAppInfo(context: Context) {
    launch(context, Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null)))
}

/**
 * Settings → Sync (docs/SYNC.md §1): the two flags every device shares (flipping one here flips it on your PCs and
 * phones too), what each needs on this phone, and this phone's own "Show other devices' media" notification + snooze.
 * A missing permission shows as its own row with a button to the system screen — sync never fails silently.
 */
@Composable
fun SyncSection(vm: MainViewModel, settings: SettingsData, label: Boolean = true) {
    val c = Orbit.colors
    val context = LocalContext.current
    val tick = rememberResumeTick()
    val dndAccess = remember(tick) { dev.orbit.app.phonelink.PhoneControls.dndAccess(context) }
    val listener = remember(tick) { OrbitNotificationListener.isEnabled(context) }
    val disclose = rememberDisclosureGate()
    Column {
        if (label) SectionLabel("Sync")
        Panel {
            SettingRow("Sync media", "Start playing on any device and the others pause",
                { vm.setSyncMedia(!settings.syncMedia) }, icon = R.drawable.ic_play) { OrbitSwitch(settings.syncMedia, vm::setSyncMedia) }
            if (settings.syncMedia && !listener) {
                SettingRow("Allow notification access", "Needed to see and pause what this phone plays", subtitleColor = c.warn, icon = R.drawable.ic_key) {
                    TextBtn("Allow", { disclose.openNotificationAccess() })
                }
            }
            Divider()
            SettingRow("Sync Do Not Disturb", "Turn Do Not Disturb on or off anywhere and the others follow",
                { vm.setSyncDnd(!settings.syncDnd) }, icon = R.drawable.ic_bell_off) { OrbitSwitch(settings.syncDnd, vm::setSyncDnd) }
            if (settings.syncDnd && !dndAccess) {
                SettingRow("Allow Do Not Disturb access", "Without it this phone can't follow your other devices", subtitleColor = c.warn, icon = R.drawable.ic_key) {
                    TextBtn("Allow", {
                        runCatching { context.startActivity(Intent(Settings.ACTION_NOTIFICATION_POLICY_ACCESS_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
                            .onFailure { openAppInfo(context) }
                    })
                }
            }
            Hint("Both switches are the same on all your PCs and phones.")
            Divider()
            SettingRow("Show other devices' media", "A notification with controls while a PC or another phone plays",
                { vm.setShowOtherMedia(!settings.showOtherMedia) }, icon = R.drawable.ic_speaker) {
                OrbitSwitch(settings.showOtherMedia, vm::setShowOtherMedia)
            }
            val until = settings.otherMediaSnoozeUntil
            if (settings.showOtherMedia && settings.otherMediaSnoozed(System.currentTimeMillis())) {
                Divider()
                val time = remember(until) { android.text.format.DateFormat.getTimeFormat(context).format(java.util.Date(until)) }
                SettingRow("Snoozed until $time", "From the notification's Snooze 1 h", icon = R.drawable.ic_sleep) {
                    TextBtn("Resume", { vm.resumeOtherMedia() })
                }
            }
        }
    }
}
