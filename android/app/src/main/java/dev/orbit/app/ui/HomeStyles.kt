// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGesturesAfterLongPress
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.traversalIndex
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.orbit.app.R
import dev.orbit.app.tags.OwnTags
import dev.orbit.shared.Device
import dev.orbit.shared.Format
import dev.orbit.shared.Kinds
import kotlinx.coroutines.launch

// Home styles (Settings → Appearance → Home style). Minimal and Ring replace the top of the glance page with one calm,
// screen-high view; the Detailed sections follow one scroll down (GlanceScreen). The choices (what counts, where the
// bubbles go, what a badge counts) are pure functions in HomeGlance so they're unit-tested.

/** Height the pinned [SlimPlayer] takes (bar + its bottom gap), kept free at the end of the list and the top view. */
internal val SLIM_PLAYER_HEIGHT = 72.dp

/**
 * The Minimal / Ring top view, exactly one screen high: compact icon bar, then what matters more than calm (calls,
 * banners, pairing, a connection problem), then the devices, then "More" to scroll to the Detailed sections.
 */
@Composable
internal fun HomeTop(
    style: String, g: GlanceState, data: HomeData, cb: HomeCallbacks, banner: (@Composable () -> Unit)?,
    list: LazyListState, playerShown: Boolean, modifier: Modifier = Modifier,
) {
    val state = data.state
    val reduced = Orbit.reducedMotion
    val scope = rememberCoroutineScope()
    val devices = remember(state.visible, state.selfId) { HomeGlance.topDevices(state.visible, state.selfId) }
    val summary = HomeGlance.summary(state.visible, state.selfId, g.noPcs, g.loading)
    val badges = remember(devices, g.waiting, g.leftBehind) {
        devices.associate { it.id to HomeGlance.badge(it, state.selfId, g.waiting, g.leftBehind) }
    }
    val more: () -> Unit = { scope.launch { if (reduced) list.scrollToItem(1) else list.animateScrollToItem(1) } }
    val toList: () -> Unit = { scope.launch { list.scrollToKey(GLANCE_DEVICES, reduced) } }

    Column(modifier.fillMaxWidth().navigationBarsPadding().padding(bottom = if (playerShown) SLIM_PLAYER_HEIGHT else 0.dp)) {
        CompactBar(g.unread, showPlaces = !g.noPcs, cb)
        Column(Modifier.padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            IslandStack(data.calls, data.ringing, data.consents, cb.island)
            banner?.invoke()
            if (g.noPcs) PairCard(cb.scan, cb.address)
            g.problem?.let { ProblemCard(it, data.retrying, cb.refresh, cb.connections) }
        }
        BoxWithConstraints(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
            val fontScale = LocalDensity.current.fontScale
            val slots = HomeGlance.overflow(devices.size).slots
            val ring = style == UiPrefs.HOME_RING && devices.isNotEmpty() &&
                HomeGlance.ringFits(maxWidth.value, maxHeight.value, fontScale, slots)
            if (ring) RingView(summary, devices, badges, data, cb.tiles, toList, minOf(maxWidth - 32.dp, maxHeight), fontScale)
            else MinimalView(summary, devices, data, cb.tiles, toList, narrow = maxWidth < 360.dp || fontScale > 1.3f)
        }
        MoreHint(more)
    }
}

/** Icons only: search, agents (unread badge), notes, settings. Top padding leaves room for HomePager's page dots. */
@Composable
private fun CompactBar(unread: Int, showPlaces: Boolean, cb: HomeCallbacks) {
    val c = Orbit.colors
    Row(Modifier.fillMaxWidth().statusBarsPadding().padding(start = 8.dp, end = 8.dp, top = 18.dp), verticalAlignment = Alignment.CenterVertically) {
        IconBtn(R.drawable.ic_search, "Search and commands", cb.palette, tint = c.text)
        Spacer(Modifier.weight(1f))
        if (showPlaces) {
            Box {
                IconBtn(
                    R.drawable.ic_sparkles, if (unread == 0) "Agent messages" else if (unread == 1) "Agent messages, 1 unread" else "Agent messages, $unread unread",
                    cb.agents, tint = c.text,
                )
                if (unread > 0) Text(
                    if (unread > 9) "9+" else unread.toString(), style = MaterialTheme.typography.labelSmall.merge(Tabular).copy(letterSpacing = 0.sp),
                    color = c.bg, textAlign = TextAlign.Center,
                    modifier = Modifier.align(Alignment.TopEnd).padding(top = 6.dp, end = 4.dp).clip(CircleShape).background(c.live)
                        .widthIn(min = 16.dp).padding(horizontal = 4.dp).clearAndSetSemantics {},
                )
            }
            IconBtn(R.drawable.ic_notes, "Notes", cb.notes, tint = c.text)
        }
        IconBtn(R.drawable.ic_settings, "Settings", cb.settings, tint = c.text)
    }
}

