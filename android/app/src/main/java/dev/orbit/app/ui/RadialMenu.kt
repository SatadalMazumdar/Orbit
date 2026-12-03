// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import dev.orbit.app.R
import dev.orbit.shared.Device
import kotlin.math.PI
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.roundToInt
import kotlin.math.sin

/** Pseudo-action of the radial menu: open the device screen. */
const val RADIAL_OPEN = "open"

/** Long-press radial menu state (REDESIGN 4.2): positions are in root coordinates. */
@Stable
class RadialState {
    var device by mutableStateOf<Device?>(null)
        private set
    var center by mutableStateOf(Offset.Zero)
        private set
    var items by mutableStateOf<List<String>>(emptyList())
        private set
    var hover by mutableIntStateOf(-1)
        private set
    /** Where the items are drawn (written by the overlay on layout). */
    internal var positions: List<Offset> = emptyList()
    internal var shownCenter: Offset = Offset.Zero
    internal var hitRadiusPx = 0f
    private var dragged = false
    private var onTick: () -> Unit = {}

    val open: Boolean get() = device != null

    fun show(d: Device, at: Offset, actions: List<String>, tick: () -> Unit) {
        device = d
        center = at
        items = actions + RADIAL_OPEN
        hover = -1
        dragged = false
        onTick = tick
    }

    fun drag(p: Offset) {
        dragged = true
        val i = nearest(p)
        if (i != hover) {
            hover = i
            if (i >= 0) onTick()
        }
    }

    /** Finger lifted: the hovered action, or null to keep the menu open for taps. */
    fun release(): String? {
        val pick = items.getOrNull(hover).takeIf { dragged }
        hover = -1
        if (pick != null) close()
        return pick
    }

    fun close() {
        device = null
        hover = -1
    }

    private fun nearest(p: Offset): Int {
        if (positions.isEmpty()) return -1
        val dx = p.x - shownCenter.x
        val dy = p.y - shownCenter.y
        if (hypot(dx, dy) < hitRadiusPx * 0.8f) return -1
        // By angle once the finger left the ring: forgiving, like a pie menu.
        val angle = atan2(dy, dx)
        return positions.indices.minByOrNull { i ->
            val q = positions[i]
            val a = atan2(q.y - shownCenter.y, q.x - shownCenter.x)
            val d = kotlin.math.abs(((angle - a + 3 * PI) % (2 * PI)) - PI)
            d
        } ?: -1
    }
}

@Composable
fun RadialMenuOverlay(state: RadialState, signal: RingSignal?, onPick: (Device, String) -> Unit) {
    val d = state.device ?: return
    val c = Orbit.colors
    val density = LocalDensity.current
    val reduced = Orbit.reducedMotion
    val appear = remember(d.id) { Animatable(0f) }
    LaunchedEffect(d.id) { appear.animateTo(1f, if (reduced) tween(120) else OrbitSprings.bouncy()) }
    BackHandler { state.close() }

    BoxWithConstraints(Modifier.fillMaxSize()) {
        val w = with(density) { maxWidth.toPx() }
        val h = with(density) { maxHeight.toPx() }
        val radius = with(density) { 96.dp.toPx() }
        val item = with(density) { 56.dp.toPx() }
        val margin = radius + item * 0.9f
        val center = Offset(
            state.center.x.coerceIn(margin, (w - margin).coerceAtLeast(margin)),
            state.center.y.coerceIn(margin + with(density) { 24.dp.toPx() }, (h - margin).coerceAtLeast(margin)),
        )
        val n = state.items.size
        val positions = List(n) { i ->
            val a = -PI / 2 + 2 * PI * i / n
            Offset(center.x + radius * cos(a).toFloat(), center.y + radius * sin(a).toFloat())
        }
        state.positions = positions
        state.shownCenter = center
        state.hitRadiusPx = with(density) { 40.dp.toPx() }

        Box(
            Modifier.fillMaxSize().graphicsLayer { alpha = appear.value.coerceIn(0f, 1f) }.background(Color.Black.copy(alpha = 0.6f))
                .clickable(remember { MutableInteractionSource() }, null, onClickLabel = "Close actions") { state.close() },
        )
        val ringSize = 72.dp
        val ringPx = with(density) { ringSize.toPx() }
        OrbitRing(
            d, ringSize, Modifier.offset { IntOffset((center.x - ringPx / 2).roundToInt(), (center.y - ringPx / 2).roundToInt()) }
                .semantics { contentDescription = d.name },
            signal,
        )
        state.items.forEachIndexed { i, action ->
            val p = positions[i]
            val t = appear.value
            val col = with(density) { 96.dp.toPx() }
            val x = center.x + (p.x - center.x) * t - col / 2
            val y = center.y + (p.y - center.y) * t - item / 2
            val hovered = state.hover == i
            val label = if (action == RADIAL_OPEN) "Open" else DeviceUi.label(d, action)
            val icon = if (action == RADIAL_OPEN) R.drawable.ic_chevron_right else DeviceUi.icon(d, action)
            Column(
                Modifier.offset { IntOffset(x.roundToInt(), y.roundToInt()) }.width(96.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Box(
                    Modifier.size(56.dp).graphicsLayer {
                        val s = if (hovered && !reduced) 1.15f else 1f
                        scaleX = s * t.coerceAtLeast(0.2f); scaleY = s * t.coerceAtLeast(0.2f)
                    }.clip(CircleShape).background(if (hovered) c.accent else c.raised)
                        .clickable(role = Role.Button, onClickLabel = label) { state.close(); onPick(d, action) },
                    contentAlignment = Alignment.Center,
                ) { Glyph(icon, if (hovered) c.accentText else c.text, 22.dp, description = label) }
                Text(
                    label, style = MaterialTheme.typography.labelSmall, color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    textAlign = TextAlign.Center, modifier = Modifier.graphicsLayer { alpha = t.coerceIn(0f, 1f) },
                )
            }
        }
    }
}
