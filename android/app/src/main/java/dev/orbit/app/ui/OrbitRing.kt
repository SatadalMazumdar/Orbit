// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.keyframes
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import dev.orbit.app.R
import dev.orbit.shared.Device
import dev.orbit.shared.Kinds
import dev.orbit.shared.ui.Motion
import dev.orbit.shared.ui.RingTokens
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.cos
import kotlin.math.min
import kotlin.math.sin

// REDESIGN 4.1: one ring per device. The arc is the battery (colored by level), lit online / dim offline, a dot
// orbits while charging, and one-shot pulses explain what just happened (sweep while an action is in flight, flash on
// done, shake on failure, ignite on wake, drain on shutdown). The widget draws the same [RingModel] statically.

enum class RingTone { Live, Warn, Bad, Offline }

/** What the ring shows for a device, independent of drawing (shared by Compose and the widget bitmap). */
@Immutable
data class RingModel(val fraction: Float, val thin: Boolean, val tone: RingTone, val online: Boolean, val charging: Boolean)

fun ringModel(d: Device): RingModel {
    val online = if (d.isAccessory) d.online && d.connected != false else d.online
    val b = d.battery ?: return RingModel(1f, thin = true, tone = if (online) RingTone.Live else RingTone.Offline, online, false)
    val level = b.level.coerceIn(0, 100)
    val charging = b.charging && online
    val tone = when {
        !online -> RingTone.Offline
        charging -> RingTone.Live
        level <= RingTokens.lowBad -> RingTone.Bad
        level <= RingTokens.lowWarn -> RingTone.Warn
        else -> RingTone.Live
    }
    return RingModel((level / 100f).coerceAtLeast(0.02f), thin = false, tone = tone, online = online, charging = charging)
}

enum class RingPulse { Pending, Done, Failed, Wake, Drain }

/** A one-shot (or, for [RingPulse.Pending], ongoing) ring state; [seq] re-triggers the same pulse. */
@Immutable
data class RingSignal(val pulse: RingPulse, val seq: Long)

@Composable
fun ringColor(tone: RingTone): Color {
    val c = Orbit.colors
    return when (tone) {
        RingTone.Live -> c.live
        RingTone.Warn -> c.warn
        RingTone.Bad -> c.bad
        RingTone.Offline -> c.offline
    }
}

/** The ring of [d] with its kind glyph in the middle. [hero]: the big ring of the device screen. */
@Composable
fun OrbitRing(d: Device, size: Dp, modifier: Modifier = Modifier, signal: RingSignal? = null, hero: Boolean = false) =
    OrbitRing(ringModel(d), Kinds.icon(d.kind), size, modifier, signal, hero)

