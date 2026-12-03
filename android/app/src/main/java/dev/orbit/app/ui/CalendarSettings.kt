// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import android.Manifest
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import dev.orbit.app.R
import dev.orbit.app.calendar.PhoneCalendar
import dev.orbit.app.data.SettingsData

/**
 * Settings → Calendar (PROTOCOL 25.1): "Show my calendar on my PCs", off by default. Turning it on asks for
 * READ_CALENDAR; while it is missing the switch stays on but a row says so, with the system prompt (or App info, once
 * Android stops asking) one tap away — it never fails silently.
 */
@Composable
fun CalendarSection(settings: SettingsData, label: Boolean = true) {
    val c = Orbit.colors
    val context = LocalContext.current
    var tick by remember { mutableIntStateOf(0) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { tick++ }
    val granted = remember(tick, settings.calendarSync) { PhoneCalendar.hasPermission(context) }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        tick++
        if (ok) PhoneCalendar.permissionChanged(context)
    }
    val allow = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        tick++
        if (ok) PhoneCalendar.permissionChanged(context) else openAppInfo(context)
    }
    val set: (Boolean) -> Unit = { on ->
        PhoneCalendar.setEnabled(context, on)
        if (on && !PhoneCalendar.hasPermission(context)) ask.launch(Manifest.permission.READ_CALENDAR)
    }
    Column {
        if (label) SectionLabel("Calendar")
        Panel {
            SettingRow("Show my calendar on my PCs", "Your next meetings on the PC's island, with a Join button",
                { set(!settings.calendarSync) }, icon = R.drawable.ic_bell) { OrbitSwitch(settings.calendarSync, set) }
            if (settings.calendarSync && !granted) {
                SettingRow("Allow calendar access", "Needed to read your events of the next 24 hours", subtitleColor = c.warn, icon = R.drawable.ic_key) {
                    TextBtn("Allow", { allow.launch(Manifest.permission.READ_CALENDAR) })
                }
            }
            Hint("Only title, time, place and meeting link of the next 24 hours go to your paired PCs, kept in memory there. All-day and declined events stay on the phone.")
        }
    }
}
