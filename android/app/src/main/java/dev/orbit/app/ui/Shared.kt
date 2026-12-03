// SPDX-License-Identifier: GPL-3.0-or-later
@file:OptIn(ExperimentalSharedTransitionApi::class)

package dev.orbit.app.ui

import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.BoundsTransform
import androidx.compose.animation.ExperimentalSharedTransitionApi
import androidx.compose.animation.SharedTransitionScope
import androidx.compose.animation.core.spring
import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.Modifier
import dev.orbit.shared.ui.Motion

/** The app's SharedTransitionLayout and the AnimatedContent scope of the current screen (tile → device morph). */
val LocalSharedScope = compositionLocalOf<SharedTransitionScope?> { null }
val LocalScreenScope = compositionLocalOf<AnimatedVisibilityScope?> { null }

/**
 * Shares this element across screens under [key] (ring and name of a device; the player). No-op outside the
 * shared layout and with reduced motion (screens then crossfade).
 */
@Composable
fun Modifier.shared(key: String, bounds: Boolean = false): Modifier {
    val shared = LocalSharedScope.current ?: return this
    val screen = LocalScreenScope.current ?: return this
    if (Orbit.reducedMotion) return this
    return with(shared) {
        val state = rememberSharedContentState(key)
        val transform = BoundsTransform { _, _ -> spring(Motion.smoothDamping, Motion.smoothStiffness) }
        if (bounds) this@shared.sharedBounds(state, screen, boundsTransform = transform, resizeMode = SharedTransitionScope.ResizeMode.RemeasureToBounds)
        else this@shared.sharedElement(state, screen, boundsTransform = transform)
    }
}
