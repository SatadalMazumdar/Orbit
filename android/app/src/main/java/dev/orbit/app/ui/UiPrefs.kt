// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import android.content.Context
import android.content.SharedPreferences
import androidx.core.content.edit
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** UI-only preferences (Appearance): kept out of OrbitSettings because nothing but the screens reads them. */
class UiPrefs private constructor(private val prefs: SharedPreferences) {
    private val _theme = MutableStateFlow(prefs.getString(THEME, THEME_SYSTEM) ?: THEME_SYSTEM)
    val theme: StateFlow<String> = _theme.asStateFlow()
    private val _reduceMotion = MutableStateFlow(prefs.getBoolean(REDUCE, false))
    val reduceMotion: StateFlow<Boolean> = _reduceMotion.asStateFlow()
    private val _homeStyle = MutableStateFlow(homeStyleOf(prefs.getString(HOME_STYLE, null)))
    /** What the glance page of Home looks like: [HOME_MINIMAL] (default), [HOME_RING] or [HOME_DETAILED]. */
    val homeStyle: StateFlow<String> = _homeStyle.asStateFlow()

    fun setTheme(value: String) {
        prefs.edit { putString(THEME, value) }
        _theme.value = value
    }

    fun setReduceMotion(on: Boolean) {
        prefs.edit { putBoolean(REDUCE, on) }
        _reduceMotion.value = on
    }

    fun setHomeStyle(value: String) {
        val v = homeStyleOf(value)
        prefs.edit { putString(HOME_STYLE, v) }
        _homeStyle.value = v
    }

    /** One-time flags (permission asked, hints shown). */
    fun flag(key: String): Boolean = prefs.getBoolean(key, false)
    fun setFlag(key: String) = prefs.edit { putBoolean(key, true) }
    fun clearFlag(key: String) = prefs.edit { remove(key) }

    /** The app version the guide last showed "New in" for (onboarding records it too); "" = never recorded. */
    fun seenVersion(): String = prefs.getString(SEEN_VERSION, "") ?: ""
    fun setSeenVersion(v: String) { if (v.isNotBlank()) prefs.edit { putString(SEEN_VERSION, v) } }

    companion object {
        const val THEME_SYSTEM = "system"
        const val THEME_DARK = "dark"
        const val THEME_LIGHT = "light"
        const val HOME_MINIMAL = "minimal"
        const val HOME_RING = "ring"
        const val HOME_DETAILED = "detailed"
        private const val THEME = "theme"
        private const val HOME_STYLE = "home_style"
        private const val REDUCE = "reduce_motion"
        private const val SEEN_VERSION = "seen_version"

        /** Unknown or missing (a newer build's style after a downgrade, a fresh install) = the calm default. */
        fun homeStyleOf(value: String?): String = value?.takeIf { it == HOME_RING || it == HOME_DETAILED } ?: HOME_MINIMAL

        @Volatile private var instance: UiPrefs? = null
        fun get(context: Context): UiPrefs = instance ?: synchronized(this) {
            instance ?: UiPrefs(context.applicationContext.getSharedPreferences("orbit_ui", Context.MODE_PRIVATE)).also { instance = it }
        }
    }
}
