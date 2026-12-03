// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import dev.orbit.app.R
import dev.orbit.shared.Actions
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

/**
 * Press and hold [Actions.HOLD_MS] to run [onConfirm] (sign out, hibernate: can't be undone). The fill grows while
 * held; releasing early shows the hint via [content]'s flag. TalkBack: double-tap shows the hint, double-tap-and-hold
 * confirms.
 */
@Composable
fun HoldSurface(
    label: String, onConfirm: () -> Unit, modifier: Modifier = Modifier, shape: Shape = ButtonShape,
    enabled: Boolean = true, content: @Composable BoxScope.(hint: Boolean) -> Unit,
) {
    val c = Orbit.colors
    val scope = rememberCoroutineScope()
    val progress = remember { Animatable(0f) }
    var hint by remember { mutableStateOf(false) }
    val confirm by rememberUpdatedState(onConfirm)
    val haptics = rememberHaptics()
    val showHint: () -> Unit = {
        hint = true
        scope.launch { delay(2500); hint = false }
    }
    Box(
        modifier.clip(shape)
            .drawBehind {
                val p = progress.value
                if (p > 0f) drawRect(c.danger.copy(alpha = 0.28f), size = Size(size.width * p, size.height))
            }
            .pointerInput(enabled) {
                if (!enabled) return@pointerInput
                detectTapGestures(onPress = {
                    val job = scope.launch {
                        progress.snapTo(0f)
                        progress.animateTo(1f, tween(Actions.HOLD_MS.toInt(), easing = LinearEasing))
                        hint = false
                        haptics.confirm()
                        confirm()
                    }
                    tryAwaitRelease()
                    if (job.isActive) {
                        job.cancel()
                        showHint()
                    }
                    scope.launch { progress.snapTo(0f) }
                })
            }
            .semantics(mergeDescendants = true) {
                role = Role.Button
                stateDescription = "Hold to confirm"
                onClick("Hold to $label") { showHint(); true }
                onLongClick(label) { if (enabled) confirm(); enabled }
            },
    ) { content(hint) }
}

/** Neutral / ✓ / ✕ message at the bottom (polite live region). */
@Composable
fun ToastHost(toast: Toast?, modifier: Modifier = Modifier) {
    val last = remember { arrayOfNulls<Toast>(1) }
    if (toast != null) last[0] = toast
    val reduced = Orbit.reducedMotion
    AnimatedVisibility(
        visible = toast != null, modifier = modifier,
        enter = if (reduced) fadeIn(tween(120)) else fadeIn(tween(140)) + slideInVertically(OrbitSprings.smooth()) { it / 2 },
        exit = if (reduced) fadeOut(tween(120)) else fadeOut(tween(140)) + slideOutVertically(tween(160)) { it / 3 },
    ) {
        val t = last[0] ?: return@AnimatedVisibility
        val c = Orbit.colors
        Row(
            Modifier.padding(16.dp).clip(PillShape).background(c.raised)
                .semantics { liveRegion = LiveRegionMode.Polite }
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            t.ok?.let { ok -> Glyph(if (ok) R.drawable.ic_check else R.drawable.ic_close, if (ok) c.ok else c.bad, 16.dp) }
            if (t.ok != null) Spacer(Modifier.width(8.dp))
            Text(t.text, style = MaterialTheme.typography.bodyMedium, color = c.text)
        }
    }
}

