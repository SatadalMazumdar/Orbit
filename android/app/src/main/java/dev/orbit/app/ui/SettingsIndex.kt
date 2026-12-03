// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import dev.orbit.app.BuildConfig
import dev.orbit.app.R
import dev.orbit.shared.SettingsSearch
import kotlinx.coroutines.delay

// Settings categories and the search index (SettingsScreen), mirroring the desktop's lib/settings.ts but with the
// phone's own settings: no Island, Focus, Notes or Integrations; Alerts, Calendar and Agent calls are phone-only.

/** A category row in the list: [group] names its heading ("" = none). */
data class SettingsCat(val id: String, val label: String, val icon: Int, val group: String, val words: String = "") {
    val search: SettingsSearch.Cat get() = SettingsSearch.Cat(id, label, words)
}

object SettingsCats {
    const val GENERAL = "general"
    const val LOOK = "appearance"
    const val PAIR = "pairing"
    const val PAIRED = "paired"
    const val PERMS = "permissions"
    const val MODULES = "modules"
    const val SYNC = "sync"
    const val CLIPS = "clips"
    const val ALERTS = "alerts"
    const val CALENDAR = "calendar"
    const val AGENT_CALLS = "agent-calls"
    const val CONN = "connections"
    const val LOCK = "lock"
    const val LABS = "labs"
    const val ABOUT = "about"

    /** Headings in order; "" has none (General/Appearance at the top, About apart at the end). */
    val GROUPS = listOf("", "Devices", "Features", "Advanced", "end")

    val ALL = listOf(
        SettingsCat(GENERAL, "General", R.drawable.ic_phone, "", "this phone device"),
        SettingsCat(LOOK, "Appearance", R.drawable.ic_show, "", "look theme colour color"),
        SettingsCat(PAIR, "Pair a device", R.drawable.ic_qr, "Devices", "add new pc phone scan"),
        SettingsCat(PAIRED, "Paired devices", R.drawable.ic_link, "Devices", "trust unpair pcs phones computers"),
        SettingsCat(PERMS, "Permissions", R.drawable.tour_shield, "Devices", "privacy access allow grant"),
        SettingsCat(MODULES, "Modules", R.drawable.ic_plug, "Features", "features"),
        SettingsCat(SYNC, "Sync", R.drawable.ic_refresh, "Features"),
        SettingsCat(CLIPS, "Clipboard & screenshots", R.drawable.ic_clipboard, "Features", "copy paste media"),
        SettingsCat(ALERTS, "Alerts & left-behind", R.drawable.ic_alert, "Features", "battery accessories earbuds watch location"),
        SettingsCat(CALENDAR, "Calendar", R.drawable.tour_timer, "Features", "meetings events"),
        SettingsCat(AGENT_CALLS, "Agent calls", R.drawable.ic_ring, "Features", "ai agents claude ring"),
        SettingsCat(CONN, "Connections", R.drawable.ic_globe, "Advanced", "network"),
        SettingsCat(LOCK, "App lock", R.drawable.ic_lock, "Advanced", "security"),
        SettingsCat(LABS, "Labs", R.drawable.ic_sparkles, "Advanced", "experimental"),
        SettingsCat(ABOUT, "About", R.drawable.ic_help, "end", "version"),
    )

    fun cat(id: String?): SettingsCat? = ALL.firstOrNull { it.id == id }

    private fun item(cat: String, label: String, words: String = "", anchor: String? = null) = SettingsSearch.Item(cat, label, words, anchor)

