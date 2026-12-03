// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tags

import android.content.Context
import dev.orbit.shared.TagGatt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** After the system dialog: connect once and check what the tag speaks before it is added (docs/PHONE-LINK.md 5). */
object TagSetup {
    class Checked(val picked: TagPairing.Picked, val features: TagGatt.Features, val battery: Int?)

    sealed interface Result {
        data class Ok(val checked: Checked) : Result
        /** Connected, but no Immediate Alert: a proprietary tag (its own app). The association is already dropped. */
        data object Unsupported : Result
        data class Failed(val message: String) : Result
    }

    suspend fun check(context: Context, picked: TagPairing.Picked): Result = withContext(Dispatchers.IO) {
        val app = context.applicationContext
        val c = TagGattClient(app, picked.mac, auto = false) { _, _ -> }
        if (!c.start()) return@withContext Result.Failed("Bluetooth is off")
        try {
            if (!c.awaitReady(15_000)) {
                TagPairing.disassociate(app, picked.mac, picked.associationId)
                return@withContext Result.Failed("Couldn't connect to the tag. Press its button to wake it and try again.")
            }
            val f = TagGatt.features(c.services())
            if (!f.ring) {
                TagPairing.disassociate(app, picked.mac, picked.associationId)
                return@withContext Result.Unsupported
            }
            val battery = if (f.battery) TagGatt.parseBattery(c.read(TagGatt.BATTERY, TagGatt.BATTERY_LEVEL)) else null
            Result.Ok(Checked(picked, f, battery))
        } finally {
            c.close(notify = false)
        }
    }

    /** "Not now" after a successful check: drop the association again. */
    fun cancel(context: Context, checked: Checked) =
        TagPairing.disassociate(context.applicationContext, checked.picked.mac, checked.picked.associationId)
}
