// SPDX-License-Identifier: GPL-3.0-or-later
@file:OptIn(ExperimentalMaterial3Api::class)

package dev.orbit.app.ui

import android.content.Context
import android.database.ContentObserver
import android.os.Handler
import android.os.Looper
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.ripple.RippleAlpha
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LocalRippleConfiguration
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RippleConfiguration
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.orbit.app.R
import dev.orbit.shared.ui.DarkTokens
import dev.orbit.shared.ui.LightTokens
import dev.orbit.shared.ui.Motion
import dev.orbit.shared.ui.Radius
import dev.orbit.shared.ui.TypeSize

/**
 * design/tokens.json colors (generated Tokens.kt). Layers: [bg] → [surface] (tiles, panels) → [raised] (buttons,
 * chips) → [raisedHover]. [live] is the one accent for online / charging; status colors only for battery and errors.
 */
@Immutable
data class OrbitColors(
    val bg: Color, val surface: Color, val raised: Color, val raisedHover: Color, val line: Color, val text: Color,
    val muted: Color, val faint: Color, val live: Color, val ok: Color, val warn: Color, val bad: Color, val danger: Color,
    val accent: Color, val accentText: Color, val offline: Color, val glass: Color, val isDark: Boolean,
) {
    /** v2 names (ShareActivity, ScreenActivity, consent screens). */
    val panel: Color get() = surface
    val panelHover: Color get() = raised
}

private fun c(argb: Long) = Color(argb)

// `faint` is lifted to >= 4.5:1 on bg and surface (WCAG AA for small text); the token value is for hairline-ish
// decoration only and fails AA as text (#71717A on #09090B is ~4.1:1, #A1A1AA on #FAFAFA ~2.5:1).
val DarkColors = with(DarkTokens) {
    OrbitColors(c(bg), c(surface), c(raised), c(raisedHover), c(line), c(text), c(muted), Color(0xFF8A8A93), c(live), c(ok),
        c(warn), c(bad), c(danger), c(accent), c(accentText), c(offline), c(glass), true)
}

val LightColors = with(LightTokens) {
    OrbitColors(c(bg), c(surface), c(raised), c(raisedHover), c(line), c(text), c(muted), Color(0xFF6B6B74), c(live), c(ok),
        c(warn), c(bad), c(danger), c(accent), c(accentText), c(offline), c(glass), false)
}

private val LocalOrbitColors = staticCompositionLocalOf { DarkColors }
private val LocalReducedMotion = staticCompositionLocalOf { false }

object Orbit {
    val colors: OrbitColors @Composable @ReadOnlyComposable get() = LocalOrbitColors.current
    /** System "Remove animations" or Orbit's own "Reduce motion": crossfades only, no loops, no overshoot. */
    val reducedMotion: Boolean @Composable @ReadOnlyComposable get() = LocalReducedMotion.current
}

/** REDESIGN 4.4 motion tokens as Compose specs. Use the @Composable [motion] helpers in UI code (they honour reduced motion). */
object OrbitSprings {
    fun <T> snappy(): FiniteAnimationSpec<T> = spring(Motion.snappyDamping, Motion.snappyStiffness)
    fun <T> smooth(): FiniteAnimationSpec<T> = spring(Motion.smoothDamping, Motion.smoothStiffness)
    fun <T> bouncy(): FiniteAnimationSpec<T> = spring(Motion.bouncyDamping, Motion.bouncyStiffness)
    fun <T> reduced(): FiniteAnimationSpec<T> = tween(Motion.reducedMs)
}

enum class MotionKind { Snappy, Smooth, Bouncy }

/** The spring for [kind], or a short tween with reduced motion. */
@Composable
@ReadOnlyComposable
fun <T> motion(kind: MotionKind): FiniteAnimationSpec<T> = if (Orbit.reducedMotion) OrbitSprings.reduced() else when (kind) {
    MotionKind.Snappy -> OrbitSprings.snappy()
    MotionKind.Smooth -> OrbitSprings.smooth()
    MotionKind.Bouncy -> OrbitSprings.bouncy()
}

val Geist = FontFamily(
    Font(R.font.geist_regular, FontWeight.Normal),
    Font(R.font.geist_medium, FontWeight.Medium),
    Font(R.font.geist_semibold, FontWeight.SemiBold),
)

/** Tabular figures for battery %, latency, timers. */
val Tabular = TextStyle(fontFeatureSettings = "tnum")

private fun style(size: Float, weight: FontWeight = FontWeight.Normal, line: Float = size * 1.4f) =
    TextStyle(fontFamily = Geist, fontSize = size.sp, fontWeight = weight, lineHeight = line.sp)

