// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.find

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.core.net.toUri
import dev.orbit.shared.Location

/**
 * "Open companion app" for earbuds / headphones / watch (PROTOCOL 12): the first installed of realme Link,
 * HeyTap headset, OPPO Melody, else a Play Store search. Noise-cancelling modes use realme's closed protocol, so
 * Orbit only hands over to that app.
 */
object CompanionApp {
    val PACKAGES = listOf("com.realme.link", "com.heytap.headset", "com.oplus.melody")

    fun installed(context: Context): String? =
        PACKAGES.firstOrNull { context.packageManager.getLaunchIntentForPackage(it) != null }

    fun open(context: Context, deviceName: String?) {
        installed(context)?.let { pkg ->
            context.packageManager.getLaunchIntentForPackage(pkg)?.let { start(context, it); return }
        }
        val q = Uri.encode(if (deviceName?.contains("realme", true) != false) "realme link" else "$deviceName app")
        val market = Intent(Intent.ACTION_VIEW, "market://search?q=$q&c=apps".toUri())
        if (!start(context, market)) start(context, Intent(Intent.ACTION_VIEW, "https://play.google.com/store/search?q=$q&c=apps".toUri()))
    }

    private fun start(context: Context, i: Intent): Boolean = try {
        context.startActivity(i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        true
    } catch (_: ActivityNotFoundException) {
        false
    }
}

/** Opens a last-seen spot: a map app via `geo:`, else Google Maps on the web. */
object MapLink {
    fun open(context: Context, loc: Location) {
        val flags = Intent.FLAG_ACTIVITY_NEW_TASK
        try {
            context.startActivity(Intent(Intent.ACTION_VIEW, loc.geoUri.toUri()).addFlags(flags))
        } catch (_: ActivityNotFoundException) {
            runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, loc.mapsUrl.toUri()).addFlags(flags)) }
        }
    }
}
