// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.quick

import android.annotation.SuppressLint
import android.app.PendingIntent
import android.content.Intent
import android.os.Build
import android.service.quicksettings.TileService

// REDESIGN 3: of the Quick Settings tiles only "Send clipboard" (share/Clipboard.kt) stays; Ring PC, Scene and
// Media-on-PC were folded into Shortcuts and the widget.

/** Opens [intent] from a Quick Settings tile (collapsing the shade), after unlocking when the phone is locked. */
@SuppressLint("StartActivityAndCollapseDeprecated")
fun TileService.launchCollapsed(intent: Intent) {
    val launch = {
        if (Build.VERSION.SDK_INT >= 34) {
            startActivityAndCollapse(PendingIntent.getActivity(this, intent.data.hashCode(), intent, PendingIntent.FLAG_IMMUTABLE))
        } else {
            @Suppress("DEPRECATION") startActivityAndCollapse(intent)
        }
    }
    if (isLocked) unlockAndRun(launch) else launch()
}
