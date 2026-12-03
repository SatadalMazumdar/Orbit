// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.rules

import android.content.Context
import android.util.Log
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.find.LastSeen
import dev.orbit.app.msg.Messenger
import dev.orbit.app.phonelink.PhoneLeftBehind
import dev.orbit.app.phonelink.PhoneStore
import dev.orbit.app.notify.Notifier
import dev.orbit.shared.AccessoryStateBody
import dev.orbit.shared.ApiResult
import dev.orbit.shared.Msgs
import dev.orbit.shared.Rules
import dev.orbit.shared.Times

/** Smart triggers (PROTOCOL 26), accessory side: `accessory_state` out, the PCs' `left_behind_alerts` switch in. */
object AccessoryEvents {
    private const val TAG = "OrbitTriggers"

    /**
     * ACL connect / disconnect of a bonded device ([id] / [name] / [kind] as in `Report.accessories`): one
     * `accessory_state` to "*" through a PC when the phone lists it as an accessory. Fire-and-forget (one attempt).
     */
    suspend fun onAcl(context: Context, id: String, name: String, kind: String, connected: Boolean) {
        val app = context.applicationContext
        val s = OrbitSettings.get(app).snapshot()
        if (s.agents.isEmpty() || !Rules.listedAccessory(id, kind, s.shownBluetooth)) return
        val body = AccessoryStateBody(id = id, name = name, kind = kind, connected = connected, at = Times.now())
        val r = runCatching { Messenger.sendViaPc(app, Messenger.create(app, Msgs.ACCESSORY_STATE, Msgs.ALL, body)) }.getOrNull()
        if (r !is ApiResult.Ok) Log.i(TAG, "accessory_state for $id not sent")
    }

    /**
     * `left_behind_alerts` from a paired PC (the caller checked): sets the master switch silently. Off also drops
     * every armed accessory watch and posted alert, and the other phones' left-behind alerts.
     */
    suspend fun setLeftBehindAll(context: Context, on: Boolean, fromName: String) {
        val app = context.applicationContext
        apply(app, on)
        Log.i(TAG, "left-behind alerts switched ${if (on) "on" else "off"} by $fromName")
    }

    /** The master switch (Settings or a PC). */
    suspend fun apply(app: Context, on: Boolean) {
        val settings = OrbitSettings.get(app)
        settings.setLeftBehindAll(on)
        if (on) return
        for (id in settings.snapshot().memos.keys) runCatching { LastSeen.stopWatching(app, id) }
        for (p in PhoneStore.get(app).value.phones) Notifier.cancel(app, PhoneLeftBehind.tag(p.id), Notifier.ID_ITEM)
    }
}
