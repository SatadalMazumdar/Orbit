// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.find

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.os.Build
import com.google.android.gms.location.CurrentLocationRequest
import com.google.android.gms.location.LocationServices
import com.google.android.gms.location.Priority
import com.google.android.gms.tasks.CancellationTokenSource
import dev.orbit.app.sync.granted
import dev.orbit.shared.Location
import dev.orbit.shared.Times
import kotlinx.coroutines.tasks.await
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Phone location through the fused provider (PROTOCOL 9/12). Everything returns null without permission or when
 * Play services has no fix. Battery: balanced-power (Wi-Fi/cell) fixes, never continuous updates, and one fresh fix
 * is shared by everything asking within a minute (watch + buds disconnecting together cost one fix, not two).
 */
object Locator {
    private const val SHARE_MS = 60_000L
    @Volatile private var recent: Pair<Long, Location>? = null

    fun hasPermission(context: Context): Boolean =
        granted(context, Manifest.permission.ACCESS_FINE_LOCATION) || granted(context, Manifest.permission.ACCESS_COARSE_LOCATION)

    /** Needed for fixes while Orbit is in the background (left-behind checks, disconnect spots). */
    fun hasBackground(context: Context): Boolean =
        hasPermission(context) && (Build.VERSION.SDK_INT < 29 || granted(context, Manifest.permission.ACCESS_BACKGROUND_LOCATION))

    /** The provider's cached last fix (cheap, no radio use). */
    @SuppressLint("MissingPermission") // checked by hasPermission
    suspend fun last(context: Context, source: String? = null): Location? {
        if (!hasPermission(context)) return null
        return runCatching {
            withTimeoutOrNull(3000) { LocationServices.getFusedLocationProviderClient(context).lastLocation.await() }
        }.getOrNull()?.let { from(it, source) }
    }

    /** A fresh fix (up to [timeoutMs], max age 2 min), falling back to [last]. */
    @SuppressLint("MissingPermission") // checked by hasPermission
    suspend fun current(context: Context, source: String? = null, timeoutMs: Long = 15_000): Location? {
        if (!hasPermission(context)) return null
        recent?.let { (at, loc) -> if (System.currentTimeMillis() - at < SHARE_MS) return loc.copy(source = source ?: loc.source) }
        val cts = CancellationTokenSource()
        val req = CurrentLocationRequest.Builder()
            .setPriority(Priority.PRIORITY_BALANCED_POWER_ACCURACY)
            .setMaxUpdateAgeMillis(120_000)
            .setDurationMillis(timeoutMs)
            .build()
        val fix = runCatching {
            withTimeoutOrNull(timeoutMs + 1000) {
                LocationServices.getFusedLocationProviderClient(context).getCurrentLocation(req, cts.token).await()
            }
        }.getOrNull()
        cts.cancel()
        fix?.let { recent = System.currentTimeMillis() to from(it, null) }
        return fix?.let { from(it, source) } ?: last(context, source)
    }

    /** A platform fix (fused, geofence trigger) as a wire [Location]. */
    fun from(l: android.location.Location, source: String?) = Location(
        lat = l.latitude,
        lon = l.longitude,
        accuracyM = if (l.hasAccuracy()) l.accuracy.toInt() else null,
        time = Times.formatMillis(l.time),
        source = source ?: if (l.hasAccuracy() && l.accuracy <= 50) "gps" else "network",
    )
}