/** "More ⌄" at the bottom of the top view: tap scrolls to the Detailed sections (scrolling works too). */
@Composable
private fun MoreHint(onClick: () -> Unit) {
    val c = Orbit.colors
    Box(Modifier.fillMaxWidth().padding(bottom = 4.dp), contentAlignment = Alignment.Center) {
        Row(
            Modifier.heightIn(min = 48.dp).clip(PillShape)
                .clickable(role = Role.Button, onClickLabel = "Show more", onClick = onClick)
                .semantics(mergeDescendants = true) { contentDescription = "More: what needs you, shortcuts and every device" }
                .padding(horizontal = 16.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text("More", style = MaterialTheme.typography.labelLarge, color = c.muted)
            Spacer(Modifier.width(4.dp))
            Glyph(R.drawable.ic_chevron_right, c.muted, 16.dp, Modifier.graphicsLayer { rotationZ = 90f })
        }
    }
}

// ---- Minimal ----

/** A big device count with how many are online, then one calm chip per device. Nothing else. */
@Composable
private fun MinimalView(
    summary: HomeGlance.Summary, devices: List<Device>, data: HomeData, tiles: TileCallbacks, toList: () -> Unit, narrow: Boolean,
) {
    val c = Orbit.colors
    val cut = HomeGlance.overflow(devices.size)
    // Centred while it fits; scrolls on its own (inside the screen-high top view) when it doesn't (big fonts, banners).
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 20.dp, vertical = 12.dp)) {
            Column(Modifier.semantics(mergeDescendants = true) {
                heading()
                contentDescription = "${summary.headline}, ${summary.detail}"
                liveRegion = LiveRegionMode.Polite
            }) {
                if (summary.count > 0) {
                    Row(verticalAlignment = Alignment.Bottom) {
                        Text("${summary.count}", style = MaterialTheme.typography.displayLarge.merge(Tabular), color = c.text)
                        Spacer(Modifier.width(10.dp))
                        Text(
                            if (summary.count == 1) "device" else "devices", style = MaterialTheme.typography.titleLarge, color = c.muted,
                            modifier = Modifier.padding(bottom = 10.dp),
                        )
                    }
                } else Text(summary.headline, style = MaterialTheme.typography.headlineMedium, color = c.text)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.size(8.dp).clip(CircleShape).background(if (summary.online > 0) c.live else c.offline))
                    Spacer(Modifier.width(8.dp))
                    Text(summary.detail, style = MaterialTheme.typography.bodyMedium, color = c.muted)
                }
            }
            if (devices.isNotEmpty()) Spacer(Modifier.height(24.dp))
            val chips: List<Device?> = devices.take(cut.shown) + if (cut.more > 0) listOf(null) else emptyList()
            chips.chunked(if (narrow) 1 else 2).forEach { row ->
                Row(Modifier.fillMaxWidth().padding(bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    row.forEach { d ->
                        val m = Modifier.weight(1f)
                        if (d == null) MoreChip(cut.more, toList, m)
                        else DeviceChip(d, data.signals[d.id], tiles, m)
                    }
                    if (!narrow && row.size == 1) Spacer(Modifier.weight(1f))
                }
            }
        }
    }
}