private val OrbitTypography = Typography(
    displayLarge = style(40f, FontWeight.SemiBold), displayMedium = style(34f, FontWeight.SemiBold),
    displaySmall = style(TypeSize.hero.toFloat(), FontWeight.SemiBold), headlineLarge = style(26f, FontWeight.SemiBold),
    headlineMedium = style(24f, FontWeight.SemiBold), headlineSmall = style(22f, FontWeight.SemiBold),
    titleLarge = style(TypeSize.title.toFloat(), FontWeight.SemiBold), titleMedium = style(16f, FontWeight.Medium),
    titleSmall = style(TypeSize.label.toFloat(), FontWeight.Medium),
    bodyLarge = style(15f), bodyMedium = style(TypeSize.body.toFloat()), bodySmall = style(13f),
    labelLarge = style(TypeSize.body.toFloat(), FontWeight.Medium), labelMedium = style(TypeSize.meta.toFloat(), FontWeight.Medium),
    labelSmall = style(11f, FontWeight.Medium).copy(letterSpacing = 0.06.em),
)

private val OrbitShapes = Shapes(
    extraSmall = RoundedCornerShape(8.dp), small = RoundedCornerShape(Radius.button.dp), medium = RoundedCornerShape(Radius.card.dp),
    large = RoundedCornerShape(Radius.tile.dp), extraLarge = RoundedCornerShape(Radius.island.dp),
)

private fun scheme(c: OrbitColors): ColorScheme {
    val base = if (c.isDark) darkColorScheme() else lightColorScheme()
    return base.copy(
        primary = c.accent, onPrimary = c.accentText, primaryContainer = c.surface, onPrimaryContainer = c.text,
        inversePrimary = c.accentText, secondary = c.muted, onSecondary = c.bg, secondaryContainer = c.raised,
        onSecondaryContainer = c.text, tertiary = c.live, onTertiary = c.bg, tertiaryContainer = c.surface,
        onTertiaryContainer = c.text, background = c.bg, onBackground = c.text, surface = c.bg, onSurface = c.text,
        surfaceVariant = c.surface, onSurfaceVariant = c.muted, surfaceTint = Color.Transparent,
        inverseSurface = c.text, inverseOnSurface = c.bg, error = c.danger, onError = Color.White,
        errorContainer = c.surface, onErrorContainer = c.danger, outline = c.line, outlineVariant = c.line,
        scrim = Color.Black, surfaceBright = c.raised, surfaceDim = c.bg, surfaceContainer = c.surface,
        surfaceContainerHigh = c.raised, surfaceContainerHighest = c.raisedHover, surfaceContainerLow = c.surface,
        surfaceContainerLowest = c.bg,
    )
}

private fun animationsOff(context: Context): Boolean =
    runCatching { android.provider.Settings.Global.getFloat(context.contentResolver, android.provider.Settings.Global.ANIMATOR_DURATION_SCALE, 1f) }
        .getOrDefault(1f) == 0f

/**
 * Dark-first theme from the generated tokens. [dark] null = Appearance setting (system by default). Reduced motion
 * follows the system animator scale (observed live) or Orbit's own Appearance switch.
 */
@Composable
fun OrbitTheme(dark: Boolean? = null, content: @Composable () -> Unit) {
    val context = LocalContext.current
    val prefs = remember { UiPrefs.get(context) }
    val theme by prefs.theme.collectAsStateWithLifecycle()
    val reduceOwn by prefs.reduceMotion.collectAsStateWithLifecycle()
    val system = isSystemInDarkTheme()
    val isDark = dark ?: when (theme) {
        UiPrefs.THEME_DARK -> true
        UiPrefs.THEME_LIGHT -> false
        else -> system
    }
    val c = if (isDark) DarkColors else LightColors
    val ripple = RippleConfiguration(c.text, RippleAlpha(0.10f, 0.08f, 0.05f, 0.10f))
    var off by remember { mutableStateOf(animationsOff(context)) }
    DisposableEffect(context) {
        val resolver = context.contentResolver
        val observer = object : ContentObserver(Handler(Looper.getMainLooper())) {
            override fun onChange(selfChange: Boolean) { off = animationsOff(context) }
        }
        val uri = android.provider.Settings.Global.getUriFor(android.provider.Settings.Global.ANIMATOR_DURATION_SCALE)
        val registered = runCatching { resolver.registerContentObserver(uri, false, observer) }.isSuccess
        off = animationsOff(context)
        onDispose { if (registered) runCatching { resolver.unregisterContentObserver(observer) } }
    }
    CompositionLocalProvider(LocalOrbitColors provides c, LocalReducedMotion provides (off || reduceOwn)) {
        MaterialTheme(colorScheme = scheme(c), typography = OrbitTypography, shapes = OrbitShapes) {
            CompositionLocalProvider(LocalRippleConfiguration provides ripple, content = content)
        }
    }
}
