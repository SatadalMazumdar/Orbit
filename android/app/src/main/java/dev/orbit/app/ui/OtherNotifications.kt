// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.Text
import androidx.compose.material3.rememberSwipeToDismissBoxState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.orbit.app.R
import dev.orbit.app.data.SettingsData
import dev.orbit.app.msg.Inbox
import dev.orbit.shared.Format
import dev.orbit.shared.OtherDevicePopups
import java.time.Instant

// "Notifications from other devices" (PROTOCOL 33): Pop up or In Orbit only, the apps allowed to pop up anyway, and
// the in-app list where kept notifications live (the Inbox's notifications and alerts).

/** The Inbox kinds the Notifications list shows. */
private val LISTED = setOf(Inbox.NOTIFICATION, Inbox.ALERT)

/** Settings → Modules: the rows, shown whatever the Notifications module is (they're about receiving). */
@Composable
fun OtherNotificationsPanel(vm: MainViewModel, settings: SettingsData, onAllowed: () -> Unit, onList: () -> Unit) {
    val c = Orbit.colors
    val items by Inbox.items.collectAsStateWithLifecycle()
    val listed = items.count { it.kind in LISTED }
    val inOrbit = settings.otherNotificationsInOrbit
    Column {
        SettingRow(
            "Notifications from other devices",
            if (inOrbit) "In Orbit only: kept in Orbit's list. Texts, calls, codes, Orbit's alerts and allowed apps still pop up."
            else "Pop up: shown as notifications on this phone",
        )
        Row(Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Box(Modifier.weight(1f)) { TextChip("Pop up", selected = !inOrbit) { vm.setOtherNotificationsInOrbit(false) } }
            Box(Modifier.weight(1f)) { TextChip("In Orbit only", selected = inOrbit) { vm.setOtherNotificationsInOrbit(true) } }
        }
        if (inOrbit) {
            Divider()
            SettingRow("Allowed to pop up", if (settings.popupApps.isEmpty()) "No apps" else "${settings.popupApps.size} apps",
                onAllowed, trailing = { Glyph(R.drawable.ic_chevron_right, c.muted, 16.dp) })
        }
        Divider()
        SettingRow("Notifications in Orbit", if (listed == 0) "None" else "$listed from your other devices",
            onList, icon = R.drawable.ic_bell, trailing = { Glyph(R.drawable.ic_chevron_right, c.muted, 16.dp) })
    }
}

/** An app the allowlist can name: its key and what to call it. */
private data class PopupApp(val key: String, val label: String)

/** The allowlist: apps seen recently in the list, plus the allowed ones, with a switch each. */
@Composable
fun PopupAppsDialog(vm: MainViewModel, settings: SettingsData, onDismiss: () -> Unit) {
    val c = Orbit.colors
    val context = LocalContext.current
    LaunchedEffect(Unit) { Inbox.load(context) }
    val items by Inbox.items.collectAsStateWithLifecycle()
    val apps = remember(items, settings.popupApps) {
        val seen = items.mapNotNull { i -> i.appKey?.takeIf { it.isNotBlank() }?.let { PopupApp(it, i.app ?: it) } }
        (seen + settings.popupApps.map { PopupApp(it, it) }).distinctBy { it.key }
            .filter { it.key !in OtherDevicePopups.SMS_APPS } // texts always pop up
            .sortedWith(compareBy({ it.key !in settings.popupApps }, { it.label.lowercase() }))
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = { TextBtn("Done", onDismiss) },
        title = { Text("Allowed to pop up", style = MaterialTheme.typography.titleLarge) },
        text = {
            if (apps.isEmpty()) {
                Text("No apps yet: apps show up here once another device has sent a notification from them.",
                    style = MaterialTheme.typography.bodyMedium, color = c.muted)
            } else LazyColumn(Modifier.heightIn(max = 420.dp)) {
                items(apps, key = { it.key }) { a ->
                    val on = a.key in settings.popupApps
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = 48.dp).toggleable(on, role = Role.Switch) { vm.setPopupApp(a.key, it) },
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(a.label, style = MaterialTheme.typography.bodyMedium, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            if (a.label != a.key) Text(a.key, style = MaterialTheme.typography.bodySmall, color = c.faint, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        Spacer(Modifier.width(10.dp))
                        OrbitSwitch(on, null)
                    }
                }
            }
        },
        containerColor = c.panel, titleContentColor = c.text, textContentColor = c.muted,
        shape = MaterialTheme.shapes.medium, tonalElevation = 0.dp,
    )
}