@Composable
fun OrbitRing(m: RingModel, icon: Int?, size: Dp, modifier: Modifier = Modifier, signal: RingSignal? = null, hero: Boolean = false) {
    val c = Orbit.colors
    val reduced = Orbit.reducedMotion
    val density = LocalDensity.current
    val strokePx = with(density) { (if (hero) RingTokens.strokeHero else RingTokens.stroke).dp.toPx() * (if (m.thin) 0.6f else 1f) }

    val failedNow = signal?.pulse == RingPulse.Failed
    val color by animateColorAsState(if (failedNow) c.danger else ringColor(m.tone), motion(MotionKind.Smooth), label = "ringColor")
    val lit by animateFloatAsState(if (m.online) 1f else 0.45f, motion(MotionKind.Smooth), label = "lit")
    val fraction by animateFloatAsState(m.fraction, motion(MotionKind.Smooth), label = "fraction")

    val flash = remember { Animatable(0f) }
    val scale = remember { Animatable(1f) }
    val shake = remember { Animatable(0f) }
    val tick = remember { Animatable(0f) }
    val ignite = remember { Animatable(0f) }
    val igniteAlpha = remember { Animatable(0f) }
    val drain = remember { Animatable(1f) }
    val shakePx = with(density) { 6.dp.toPx() }

    suspend fun igniteNow() = kotlinx.coroutines.coroutineScope {
        if (reduced) return@coroutineScope
        ignite.snapTo(0f); igniteAlpha.snapTo(1f)
        ignite.animateTo(1f, tween(650))
        igniteAlpha.animateTo(0f, tween(350))
    }
    suspend fun drainNow() {
        if (reduced) return
        drain.snapTo(1f)
        drain.animateTo(0f, tween(700))
        drain.animateTo(1f, tween(400))
    }

    LaunchedEffect(signal) {
        when (signal?.pulse) {
            RingPulse.Done -> {
                if (reduced) { flash.snapTo(1f); delay(500); flash.snapTo(0f); return@LaunchedEffect }
                launch { scale.snapTo(1.08f); scale.animateTo(1f, OrbitSprings.bouncy()) }
                flash.snapTo(1f)
                flash.animateTo(0f, tween(800))
            }
            RingPulse.Failed -> {
                tick.snapTo(1f)
                if (!reduced) shake.animateTo(0f, keyframes {
                    durationMillis = 420
                    -shakePx at 50; shakePx at 120; -shakePx * 0.7f at 190; shakePx * 0.7f at 260; -shakePx * 0.3f at 330; 0f at 420
                })
                delay(1200)
                tick.animateTo(0f, tween(Motion.reducedMs))
            }
            RingPulse.Wake -> igniteNow()
            RingPulse.Drain -> drainNow()
            RingPulse.Pending, null -> {}
        }
    }
    // Live state changes are moments too: a device coming online ignites, one going away drains.
    var prevOnline by remember { mutableStateOf<Boolean?>(null) }
    LaunchedEffect(m.online) {
        val before = prevOnline
        prevOnline = m.online
        if (before == false && m.online) igniteNow()
        if (before == true && !m.online) drainNow()
    }

    // Loops only while the screen is visible (idle CPU ~0 when hidden) and never with reduced motion.
    val visible by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val looping = !reduced && visible.isAtLeast(Lifecycle.State.STARTED)
    val pending = signal?.pulse == RingPulse.Pending
    val orbitAngle = if (m.charging && looping) {
        val t = rememberInfiniteTransition(label = "orbit")
        t.animateFloat(0f, 360f, infiniteRepeatable(tween(RingTokens.orbitPeriodMs, easing = LinearEasing), RepeatMode.Restart), label = "orbitAngle").value
    } else 0f
    val sweepAngle = if (pending && looping) {
        val t = rememberInfiniteTransition(label = "sweep")
        t.animateFloat(0f, 360f, infiniteRepeatable(tween(900, easing = LinearEasing), RepeatMode.Restart), label = "sweepAngle").value
    } else 0f

    val track = c.line
    val glyphTint = if (m.online) c.text else c.faint
    Box(
        modifier.size(size).graphicsLayer {
            translationX = shake.value
            scaleX = scale.value
            scaleY = scale.value
        },
        contentAlignment = Alignment.Center,
    ) {
        Canvas(Modifier.matchParentSize()) {
            val inset = strokePx * 2.2f
            val d = min(this.size.width, this.size.height) - inset * 2
            val topLeft = Offset((this.size.width - d) / 2, (this.size.height - d) / 2)
            val arcSize = Size(d, d)
            val radius = d / 2
            val center = Offset(this.size.width / 2, this.size.height / 2)
            fun arc(col: Color, start: Float, sweep: Float, width: Float = strokePx, alpha: Float = 1f) = drawArc(
                col, start, sweep, false, topLeft, arcSize, alpha = alpha.coerceIn(0f, 1f), style = Stroke(width, cap = StrokeCap.Round),
            )
            // track
            drawCircle(track, radius, center, style = Stroke(strokePx * if (m.thin) 1f else 0.9f), alpha = 0.9f)
            // soft glow while lit
            if (m.online && !m.thin) arc(color, -90f, 360f * fraction * drain.value, strokePx * 3.2f, 0.10f * lit)
            // battery arc (or the thin AC / unknown ring)
            arc(color, -90f, 360f * fraction * drain.value, strokePx, lit)
            // ignite: brightness grows from the bottom around both sides
            if (igniteAlpha.value > 0f) {
                val sweep = 360f * ignite.value
                arc(c.live, 90f - sweep / 2, sweep, strokePx * 1.6f, igniteAlpha.value)
            }
            // done flash
            if (flash.value > 0f) arc(c.ok, -90f, 360f, strokePx * (1f + 1.8f * flash.value), flash.value * 0.85f)
            // in flight
            if (pending) {
                if (looping) arc(c.text, sweepAngle - 90f, 80f, strokePx * 1.2f, 0.95f)
                else arc(c.muted, -90f, 270f, strokePx * 1.2f, 0.9f)
            }
            // error tick at the top
            if (tick.value > 0f) arc(c.danger, -110f, 40f, strokePx * 1.8f, tick.value)
            // charging orbit dot
            if (m.charging) orbitDot(center, radius, if (looping) orbitAngle else 0f, strokePx, c.live)
        }
        if (icon != null) Glyph(icon, glyphTint, size * 0.36f)
        if (m.charging && !looping) {
            Box(Modifier.size(size).graphicsLayer { translationX = 0f }, contentAlignment = Alignment.BottomCenter) {
                Glyph(R.drawable.ic_battery_charging, c.live, size * 0.2f)
            }
        }
    }
}

private fun DrawScope.orbitDot(center: Offset, radius: Float, angleDeg: Float, stroke: Float, color: Color) {
    val a = Math.toRadians((angleDeg - 90f).toDouble())
    val p = Offset(center.x + radius * cos(a).toFloat(), center.y + radius * sin(a).toFloat())
    drawCircle(color.copy(alpha = 0.25f), stroke * 2.6f, p)
    drawCircle(color, stroke * 1.3f, p)
}
