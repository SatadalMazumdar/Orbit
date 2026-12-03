// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGesturesAfterLongPress
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.platform.LocalContext
import dev.orbit.app.R
import dev.orbit.app.tags.FindHub
import dev.orbit.app.tags.OwnTags
import dev.orbit.shared.Actions
import dev.orbit.shared.Device
import dev.orbit.shared.Format
import dev.orbit.shared.Kinds
import dev.orbit.shared.Tags

/** A line that replaces the tile's meta (pending timer, left-behind) and, with [action], its button. */
class TileNotice(val text: String, val warn: Boolean, val action: Pair<String, () -> Unit>? = null)

class TileCallbacks(
    val open: (Device) -> Unit,
    /** Auth-wrapped action run (optimistic in the view model). */
    val run: (Device, String) -> Unit,
    /** Long-press: show the radial menu around the ring centered at [Offset] (root coordinates). */
    val radialOpen: (Device, Offset) -> Unit,
    val radialDrag: (Offset) -> Unit,
    val radialRelease: () -> Unit,
)

/**
 * Home tile (REDESIGN 4.2): ring, name, meta and ONE primary button. Tap = device screen (shared ring + name);
 * long-press = radial menu, drag to an action and release (TalkBack: custom actions).
 */
@Composable
fun DeviceTile(
    d: Device, meta: String, signal: RingSignal?, notice: TileNotice?, isSelf: Boolean, cb: TileCallbacks, modifier: Modifier = Modifier,
) {
    val c = Orbit.colors
    val haptics = rememberHaptics()
    val interaction = remember { MutableInteractionSource() }
    var ringBox by remember { mutableStateOf<LayoutCoordinates?>(null) }
    var tileBox by remember { mutableStateOf<LayoutCoordinates?>(null) }
    val device by rememberUpdatedState(d)
    val callbacks by rememberUpdatedState(cb)
    val ringCenter = { ringBox?.takeIf { it.isAttached }?.boundsInRoot()?.center ?: Offset.Zero }
    val primary = DeviceUi.primaryAction(d)
    val radial = DeviceUi.radialActions(d)
    val context = LocalContext.current
    // PHONE-LINK 5: a Find Hub tag has a static ring, "In Find Hub" and Find (opens Find Hub); own tags keep their icon
    val findHub = Tags.isFindHub(d)
    val tagIcon = remember(d.id) { OwnTags.iconOf(context, d) }
    val lit = ringModel(d).online || findHub

    Box(
        modifier.fillMaxWidth().pressScale(interaction).clip(TileShape).background(c.surface)
            .onGloballyPositioned { tileBox = it }
            .clickable(interaction, null, role = Role.Button, onClickLabel = "Open ${d.name}") { cb.open(d) }
            .pointerInput(d.id) {
                detectDragGesturesAfterLongPress(
                    onDragStart = {
                        haptics.long()
                        callbacks.radialOpen(device, ringCenter())
                    },
                    onDrag = { change, _ ->
                        change.consume()
                        tileBox?.takeIf { it.isAttached }?.let { callbacks.radialDrag(it.localToRoot(change.position)) }
                    },
                    onDragEnd = { callbacks.radialRelease() },
                    onDragCancel = { callbacks.radialRelease() },
                )
            }
            .semantics {
                stateDescription = listOf(if (ringModel(d).online) "online" else "offline", Format.batteryLabel(d).replace("%", " percent"))
                    .filter { it.isNotBlank() }.joinToString(", ")
                onLongClick("Show actions") { cb.radialOpen(d, ringCenter()); true }
                customActions = radial.map { a ->
                    CustomAccessibilityAction("${DeviceUi.label(d, a)} ${d.name}") { cb.run(d, a); true }
                }
            },
    ) {
        Column(Modifier.padding(14.dp)) {
            Row(verticalAlignment = Alignment.Top) {
                OrbitRing(
                    if (findHub) FIND_HUB_RING else ringModel(d), tagIcon ?: Kinds.icon(d.kind), 56.dp,
                    Modifier.onGloballyPositioned { ringBox = it }.shared("ring-${d.id}"), signal,
                )
                Spacer(Modifier.weight(1f))
                val label = Format.batteryLabel(d)
                if (label.isNotEmpty()) Text(
                    label, style = MaterialTheme.typography.labelMedium.merge(Tabular),
                    color = when {
                        !ringModel(d).online -> c.faint
                        d.battery?.charging == true -> c.live
                        d.battery == null -> c.muted
                        else -> batteryColor(d.battery)
                    },
                    modifier = Modifier.padding(top = 4.dp, end = 2.dp),
                )
            }
            Spacer(Modifier.height(10.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    d.name, style = MaterialTheme.typography.titleMedium, color = if (lit) c.text else c.muted,
                    maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false).shared("name-${d.id}"),
                )
                if (isSelf) {
                    Spacer(Modifier.width(6.dp))
                    Glyph(R.drawable.ic_phone, c.faint, 12.dp, description = "This phone")
                }
            }
            AnimatedContent(
                notice?.text ?: if (findHub) "In Find Hub" else meta,
                transitionSpec = { fadeIn(tween(160)) togetherWith fadeOut(tween(120)) },
                label = "meta",
            ) { text ->
                Text(
                    text, style = MaterialTheme.typography.bodySmall.merge(Tabular),
                    color = if (notice?.warn == true) c.warn else c.muted, maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.height(12.dp))
            val noticeAction = notice?.action
            when {
                noticeAction != null -> TileButton(noticeAction.first, R.drawable.ic_close, warn = true) { noticeAction.second() }
                findHub -> TileButton("Find", R.drawable.ic_radar) {
                    haptics.press()
                    FindHub.open(context)
                }
                primary != null -> TileButton(DeviceUi.label(d, primary), DeviceUi.icon(d, primary), pending = signal?.pulse == RingPulse.Pending) {
                    haptics.press()
                    cb.run(d, primary)
                }
                else -> Spacer(Modifier.height(44.dp))
            }
        }
    }
}

