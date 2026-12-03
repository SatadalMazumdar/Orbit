// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import android.content.Context
import android.content.Intent
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import dev.orbit.app.R
import dev.orbit.app.data.OrbitState
import dev.orbit.app.quick.QuickActivity
import dev.orbit.shared.Actions
import dev.orbit.shared.Quick
import dev.orbit.shared.QuickAction

/** REDESIGN 3: launcher shortcuts generated from the user's Shortcuts (first 4), next to the static ones. */
object ShortcutSync {
    private const val MAX = 4

    fun push(context: Context, pins: List<QuickAction>, st: OrbitState) {
        val shortcuts = pins.take(MAX).map { q ->
            val info = Quick.describe(q, st.devices, st.scenes)
            val label = info.title.ifBlank { "Shortcut" }
            ShortcutInfoCompat.Builder(context, "pin:" + q.id)
                .setShortLabel(label.take(24))
                .setLongLabel(listOf(info.title, info.subtitle).filter { it.isNotBlank() }.joinToString(" · ").take(48).ifBlank { label })
                .setIcon(IconCompat.createWithResource(context, icon(q)))
                .setIntent(QuickActivity.intent(context, q.id).setAction(Intent.ACTION_VIEW))
                .build()
        }
        ShortcutManagerCompat.setDynamicShortcuts(context, shortcuts)
    }

    private fun icon(q: QuickAction): Int = when {
        q is QuickAction.SendClipboard -> R.drawable.shortcut_clipboard
        q is QuickAction.RunScene -> R.drawable.shortcut_sleep
        q is QuickAction.OnDevice && q.action == Actions.RING -> R.drawable.shortcut_ring
        q is QuickAction.OnDevice && q.action == Actions.SLEEP -> R.drawable.shortcut_sleep
        q is QuickAction.AllPcs && q.action == Actions.SLEEP -> R.drawable.shortcut_sleep
        q is QuickAction.OnDevice && q.action == Actions.HIBERNATE -> R.drawable.shortcut_hibernate
        q is QuickAction.AllPcs && q.action == Actions.HIBERNATE -> R.drawable.shortcut_hibernate
        else -> R.drawable.shortcut_lock
    }
}