/** "Shutting down Desk PC · 8 s · Undo" until [UndoOffer.until] (V3-API 2 `undoUntil`). */
@Composable
fun UndoSnackbar(offer: UndoOffer?, onUndo: () -> Unit, modifier: Modifier = Modifier) {
    val last = remember { arrayOfNulls<UndoOffer>(1) }
    if (offer != null) last[0] = offer
    val reduced = Orbit.reducedMotion
    AnimatedVisibility(
        visible = offer != null, modifier = modifier,
        enter = if (reduced) fadeIn(tween(120)) else fadeIn(tween(140)) + slideInVertically(OrbitSprings.smooth()) { it },
        exit = if (reduced) fadeOut(tween(120)) else fadeOut(tween(140)) + slideOutVertically(tween(180)) { it },
    ) {
        val o = last[0] ?: return@AnimatedVisibility
        val c = Orbit.colors
        var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
        LaunchedEffect(o.seq) { while (true) { now = System.currentTimeMillis(); delay(250) } }
        val left = ((o.until - now) / 1000L).coerceAtLeast(0L)
        val frac = ((o.until - now).toFloat() / (o.until - o.start).coerceAtLeast(1L)).coerceIn(0f, 1f)
        Box(
            Modifier.padding(horizontal = 16.dp, vertical = 8.dp).fillMaxWidth().clip(IslandShape).background(c.raised)
                .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Assertive },
        ) {
            Box(Modifier.fillMaxWidth(frac).height(3.dp).align(Alignment.BottomStart).background(c.warn.copy(alpha = 0.7f)))
            Row(Modifier.padding(start = 18.dp, end = 6.dp, top = 4.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Glyph(R.drawable.ic_power, c.warn, 18.dp)
                Spacer(Modifier.width(12.dp))
                Text(o.text, style = MaterialTheme.typography.bodyMedium, color = c.text, modifier = Modifier.weight(1f))
                Text("$left s", style = MaterialTheme.typography.labelMedium.merge(Tabular), color = c.muted)
                TextBtn("Undo", onUndo, c.text)
            }
        }
    }
}

/**
 * "Slide to shut down": drag the knob to the end to confirm (haptic tick at the end). TalkBack: a button that confirms
 * on double-tap (the action itself still offers Undo).
 */
@Composable
fun SlideToConfirm(label: String, onConfirm: () -> Unit, modifier: Modifier = Modifier, icon: Int = R.drawable.ic_power) {
    val c = Orbit.colors
    val scope = rememberCoroutineScope()
    val haptics = rememberHaptics()
    val density = LocalDensity.current
    val knob = 56.dp
    val offset = remember { Animatable(0f) }
    val confirm by rememberUpdatedState(onConfirm)
    var armed by remember { mutableStateOf(false) }
    BoxWithConstraints(
        modifier.fillMaxWidth().height(64.dp).clip(IslandShape).background(c.surface)
            .semantics(mergeDescendants = true) {
                role = Role.Button
                contentDescription = label
                onClick(label) { confirm(); true }
            },
    ) {
        val maxPx = with(density) { (maxWidth - knob - 8.dp).toPx() }.coerceAtLeast(1f)
        val frac = (offset.value / maxPx).coerceIn(0f, 1f)
        Box(Modifier.fillMaxHeight().fillMaxWidth().drawBehind {
            drawRect(c.danger.copy(alpha = 0.18f * frac), size = Size(offset.value + knob.toPx(), size.height))
        })
        Text(
            label, style = MaterialTheme.typography.labelLarge, color = c.muted,
            modifier = Modifier.align(Alignment.Center).graphicsLayer { alpha = 1f - frac },
        )
        Box(
            Modifier.offset { IntOffset(offset.value.roundToInt() + with(density) { 4.dp.roundToPx() }, with(density) { 4.dp.roundToPx() }) }
                .size(knob).clip(CircleShape).background(if (frac > 0.9f) c.danger else c.raised)
                .pointerInput(maxPx) {
                    detectHorizontalDragGestures(
                        onDragEnd = {
                            val done = offset.value >= maxPx * 0.92f
                            scope.launch {
                                if (done) {
                                    confirm()
                                    offset.animateTo(0f, tween(260))
                                } else offset.animateTo(0f, OrbitSprings.bouncy())
                                armed = false
                            }
                        },
                        onDragCancel = { scope.launch { offset.animateTo(0f, OrbitSprings.snappy()); armed = false } },
                    ) { change, amount ->
                        change.consume()
                        scope.launch {
                            val next = (offset.value + amount).coerceIn(0f, maxPx)
                            offset.snapTo(next)
                            val nowArmed = next >= maxPx * 0.92f
                            if (nowArmed != armed) { armed = nowArmed; if (nowArmed) haptics.tick() }
                        }
                    }
                },
            contentAlignment = Alignment.Center,
        ) { Glyph(icon, if (frac > 0.9f) c.bg else c.danger, 22.dp) }
    }
}

/** TalkBack custom actions for a list of (label, run). */
fun Modifier.a11yActions(actions: List<Pair<String, () -> Unit>>): Modifier = semantics {
    customActions = actions.map { (label, run) -> CustomAccessibilityAction(label) { run(); true } }
}