/**
 * The Notifications list: what other devices sent as notifications and alerts, newest first, with the device, app,
 * time, title and text. Swipe or ✕ dismisses one (here only), Clear all empties it; in In Orbit only an app that
 * stays quiet gets "Allow pop-ups".
 */
@Composable
fun OtherNotificationsSheet(vm: MainViewModel, settings: SettingsData, onDismiss: () -> Unit) {
    val c = Orbit.colors
    val context = LocalContext.current
    LaunchedEffect(Unit) { Inbox.load(context) }
    val items by Inbox.items.collectAsStateWithLifecycle()
    val list = remember(items) { items.filter { it.kind in LISTED }.sortedByDescending { it.time } }
    val now = remember(items) { Instant.now() }
    OrbitSheet(onDismiss, toast = null) {
        LazyColumn(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            item(key = "head") {
                Row(Modifier.padding(start = 4.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("Notifications", style = MaterialTheme.typography.titleLarge, color = c.text)
                        Text(if (settings.otherNotificationsInOrbit) "From your other devices · In Orbit only" else "From your other devices",
                            style = MaterialTheme.typography.bodySmall, color = c.muted)
                    }
                    if (list.isNotEmpty()) TextBtn("Clear all", { Inbox.clear(context, LISTED) }, c.muted)
                }
            }
            if (list.isEmpty()) item(key = "none") {
                Text("You're all caught up.", style = MaterialTheme.typography.bodyMedium, color = c.muted,
                    modifier = Modifier.padding(start = 4.dp, top = 8.dp, bottom = 24.dp))
            }
            items(list, key = { it.id }) { i ->
                val swipe = rememberSwipeToDismissBoxState()
                LaunchedEffect(swipe.currentValue) {
                    if (swipe.currentValue != SwipeToDismissBoxValue.Settled) Inbox.remove(context, i.id)
                }
                SwipeToDismissBox(swipe, backgroundContent = {}) {
                    NotificationCard(i, now, settings, onAllow = { k -> vm.setPopupApp(k, true) }, onDismiss = { Inbox.remove(context, i.id) })
                }
            }
            item(key = "end") { Spacer(Modifier.padding(bottom = 24.dp)) }
        }
    }
}

@Composable
private fun NotificationCard(i: Inbox.Item, now: Instant, settings: SettingsData, onAllow: (String) -> Unit, onDismiss: () -> Unit) {
    val c = Orbit.colors
    val key = i.appKey
    val canAllow = settings.otherNotificationsInOrbit && !key.isNullOrBlank() && key !in settings.popupApps &&
        key !in OtherDevicePopups.SMS_APPS && settings.popupApps.size < OtherDevicePopups.MAX_APPS
    Column(Modifier.fillMaxWidth().background(c.panel, MaterialTheme.shapes.medium).padding(start = 14.dp, top = 4.dp, bottom = 10.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                listOfNotNull(i.from, i.app?.takeIf { it.isNotBlank() }, Format.relativeTime(Instant.ofEpochMilli(i.time), now)).joinToString(" · "),
                style = MaterialTheme.typography.bodySmall, color = c.muted, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            IconBtn(R.drawable.ic_close, "Dismiss", onDismiss)
        }
        if (i.title.isNotBlank()) Text(i.title, style = MaterialTheme.typography.titleSmall, color = c.text, modifier = Modifier.padding(end = 14.dp))
        if (i.text.isNotBlank()) Text(i.text, style = MaterialTheme.typography.bodyMedium, color = c.muted, maxLines = 6,
            overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(end = 14.dp))
        if (canAllow) Box(Modifier.padding(top = 2.dp)) { TextBtn("Allow pop-ups from ${i.app ?: key}", { onAllow(key!!) }, c.accent) }
    }
}