/** Device-type icon, name, status dot, battery % (bolt while charging). Tap opens it, long-press = radial menu. */
@Composable
private fun DeviceChip(d: Device, signal: RingSignal?, tiles: TileCallbacks, modifier: Modifier) {
    val c = Orbit.colors
    val context = LocalContext.current
    var box by remember { mutableStateOf<LayoutCoordinates?>(null) }
    val online = ringModel(d).online
    val icon = remember(d.id) { OwnTags.iconOf(context, d) } ?: Kinds.icon(d.kind)
    val battery = Format.batteryLabel(d)
    val charging = HomeGlance.charging(d)
    Row(
        modifier.heightIn(min = 56.dp).onGloballyPositioned { box = it }.clip(ButtonShape).background(c.surface)
            .deviceGestures(d, tiles) { box?.takeIf { it.isAttached }?.boundsInRoot()?.center ?: Offset.Zero }
            .semantics(mergeDescendants = true) { contentDescription = HomeGlance.deviceDescription(d) }
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Glyph(icon, if (online) c.text else c.faint, 20.dp)
        Spacer(Modifier.width(10.dp))
        Text(
            d.name, style = MaterialTheme.typography.titleSmall, color = if (online) c.text else c.muted,
            maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
        )
        Spacer(Modifier.width(6.dp))
        // An action in flight shows as a muted dot; the ring's pulses belong to the bigger views.
        Box(Modifier.size(8.dp).clip(CircleShape).background(if (signal?.pulse == RingPulse.Pending) c.muted else if (online) c.live else c.offline))
        if (battery.isNotEmpty()) {
            Spacer(Modifier.width(8.dp))
            if (charging) Glyph(R.drawable.ic_battery_charging, c.live, 14.dp)
            Text(
                battery, style = MaterialTheme.typography.labelMedium.merge(Tabular),
                color = when { !online -> c.faint; charging -> c.live; else -> batteryColor(d.battery) },
            )
        }
    }
}

/** "+N more": the devices past [HomeGlance.TOP_MAX] are in the full list below. */
@Composable
private fun MoreChip(more: Int, onClick: () -> Unit, modifier: Modifier) {
    val c = Orbit.colors
    Box(
        modifier.heightIn(min = 56.dp).clip(ButtonShape).background(c.raised)
            .clickable(role = Role.Button, onClickLabel = "Show all devices", onClick = onClick)
            .semantics(mergeDescendants = true) { contentDescription = "$more more devices" },
        contentAlignment = Alignment.Center,
    ) { Text("+$more more", style = MaterialTheme.typography.titleSmall, color = c.text) }
}

// ---- Ring ----

/**
 * Orbit in the middle, the devices evenly around it from 12 o'clock clockwise (TalkBack reads them in that order after
 * the centre). Each bubble is the device's ring (battery arc, lit online, dim offline) with a badge counting what's on
 * it. Callers check [HomeGlance.ringFits] first.
 */
@Composable
private fun RingView(
    summary: HomeGlance.Summary, devices: List<Device>, badges: Map<String, HomeGlance.Badge>, data: HomeData,
    tiles: TileCallbacks, toList: () -> Unit, size: Dp, fontScale: Float,
) {
    val c = Orbit.colors
    val reduced = Orbit.reducedMotion
    val cut = HomeGlance.overflow(devices.size)
    val label = HomeGlance.ringLabel(fontScale)
    val geo = HomeGlance.ringGeometry(size.value, cut.slots, label)
    val points = HomeGlance.ringPoints(cut.slots)
    // A gentle open: the bubbles drift out from the centre once. No loops; nothing with reduced motion.
    val spread = remember { Animatable(if (reduced) 1f else 0.82f) }
    val fade = remember { Animatable(if (reduced) 1f else 0f) }
    LaunchedEffect(Unit) {
        if (reduced) return@LaunchedEffect
        launch { fade.animateTo(1f, tween(320)) }
        spread.animateTo(1f, OrbitSprings.smooth())
    }

    Box(Modifier.size(size).semantics { isTraversalGroup = true }, contentAlignment = Alignment.Center) {
        Column(
            Modifier.size(geo.centre.dp).clip(CircleShape).background(c.surface)
                .semantics(mergeDescendants = true) {
                    traversalIndex = -1f
                    heading()
                    contentDescription = "${summary.headline}, ${summary.detail}"
                    liveRegion = LiveRegionMode.Polite
                }
                .padding(12.dp),
            horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
        ) {
            LogoTile(30.dp)
            Spacer(Modifier.height(8.dp))
            Text(
                summary.centre, style = MaterialTheme.typography.labelLarge.merge(Tabular), color = c.text,
                textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis,
            )
        }
        val cell = Modifier.graphicsLayer { alpha = fade.value }
        devices.take(cut.shown).forEachIndexed { i, d ->
            val (x, y) = points[i]
            RingBubble(
                d, badges[d.id], data.signals[d.id], tiles, geo.bubble.dp, label.dp,
                cell.offset { ringOffset(x, y, geo.radius * spread.value) }.semantics { traversalIndex = i.toFloat() },
            )
        }
        if (cut.more > 0) {
            val (x, y) = points[cut.shown]
            MoreBubble(
                cut.more, geo.bubble.dp, label.dp, toList,
                cell.offset { ringOffset(x, y, geo.radius * spread.value) }.semantics { traversalIndex = cut.shown.toFloat() },
            )
        }
    }
}

