// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tags

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import androidx.core.net.toUri
import dev.orbit.shared.Tags

/**
 * "Find" on a Find Hub tag (docs/PHONE-LINK.md 5): Orbit can't ring or locate those (the ring key is held
 * encrypted in the Google account), so it opens Google's Find Hub app — or its Play Store page when missing, or
 * the web version as a last resort.
 */
object FindHub {
    /** The `<queries>` entry in the manifest makes this visible on Android 11+. */
    fun installed(context: Context): Boolean = context.packageManager.getLaunchIntentForPackage(Tags.FIND_HUB_PACKAGE) != null

    fun open(context: Context) {
        context.packageManager.getLaunchIntentForPackage(Tags.FIND_HUB_PACKAGE)?.let { if (start(context, it)) return }
        if (start(context, Intent(Intent.ACTION_VIEW, "market://details?id=${Tags.FIND_HUB_PACKAGE}".toUri()))) return
        if (start(context, Intent(Intent.ACTION_VIEW, "https://play.google.com/store/apps/details?id=${Tags.FIND_HUB_PACKAGE}".toUri()))) return
        start(context, Intent(Intent.ACTION_VIEW, Tags.FIND_HUB_WEB.toUri()))
    }

    private fun start(context: Context, i: Intent): Boolean = try {
        context.startActivity(i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        true
    } catch (_: ActivityNotFoundException) {
        false
    }
}
