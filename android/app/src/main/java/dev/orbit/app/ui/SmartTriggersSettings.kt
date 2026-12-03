// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import dev.orbit.app.R
import dev.orbit.app.data.SettingsData
import dev.orbit.app.rules.AccessoryEvents
import dev.orbit.app.rules.HomeAway
import dev.orbit.shared.Rules
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

// Smart triggers (PROTOCOL 26): the "Left-behind alerts" master switch and the "Home Wi-Fi" list.

/** Master switch above the per-accessory left-behind toggles; the PCs' smart triggers can switch it too. */
@Composable
fun LeftBehindMasterRow(settings: SettingsData) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val set: (Boolean) -> Unit = { on -> scope.launch { AccessoryEvents.apply(context.applicationContext, on) } }
    SettingRow("Left-behind alerts", "Your PCs' smart triggers can switch this", { set(!settings.leftBehindAll) }, icon = R.drawable.ic_radar) {
        OrbitSwitch(settings.leftBehindAll, set)
    }
}

/** "Home Wi-Fi" row + its dialog (entries with remove, "This Wi-Fi is home"). */
@Composable
fun HomeWifiRow(settings: SettingsData) {
    var open by rememberSaveable { mutableStateOf(false) }
    val n = settings.homeWifi.entries.size
    SettingRow(
        "Home Wi-Fi", "Home / away for your PCs' smart triggers — from the Wi-Fi network only, no location",
        { open = true }, icon = R.drawable.ic_wifi,
        trailing = { Text(if (n == 0) "None" else "$n", style = MaterialTheme.typography.labelLarge, color = Orbit.colors.muted) },
    )
    if (open) HomeWifiDialog(settings) { open = false }
}

@Composable
private fun HomeWifiDialog(settings: SettingsData, onDismiss: () -> Unit) {
    val c = Orbit.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var current by remember { mutableStateOf<dev.orbit.shared.WifiPrint?>(null) }
    var note by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) {
        while (true) { // the button follows Wi-Fi coming and going while the dialog is open
            current = withContext(Dispatchers.IO) { HomeAway.currentPrint(context) }
            delay(2000)
        }
    }
    val entries = settings.homeWifi.entries
    val isHome = current?.let { cur -> entries.any { it.print.matches(cur) } } == true
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = { TextBtn("Done", onDismiss) },
        title = { Text("Home Wi-Fi", style = MaterialTheme.typography.titleLarge) },
        text = {
            Column {
                Text(
                    "On one of these networks this phone tells your PCs it is home; off them for 2 minutes, away. " +
                        "Networks are recognised by their address range and router, never by location. " +
                        "Only “home” or “away” and the time are sent.",
                    style = MaterialTheme.typography.bodySmall, color = c.muted, modifier = Modifier.padding(bottom = 8.dp),
                )
                if (entries.isEmpty()) SettingRow("No home Wi-Fi yet", "Added when a PC answers over the home network, or below")
                entries.forEach { e ->
                    SettingRow(
                        e.label, listOfNotNull(e.print.key.takeIf { it != e.label }, "added automatically".takeIf { e.auto }).joinToString(" · "),
                        icon = R.drawable.ic_wifi,
                    ) {
                        IconBtn(R.drawable.ic_trash, "Remove ${e.label}", { scope.launch { HomeAway.remove(context, e.print.key) } })
                    }
                }
                PrimaryButton(
                    if (isHome) "This Wi-Fi is home ✓" else "This Wi-Fi is home",
                    {
                        scope.launch {
                            val ok = withContext(Dispatchers.IO) { HomeAway.addCurrent(context) }
                            note = if (ok) null else "Up to ${Rules.MAX_HOME_WIFI} networks: remove one first"
                        }
                    },
                    Modifier.fillMaxWidth().padding(top = 12.dp), icon = R.drawable.ic_plus,
                    enabled = current != null && !isHome,
                )
                Text(
                    note ?: if (current == null) "Connect to Wi-Fi to add it" else "",
                    style = MaterialTheme.typography.bodySmall, color = if (note != null) c.bad else c.faint,
                    modifier = Modifier.padding(top = 4.dp),
                )
            }
        },
    )
}
