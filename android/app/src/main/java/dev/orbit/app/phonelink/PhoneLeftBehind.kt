// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.phonelink

import android.content.Context
import android.os.SystemClock
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.data.SettingsData
import dev.orbit.app.find.LeftBehindHealth
import dev.orbit.app.find.Locator
import dev.orbit.app.find.WifiHere
import dev.orbit.shared.Format
import dev.orbit.shared.Geo
import dev.orbit.shared.LeftBehindSignals
import dev.orbit.shared.Location
import dev.orbit.shared.PhoneApart
import dev.orbit.shared.Transport
import java.time.Instant
import java.util.concurrent.ConcurrentHashMap

/**
 * Left-behind between phones (PHONE-LINK 4), run after every refresh. Same approach as the accessory rules
 * (find/LastSeen): free signals first — the other phone answering over the home network or Bluetooth, or both on the
 * same Wi-Fi name, means "together", no fix; this phone off the Wi-Fi they were on together counts towards "apart" —
 * and this phone's own fix only once they might have separated (cached fix first, a fresh one at most every
 * [FIX_EVERY_MS]). [LeftBehindSignals] weighs them (200 m + accuracy). Per-phone switch ([PairedPhone.leftBehind]);
 * the other phone's location only when it shares it with this one.
 */
object PhoneLeftBehind {
    private const val FIX_EVERY_MS = 2 * 60_000L
    private val fixAt = ConcurrentHashMap<String, Long>()

    fun tag(phoneId: String) = "phone-left:$phoneId"

    suspend fun onSync(ctx: Context) {
        val s = OrbitSettings.get(ctx).snapshot()
        // ---- Smart triggers (PROTOCOL 26) ---- the "Left-behind alerts" master switch covers the other phones too
        if (!s.leftBehindAll) return
        // ---- end Smart triggers ----
        val store = PhoneStore.get(ctx)
        val link = PhoneLink.get(ctx)
        val phones = store.value.phones.filter { it.leftBehind }
        if (phones.isEmpty()) return
        val wifi = WifiHere.now(ctx)
        for (p in phones) runCatching { check(ctx, s, wifi, store, link, p) }
    }

    private suspend fun check(ctx: Context, s: SettingsData, wifi: WifiHere, store: PhoneStore, link: PhoneLink, p: PairedPhone) {
        val now = System.currentTimeMillis()
        val snap = link.snapshot(p.id)
        val reachable = link.fresh(snap, p.id)
        // The home network or Bluetooth reaching it = in the same place; Tailscale says nothing about where it is.
        val near = reachable && (snap?.via == Transport.LAN || snap?.via == Transport.BLUETOOTH)
        val peer = snap?.devices?.firstOrNull()
        val peerFix = peer?.location
        // Both phones on the same Wi-Fi name (each needs location to read it; the other only sends it when shown).
        val sameSsid = reachable && wifi.ssid != null && wifi.ssid == peer?.network?.ssid
        val memo0 = store.value.apart[p.id] ?: PhoneApart.Memo()
        val inWindow = memo0.togetherAt?.let { now - it <= PhoneApart.WINDOW_MS } == true
        // Our own position: only needed to compare with theirs, or once they might have separated.
        var mine: Location? = if (!near && !sameSsid && (peerFix != null || inWindow)) Locator.last(ctx) else null
        var together = PhoneApart.together(near, mine, peerFix, sameSsid)
        var memo = store.editApart(p.id) { PhoneApart.observe(it, now, together, mine, peerFix, wifi.print, wifi.bssid) }.apart[p.id] ?: return
        val wifiState = LeftBehindSignals.wifi(memo.bssid, memo.wifi, wifi.bssid, wifi.print)
        val label = WifiHere.label(s, memo.wifi, null)
        fun assess() = PhoneApart.assess(memo, now, reachable, together, mine, wifiState, p.name, label)
        var (v, a) = assess()
        if (v != PhoneApart.Verdict.NONE && (mine == null || stale(mine, now))) {
            val last = fixAt[p.id] ?: 0L
            if (SystemClock.elapsedRealtime() - last >= FIX_EVERY_MS) {
                fixAt[p.id] = SystemClock.elapsedRealtime()
                Locator.current(ctx)?.let { mine = it }
                // The fresh fix may put them together after all (the cached one was old): say so before judging.
                together = PhoneApart.together(near, mine, peerFix, sameSsid)
                if (together) memo = store.editApart(p.id) { PhoneApart.observe(it, now, true, mine, peerFix, wifi.print, wifi.bssid) }.apart[p.id] ?: return
                val again = assess()
                v = again.first; a = again.second
            } else if (mine != null && stale(mine, now)) v = PhoneApart.Verdict.WAIT
        }
        // For Settings: the newest check that a rule applied to (inside the window, not together, not alerted yet).
        a?.let {
            val out = when {
                v == PhoneApart.Verdict.ALERT -> LeftBehindHealth.Outcome.ALERT
                it.decision == LeftBehindSignals.Decision.LEFT_BEHIND -> LeftBehindHealth.Outcome.WAIT // old fix only
                else -> LeftBehindHealth.outcomeOf(it.decision)
            }
            LeftBehindHealth.recordCheck(ctx, p.name, out, it.reason)
        }
        if (v != PhoneApart.Verdict.ALERT) return
        val ref = if (reachable) memo.peerFix else memo.spot ?: memo.peerFix
        val here = mine
        store.editApart(p.id) { it.copy(alertedAt = now) }
        notify(ctx, p, memo.togetherAt ?: now, a?.reason, if (ref != null && here != null) Geo.distanceM(ref, here) else null, ref)
    }

    private fun stale(l: Location, now: Long) = (dev.orbit.shared.Times.parse(l.time)?.toEpochMilli() ?: 0L) < now - FIX_EVERY_MS

    private fun notify(ctx: Context, p: PairedPhone, since: Long, why: String?, meters: Double?, where: Location?) {
        // PROTOCOL 32: full screen with a beep on every device, answered on any one
        dev.orbit.app.find.LeftBehindAlert.raise(ctx, dev.orbit.shared.LeftBehindAlertBody(
            id = "phone:${p.id}", on = true, item = p.name, kind = dev.orbit.shared.LeftBehindAlerts.KIND_PHONE,
            place = "with you until ${Format.clock(Instant.ofEpochMilli(since))}" + (meters?.let { ", ${LeftBehindSignals.away(it)} away" } ?: ""),
            lat = where?.lat, lon = where?.lon, at = dev.orbit.shared.Times.now(), why = why), local = true)
    }
}
