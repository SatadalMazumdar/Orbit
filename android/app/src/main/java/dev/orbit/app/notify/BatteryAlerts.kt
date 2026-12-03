// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.notify

import android.content.Context
import androidx.core.content.edit
import dev.orbit.app.data.OrbitState
import dev.orbit.app.data.SettingsData
import dev.orbit.shared.Alerts
import dev.orbit.shared.Device
import dev.orbit.shared.Parked

/**
 * Low-battery / fully-charged notifications (PROTOCOL 12), from two consecutive refreshes: once per crossing.
 * The own phone is skipped for "low" (Android warns itself) but included for "fully charged".
 * Charge limit (PROTOCOL 16): "Unplug <name> — 80 %" once per charge session (until it is seen unplugged).
 */
object BatteryAlerts {
    private const val PREFS = "orbit_alerts"
    private const val KEY_CHARGE = "charge_notified"

    fun check(context: Context, prev: OrbitState, cur: OrbitState, s: SettingsData) {
        if (Parked.CHARGE_LIMIT) chargeLimits(context, cur, s) // parked in v3
        if (prev.lastSyncAt == null || !(s.lowBatteryAlerts || s.fullChargeAlerts)) return
        val before = prev.devices.filter { live(it) }.associateBy { it.id }
        for (d in cur.devices) {
            if (d.hidden || !live(d)) continue
            val p = before[d.id]?.battery ?: continue
            val b = d.battery ?: continue
            when {
                s.lowBatteryAlerts && d.id != cur.selfId && Alerts.lowBatteryCrossed(p, b) ->
                    post(context, d, "${d.name} battery low", "${b.level}% left")
                s.fullChargeAlerts && Alerts.fullyCharged(p, b) ->
                    post(context, d, "${d.name} fully charged", "100% · you can unplug it")
            }
        }
    }

    private fun chargeLimits(context: Context, cur: OrbitState, s: SettingsData) {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val notified = prefs.getStringSet(KEY_CHARGE, emptySet()).orEmpty()
        var next = notified
        for (d in cur.devices) {
            val b = d.battery ?: continue
            if (!live(d)) continue
            if (!b.charging && !b.plugged) { next = next - d.id; continue } // session over
            val limit = s.chargeLimits[d.id] ?: continue
            if (d.hidden || d.id in next || b.level < limit) continue
            post(context, d, "Unplug ${d.name} — ${b.level} %", "Charge limit $limit % reached", "charge")
            next = next + d.id
        }
        if (next != notified) prefs.edit { putStringSet(KEY_CHARGE, next) }
    }

    private fun live(d: Device) = d.online && (!d.isAccessory || d.connected == true)

    private fun post(context: Context, d: Device, title: String, text: String, tag: String = "battery") {
        val n = Notifier.builder(context, Notifier.CH_ALERTS)
            .setContentTitle(title)
            .setContentText(text)
            .setAutoCancel(true)
            .setContentIntent(Notifier.openApp(context, d.id))
            .build()
        Notifier.post(context, "$tag:${d.id}", Notifier.ID_ITEM, n)
    }
}