    /** Every setting the search finds; the label (or anchor) is the title of the row it scrolls to. */
    val ITEMS = listOf(
        item(GENERAL, "Name", "rename phone"),
        item(GENERAL, "Share battery and network", "report state"),
        item(GENERAL, "Show Wi-Fi name", "ssid wifi location"),
        item(GENERAL, "Home Wi-Fi", "home away smart triggers wifi"),
        item(GENERAL, "Run in background", "background closed autostart rings files"),
        item(GENERAL, "Battery", "optimisation optimization unrestricted doze"),
        item(GENERAL, "Notifications", "allow post rings"),
        item(GENERAL, "Widget devices", "widget home screen order"),
        item(LOOK, "Theme", "dark light system mode"),
        item(LOOK, "Reduce motion", "animations"),
        item(LOOK, "Home style", "home screen layout minimal ring detailed glance classic"),
        item(PAIR, "Scan a pairing code", "qr pc phone camera"),
        item(PAIR, "Show this phone's code", "pair phone qr"),
        item(PAIR, "Add a device", "bluetooth nas address earbuds watch tag other"),
        item(PAIRED, "Paired PCs", "unpair trust computer"),
        item(PAIRED, "Paired phones", "unpair trust phone"),
        item(PAIRED, "Share location with my phones", "location find left behind"),
        item(PAIRED, "Share location with my phones", "location find"),
        item(PAIRED, "Hidden devices", "unhide show hidden"),
        item(PERMS, "Permissions", "allow grant access location microphone camera sms notification"),
        item(MODULES, "Calls & SMS", "phone call answer sms text reply telephony", anchor = "Calls & SMS"),
        item(MODULES, "Notifications", "mirror send notification access", anchor = "Notifications"),
        item(MODULES, "Forward one-time codes", "otp 2fa sms", anchor = "Notifications"),
        item(MODULES, "Replies from PCs", "reply answer message whatsapp telegram button action", anchor = "Notifications"),
        item(MODULES, "Excluded apps", "exclude block", anchor = "Notifications"),
        item(MODULES, "Pause PC media on incoming call", "pause call", anchor = "Notifications"),
        item(MODULES, "Remote", "trackpad keyboard mouse"),
        item(MODULES, "Notifications from other devices", "in orbit only pop up popup quiet keep inside mirrored alerts"),
        item(MODULES, "Allowed to pop up", "allow allowlist approved apps popup", anchor = "Notifications from other devices"),
        item(MODULES, "Notifications in Orbit", "list inbox received mirrored alerts clear dismiss"),
        item(SYNC, "Sync media", "pause play music"),
        item(SYNC, "Sync Do Not Disturb", "dnd quiet"),
        item(SYNC, "Show other devices' media", "notification controls snooze"),
        item(CLIPS, "Clipboard sync", "copy paste"),
        item(CLIPS, "Send new screenshots to", "screenshot send"),
        item(CLIPS, "Receive screenshots", "screenshot pictures"),
        item(CLIPS, "Always allowed", "mic microphone camera revoke"),
        item(ALERTS, "Low battery", "battery alert"),
        item(ALERTS, "Fully charged", "charge 100"),
        item(ALERTS, "Left-behind alerts", "forget earbuds watch accessories"),
        item(ALERTS, "Location", "gps background last seen"),
        item(CALENDAR, "Show my calendar on my PCs", "meetings events island join"),
        item(AGENT_CALLS, "Full-screen calls", "lock screen"),
        item(AGENT_CALLS, "Priority calls through Do Not Disturb", "dnd silent alarm"),
        item(AGENT_CALLS, "Try a call", "test ring"),
        item(CONN, "Tailscale", "vpn tailnet"),
        item(CONN, "Home network", "lan wifi local"),
        item(CONN, "Pairing requests from PCs", "offer pair"),
        item(CONN, "Use this phone from your PC", "adb wireless debugging developer mirror screen"),
        item(LOCK, "Lock Orbit", "pin password fingerprint face biometric"),
        item(LOCK, "Also for power actions & screen control", "shut down restart sign out", anchor = "Lock Orbit"),
        item(LABS, "Screen view & control", "screen share remote desktop"),
        item(ABOUT, "Updates", "update version new release play store"),
        item(ABOUT, "What's new & what Orbit can do", "tour quick start guide help"),
        item(ABOUT, "All release notes", "changelog"),
        item(ABOUT, "Run setup again", "onboarding welcome"),
    )

    /** Old one-page section ids (palette entries, deep links) → their category. */
    private val ALIASES = mapOf("phone" to GENERAL, "quick" to GENERAL, "pcs" to PAIRED, "phones" to PAIRED, "media" to CLIPS, "pair" to PAIR)

    fun catOf(anchor: String?): String? = when {
        anchor == null -> null
        ALL.any { it.id == anchor } -> anchor
        else -> ALIASES[anchor]
    }

    fun search(query: String): List<Pair<SettingsCat, List<SettingsSearch.Item>>> =
        SettingsSearch.search(query, ALL.map { it.search }, ITEMS).mapNotNull { h -> cat(h.cat.id)?.let { it to h.items } }
}

/** The row a search result points at: a [SettingRow] (or [settingHighlight]) with this title; [seq] restarts the tint. */
@Immutable
data class SettingTarget(val title: String, val seq: Int)

val LocalSettingTarget = compositionLocalOf<SettingTarget?> { null }

/** When this row is the search's pick: scroll it into view and tint it for 1.6 s (like the desktop). */
@Composable
fun settingHighlight(title: String): Modifier {
    val t = LocalSettingTarget.current
    if (t == null || !t.title.equals(title, ignoreCase = true)) return Modifier
    val c = Orbit.colors
    val req = remember { BringIntoViewRequester() }
    var lit by remember { mutableStateOf(false) }
    val tint by animateColorAsState(if (lit) c.live.copy(alpha = 0.16f) else Color.Transparent, tween(if (lit) 150 else 600), label = "hit")
    LaunchedEffect(t.seq) {
        withFrameNanos {} // laid out first
        withFrameNanos {}
        runCatching { req.bringIntoView() }
        lit = true
        delay(1600)
        lit = false
    }
    return Modifier.bringIntoViewRequester(req).background(tint)
}