/** Where a bubble's cell (bubble + name) sits: its centre on the circle of [radiusDp] at unit direction ([x], [y]). */
private fun androidx.compose.ui.unit.Density.ringOffset(x: Float, y: Float, radiusDp: Float) =
    androidx.compose.ui.unit.IntOffset((x * radiusDp).dp.roundToPx(), (y * radiusDp).dp.roundToPx())

@Composable
private fun RingBubble(d: Device, badge: HomeGlance.Badge?, signal: RingSignal?, tiles: TileCallbacks, size: Dp, label: Dp, modifier: Modifier) {
    val c = Orbit.colors
    val context = LocalContext.current
    var ringBox by remember { mutableStateOf<LayoutCoordinates?>(null) }
    val icon = remember(d.id) { OwnTags.iconOf(context, d) } ?: Kinds.icon(d.kind)
    val model = ringModel(d)
    val count = badge?.count ?: 0
    Column(
        modifier.width(size + 20.dp)
            .deviceGestures(d, tiles) { ringBox?.takeIf { it.isAttached }?.boundsInRoot()?.center ?: Offset.Zero }
            .semantics(mergeDescendants = true) {
                contentDescription = (listOf(HomeGlance.deviceDescription(d)) + badge?.labels.orEmpty()).joinToString(", ")
            },
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(Modifier.size(size)) {
            // A backdrop inside the ring so the bubble reads as a button on the page background.
            Box(Modifier.fillMaxSize().padding(4.dp).clip(CircleShape).background(c.surface))
            OrbitRing(model, icon, size, Modifier.onGloballyPositioned { ringBox = it }, signal)
            if (count > 0) Text(
                if (count > 9) "9+" else count.toString(),
                style = MaterialTheme.typography.labelSmall.merge(Tabular).copy(letterSpacing = 0.sp), color = c.bg, textAlign = TextAlign.Center,
                modifier = Modifier.align(Alignment.TopEnd).clip(CircleShape).background(c.warn).widthIn(min = 18.dp)
                    .padding(horizontal = 5.dp, vertical = 1.dp).clearAndSetSemantics {},
            )
        }
        Text(
            d.name, style = MaterialTheme.typography.labelSmall, color = if (model.online) c.text else c.muted, textAlign = TextAlign.Center,
            maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.fillMaxWidth().height(label),
        )
    }
}

@Composable
private fun MoreBubble(more: Int, size: Dp, label: Dp, onClick: () -> Unit, modifier: Modifier) {
    val c = Orbit.colors
    Column(
        modifier.width(size + 20.dp).clickable(role = Role.Button, onClickLabel = "Show all devices", onClick = onClick)
            .semantics(mergeDescendants = true) { contentDescription = "$more more devices" },
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(Modifier.size(size).padding(4.dp).clip(CircleShape).background(c.raised), contentAlignment = Alignment.Center) {
            Text("+$more", style = MaterialTheme.typography.titleMedium.merge(Tabular), color = c.text)
        }
        Spacer(Modifier.height(label))
    }
}

// ---- shared ----

/**
 * Tap opens [d]; long-press opens the radial menu around [center] (root coordinates) and a drag picks an action, as
 * on the classic tiles. TalkBack gets "Show actions" and one custom action per radial item instead of the drag.
 */
