// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.widget

import android.content.Context
import androidx.datastore.preferences.core.longPreferencesKey
import androidx.glance.appwidget.GlanceAppWidgetManager
import androidx.glance.appwidget.state.updateAppWidgetState

/** Re-renders every Orbit widget instance (they read OrbitRepository.cachedState). */
object Widgets {
    /**
     * Bumped on every update: a running Glance session only recomposes readers of its state when that state
     * changes, and the widget reads the cached OrbitState during composition.
     */
    internal val TICK = longPreferencesKey("tick")

    suspend fun updateAll(context: Context) {
        val manager = GlanceAppWidgetManager(context)
        for (make in PACK.values) {
            val widget = make()
            for (id in manager.getGlanceIds(widget.javaClass)) {
                updateAppWidgetState(context, id) { it[TICK] = System.currentTimeMillis() }
                widget.update(context, id)
            }
        }
    }
}