/** A Find Hub tag's ring: full and thin like a device without battery, never dimmed or animated (nothing to track). */
private val FIND_HUB_RING = RingModel(1f, thin = true, tone = RingTone.Offline, online = true, charging = false)

/** The tile's one button: full width, pill, raised layer. */
@Composable
private fun TileButton(label: String, icon: Int, warn: Boolean = false, pending: Boolean = false, onClick: () -> Unit) {
    val c = Orbit.colors
    val interaction = remember { MutableInteractionSource() }
    Row(
        Modifier.fillMaxWidth().heightIn(min = 44.dp).pressScale(interaction).clip(PillShape)
            .background(if (warn) c.warn.copy(alpha = 0.16f) else c.raised)
            .clickable(interaction, null, role = Role.Button, onClickLabel = label, onClick = onClick)
            .padding(horizontal = 12.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.Center,
    ) {
        Glyph(icon, if (warn) c.warn else if (pending) c.muted else c.text, 16.dp)
        Spacer(Modifier.width(8.dp))
        Text(label, style = MaterialTheme.typography.labelLarge, color = if (pending) c.muted else c.text, maxLines = 1)
    }
}

/** Placeholder tile while the first sync runs (static: no shimmer loop). */
@Composable
fun SkeletonTile(modifier: Modifier = Modifier) {
    val c = Orbit.colors
    Column(modifier.fillMaxWidth().clip(TileShape).background(c.surface).padding(14.dp)) {
        OrbitRing(RingModel(1f, thin = true, tone = RingTone.Offline, online = false, charging = false), null, 56.dp)
        Spacer(Modifier.height(10.dp))
        Box(Modifier.width(90.dp).height(14.dp).clip(PillShape).background(c.raised))
        Spacer(Modifier.height(8.dp))
        Box(Modifier.width(120.dp).height(10.dp).clip(PillShape).background(c.raised))
        Spacer(Modifier.height(14.dp))
        Box(Modifier.fillMaxWidth().height(44.dp).clip(PillShape).background(c.raised.copy(alpha = 0.6f)))
    }
}

/** The pending-timer / left-behind notice of a tile, if any. */
fun tileNotice(
    d: Device, leftBehind: Boolean, onCancel: () -> Unit, onWithMe: () -> Unit,
): TileNotice? {
    val p = d.pending?.takeIf { d.online && it.action.isNotBlank() }
    if (p != null) {
        val at = p.atInstant?.let { " " + Format.clock(it) } ?: ""
        return TileNotice("${Actions.pendingVerb(p.action)}$at", warn = true, action = "Cancel" to onCancel)
    }
    if (leftBehind) {
        val seen = Format.lastSeen(d).ifEmpty { "Not connected" }
        return TileNotice("Left behind? $seen", warn = true, action = "With me" to onWithMe)
    }
    return null
}