@Composable
internal fun Modifier.deviceGestures(d: Device, cb: TileCallbacks, center: () -> Offset): Modifier {
    val haptics = rememberHaptics()
    val interaction = remember { MutableInteractionSource() }
    var box by remember { mutableStateOf<LayoutCoordinates?>(null) }
    val device by rememberUpdatedState(d)
    val callbacks by rememberUpdatedState(cb)
    val centre by rememberUpdatedState(center)
    val radialActions = DeviceUi.radialActions(d)
    return this.onGloballyPositioned { box = it }
        .clickable(interaction, null, role = Role.Button, onClickLabel = "Open ${d.name}") { cb.open(d) }
        .pointerInput(d.id) {
            // The pager stops taking swipes while the menu is open (HomePager), so the drag below is the menu's.
            detectDragGesturesAfterLongPress(
                onDragStart = { haptics.long(); callbacks.radialOpen(device, centre()) },
                onDrag = { change, _ ->
                    change.consume()
                    box?.takeIf { it.isAttached }?.let { callbacks.radialDrag(it.localToRoot(change.position)) }
                },
                onDragEnd = { callbacks.radialRelease() },
                onDragCancel = { callbacks.radialRelease() },
            )
        }
        .semantics {
            onLongClick("Show actions") { cb.radialOpen(d, center()); true }
            customActions = radialActions.map { a -> CustomAccessibilityAction("${DeviceUi.label(d, a)} ${d.name}") { cb.run(d, a); true } }
        }
}

/** Scrolls until the item with [key] is on screen, then puts it at the top ("+N" → the devices list). */
private suspend fun LazyListState.scrollToKey(key: Any, reduced: Boolean) {
    repeat(30) {
        layoutInfo.visibleItemsInfo.firstOrNull { it.key == key }?.let { hit ->
            if (reduced) scrollToItem(hit.index) else animateScrollToItem(hit.index)
            return
        }
        if (!canScrollForward) return
        scrollBy(layoutInfo.viewportSize.height * 0.8f)
    }
}

/**
 * The calm styles' player, pinned above the system navigation while something plays: art, "title · artist" on one
 * line (tap opens the device it plays on), previous / play-pause / next. Same data and callbacks as the player card.
 */
@Composable
internal fun SlimPlayer(d: Device, isSelf: Boolean, busy: Set<String>, cb: MediaCallbacks, onOpen: () -> Unit) {
    val m = d.media ?: return
    val c = Orbit.colors
    val line = listOfNotNull(m.title?.takeIf { it.isNotBlank() }, m.artist?.takeIf { it.isNotBlank() }).joinToString(" · ")
        .ifBlank { m.line }.ifBlank { "Playing" }
    val where = if (isSelf) "this phone" else d.name
    Row(
        Modifier.padding(horizontal = 12.dp).fillMaxWidth().heightIn(min = 56.dp).clip(IslandShape).background(c.glass)
            .padding(start = 8.dp, end = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            Modifier.weight(1f).heightIn(min = 48.dp).clickable(role = Role.Button, onClickLabel = "Open $where", onClick = onOpen)
                .semantics(mergeDescendants = true) { contentDescription = "Now playing on $where: $line" },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            MediaArt(m, 36.dp)
            Spacer(Modifier.width(10.dp))
            Text(line, style = MaterialTheme.typography.titleSmall, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        Transport(d, m, busy, cb, small = true)
    }
}

/** Settings → Appearance: what Home opens on. Lives here so the settings page only places it. */
@Composable
internal fun HomeStyleRow(prefs: UiPrefs) {
    val c = Orbit.colors
    val style by prefs.homeStyle.collectAsStateWithLifecycle()
    Column(Modifier.fillMaxWidth().then(settingHighlight("Home style")).padding(horizontal = 16.dp, vertical = 12.dp)) {
        Text("Home style", style = MaterialTheme.typography.titleSmall, color = c.text)
        Text(
            when (style) {
                UiPrefs.HOME_RING -> "Your devices around Orbit, with a badge when something needs you. Scroll down for the rest"
                UiPrefs.HOME_DETAILED -> "Everything on one page: what needs you, your main PC, the player and every device"
                else -> "How many devices, which are online and charging. Scroll down for the rest"
            } + ". Swipe right for the classic view in every style.",
            style = MaterialTheme.typography.bodySmall, color = c.muted,
        )
        Spacer(Modifier.height(10.dp))
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            listOf(UiPrefs.HOME_MINIMAL to "Minimal", UiPrefs.HOME_RING to "Ring", UiPrefs.HOME_DETAILED to "Detailed").forEach { (id, label) ->
                Box(Modifier.weight(1f)) { TextChip(label, selected = style == id) { prefs.setHomeStyle(id) } }
            }
        }
    }
}
