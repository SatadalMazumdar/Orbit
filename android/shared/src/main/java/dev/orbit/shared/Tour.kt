// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable

// "What Orbit can do": the PC dashboard's tour (agent/web/ui/src/lib/shared/tour.json, bundled as an app asset),
// parsed and timed here so the logic is plain JVM code. The app draws it (app ui/Tour.kt).

@Serializable
data class TourScene(val id: String = "", val icon: String = "", val h: String = "", val p: String = "")

@Serializable
data class TourFeature(val icon: String = "", val label: String = "", val kbd: Boolean = false)

@Serializable
data class TourData(val scenes: List<TourScene> = emptyList(), val features: List<TourFeature> = emptyList())

object Tour {
    /** One scene's time on screen with auto-advance (the PC's TOUR_MS). */
    const val STEP_MS = 4500L
    /** The id of the closing feature-wall scene. */
    const val WALL = "wall"
    /** The phone has no ⌘: `{mod}` in the copy reads "Ctrl" (the PC's palette shortcut). */
    const val PHONE_MOD = "Ctrl"
    /** A frame gap longer than this (resume, jank) only counts this much, so a hiccup never skips a scene. */
    const val MAX_FRAME_MS = 100L

    fun modText(s: String, mod: String = PHONE_MOD): String = s.replace("{mod}", mod)

    /** tour.json → scenes and features with `{mod}` replaced; scenes without a headline are dropped. Empty on bad JSON. */
    fun parse(json: String, mod: String = PHONE_MOD): TourData = runCatching {
        val d = OrbitJson.decodeFromString<TourData>(json)
        TourData(
            d.scenes.filter { it.h.isNotBlank() }.map { it.copy(h = modText(it.h, mod), p = modText(it.p, mod)) },
            d.features.filter { it.label.isNotBlank() }.map { it.copy(label = modText(it.label, mod)) },
        )
    }.getOrDefault(TourData())

    /** The scene index [d] steps from [i], clamped to the ends (the tour stops on its last scene). */
    fun step(i: Int, d: Int, n: Int): Int = if (n <= 0) 0 else (i + d).coerceIn(0, n - 1)

    /** "6 / 27" for index 5. */
    fun counter(i: Int, n: Int): String = "${step(i, 0, n) + 1} / ${n.coerceAtLeast(0)}"

    /** Auto-advance runs only without reduced motion and while nothing holds the tour. */
    fun autoAdvance(reduced: Boolean, paused: Boolean): Boolean = !reduced && !paused

    /** Where the auto-advance clock is: scene [index] and how far through it (0..1). */
    data class Clock(val index: Int, val progress: Float)

    /**
     * Advances the clock of scene [index] at [progress] by [dtMs]: a finished scene moves to the next one at 0, the
     * last one stays full. Negative or huge frame gaps are clamped ([MAX_FRAME_MS]).
     */
    fun tick(index: Int, progress: Float, dtMs: Long, n: Int, stepMs: Long = STEP_MS): Clock {
        if (n <= 0) return Clock(0, 0f)
        val i = step(index, 0, n)
        val p = progress.coerceIn(0f, 1f) + dtMs.coerceIn(0L, MAX_FRAME_MS).toFloat() / stepMs.coerceAtLeast(1L)
        return when {
            p < 1f -> Clock(i, p)
            i < n - 1 -> Clock(i + 1, 0f)
            else -> Clock(i, 1f)
        }
    }

    /** A horizontal swipe of at least [minPx] that is more sideways than vertical → +1 (next) / -1 (back), else 0. */
    fun swipeDir(dx: Float, dy: Float, minPx: Float): Int {
        if (kotlin.math.abs(dx) < minPx || kotlin.math.abs(dx) < kotlin.math.abs(dy) * 1.2f) return 0
        return if (dx < 0) 1 else -1
    }

    /** A tap at [x] of [width]: the left third goes back, the rest goes forward (like stories). */
    fun tapDir(x: Float, width: Float): Int = if (width > 0f && x < width / 3f) -1 else 1
}
