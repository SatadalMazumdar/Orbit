// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import android.content.Context
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.widthIn
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridItemScope
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp
import dev.orbit.app.R
import dev.orbit.app.data.LiveEvents
import dev.orbit.app.data.OrbitState
import dev.orbit.app.data.SettingsData
import dev.orbit.app.sync.NetworkCollector
import dev.orbit.shared.Device
import dev.orbit.shared.Format
import dev.orbit.shared.QuickAction
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

/** Everything Home shows. */
class HomeData(
    val state: OrbitState,
    val settings: SettingsData?,
    val signals: Map<String, RingSignal>,
    val busy: Set<String>,
    val feedback: Map<String, Feedback>,
    val pins: List<QuickAction>,
    val calls: List<IslandCall>,
    val ringing: Boolean,
    val consents: List<LiveEvents.Consent>,
    val toast: Toast?,
    val undo: UndoOffer?,
    /** A Retry the user tapped is running (not the background refresh, which must never disable the button). */
    val retrying: Boolean = false,
)

class HomeCallbacks(
    val tiles: TileCallbacks,
    val shortcuts: ShortcutCallbacks,
    val island: IslandCallbacks,
    val media: MediaCallbacks,
    val radialPick: (Device, String) -> Unit,
    val palette: () -> Unit,
    val settings: () -> Unit,
    val scan: () -> Unit,
    val address: () -> Unit,
    val connections: () -> Unit,
    val refresh: () -> Unit,
    val cancelPending: (Device) -> Unit,
    val withMe: (Device) -> Unit,
    val undo: () -> Unit,
    /** Orbit Notes (docs/NOTES.md): the vault every paired PC holds, kept on this phone too. */
    val notes: () -> Unit = {},
    /** Agent messages (docs/NOTES.md 6): what AI agents on the PCs tell and ask. */
    val agents: () -> Unit = {},
)

/**
 * Home (REDESIGN 4.2): header with the live count, call island, Shortcuts, a 2-column grid of device tiles, the
 * floating mini player. Pull down past the top opens the palette. No tab bar.
 */
@Composable
fun HomeScreen(data: HomeData, cb: HomeCallbacks, radial: RadialState, banner: (@Composable () -> Unit)?) {
    val state = data.state
    val c = Orbit.colors
    val reduced = Orbit.reducedMotion
    val settings = data.settings
    val noPcs = settings?.agents?.isEmpty() == true
    val loading = !noPcs && state.lastSyncAt == null && state.visible.none { it.agent }
    val appContext = LocalContext.current.applicationContext
    val problem = remember(state.lastSyncAt, state.agentErrors, settings?.lanEnabled, settings?.agents) {
        connectionProblem(appContext, state, settings)
    }
    val tiles = state.visible
    val players = remember(state) { mediaDevices(state) }

    // Pull-to-search: overscroll at the top accumulates; past the threshold the palette opens on release.
    val density = LocalDensity.current
    val threshold = with(density) { 88.dp.toPx() }
    val pull = remember { Animatable(0f) }
    val scope = rememberCoroutineScope()
    val openPalette by rememberUpdatedState(cb.palette)
    val haptics = rememberHaptics()
    val connection = remember {
        object : NestedScrollConnection {
            var armed = false
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (pull.value > 0f && available.y < 0f) {
                    val used = maxOf(available.y, -pull.value)
                    scope.launch { pull.snapTo(pull.value + used) }
                    return Offset(0f, used)
                }
                return Offset.Zero
            }

            override fun onPostScroll(consumed: Offset, available: Offset, source: NestedScrollSource): Offset {
                if (source == NestedScrollSource.UserInput && available.y > 0f) {
                    val next = pull.value + available.y * 0.5f
                    scope.launch { pull.snapTo(next) }
                    val nowArmed = next >= threshold
                    if (nowArmed && !armed) haptics.tick()
                    armed = nowArmed
                    return Offset(0f, available.y)
                }
                return Offset.Zero
            }

            override suspend fun onPreFling(available: Velocity): Velocity {
                if (pull.value <= 0f) return Velocity.Zero
                val open = pull.value >= threshold
                armed = false
                if (open) openPalette()
                pull.animateTo(0f, if (reduced) tween(120) else OrbitSprings.smooth())
                return available
            }
        }
    }

    Box(Modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            Header(state, cb.palette, cb.settings, cb.notes.takeIf { !noPcs }, cb.agents.takeIf { !noPcs })
            IslandStack(data.calls, data.ringing, data.consents, cb.island, Modifier.padding(bottom = 4.dp))
            Box(Modifier.weight(1f).nestedScroll(connection)) {
                PullHint(pull.value, threshold)
                LazyVerticalGrid(
                    GridCells.Fixed(2),
                    Modifier.fillMaxSize().graphicsLayer { translationY = pull.value * 0.6f },
                    state = rememberLazyGridState(),
                    contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 4.dp, bottom = if (players.isNotEmpty()) 120.dp else 32.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    banner?.let { b -> full("banner") { b() } }
                    if (noPcs) full("pair") { PairCard(cb.scan, cb.address) }
                    problem?.let { p -> full("problem") { ProblemCard(p, data.retrying, cb.refresh, cb.connections, motion(reduced)) } }
                    if (!noPcs || data.pins.isNotEmpty()) {
                        full("shortcuts-label") { SectionLabel("Shortcuts", Modifier.padding(start = 0.dp)) }
                        full("shortcuts") {
                            Box(Modifier.bleed(16.dp)) { ShortcutsRow(data.pins, state, data.busy, data.feedback, cb.shortcuts) }
                        }
                    }
                    full("devices-label") { SectionLabel("Devices") }
                    if (loading) items(4, key = { "skeleton:$it" }) { SkeletonTile(motion(reduced)) }
                    items(tiles, key = { "device:" + it.id }) { d ->
                        val own = d.parentId != null && d.parentId == state.selfId
                        val accId = d.id.removePrefix("acc:")
                        val memo = settings?.memos?.get(accId)
                        // ---- Smart triggers (PROTOCOL 26) ---- leftBehindActive: also the master switch
                        val leftBehind = own && settings != null && settings.leftBehindActive(accId, d.kind) &&
                        // ---- end Smart triggers ----
                            memo?.disconnectedAt != null && !memo.muted && d.connected != true
                        DeviceTile(
                            d, meta(d, state), data.signals[d.id],
                            tileNotice(d, leftBehind, onCancel = { cb.cancelPending(d) }, onWithMe = { cb.withMe(d) }),
                            isSelf = d.id == state.selfId, cb = cb.tiles, modifier = motion(reduced),
                        )
                    }
                    if (!loading && tiles.isEmpty() && !noPcs) full("empty") {
                        NoticeCard("No devices to show yet. Pair a PC or add a device.", "Add", cb.scan, icon = R.drawable.ic_plus)
                    }
                }
            }
        }
        Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().navigationBarsPadding().padding(bottom = 8.dp)) {
            UndoSnackbar(data.undo, cb.undo)
            ToastHost(data.toast, Modifier.align(Alignment.CenterHorizontally))
            if (players.isNotEmpty()) FloatingPlayer(players, state.selfId, data.busy, cb.media)
        }
        RadialMenuOverlay(radial, radial.device?.let { data.signals[it.id] }, cb.radialPick)
    }
}

private fun androidx.compose.foundation.lazy.grid.LazyGridScope.full(key: String, content: @Composable LazyGridItemScope.() -> Unit) =
    item(key = key, span = { GridItemSpan(maxLineSpan) }, content = content)

/** Grid item motion: placement spring + fade (REDESIGN 4.4 "list reorders animate, new devices fade in"). */
private fun LazyGridItemScope.motion(reduced: Boolean): Modifier =
    if (reduced) Modifier.animateItem(fadeInSpec = null, placementSpec = null, fadeOutSpec = null)
    else Modifier.animateItem(fadeInSpec = tween(220), placementSpec = OrbitSprings.smooth(), fadeOutSpec = tween(150))

/** Lets a full-span row draw edge to edge through the grid's horizontal padding. */
private fun Modifier.bleed(by: androidx.compose.ui.unit.Dp): Modifier = layout { measurable, constraints ->
    val extra = (by * 2).roundToPx()
    val p = measurable.measure(constraints.copy(minWidth = constraints.minWidth + extra, maxWidth = constraints.maxWidth + extra))
    layout(p.width - extra, p.height) { p.place(-extra / 2, 0) }
}

fun meta(d: Device, state: OrbitState): String {
    val host = d.parentId?.let(state::device)
    // V3-API 8: a PC's Bluetooth accessory says where it is ("With Desk PC" / "Last connected 10:42 · Laptop").
    if (d.isAccessory && host?.agent == true) return Format.pcAccessoryLine(d, host.name)
    return Format.networkLine(d, if (d.isAccessory) state.parentName(d) else null, via = state.via[d.id])
}

@Composable
private fun Header(state: OrbitState, onSearch: () -> Unit, onSettings: () -> Unit, onNotes: (() -> Unit)? = null, onAgents: (() -> Unit)? = null) {
    val c = Orbit.colors
    Row(
        Modifier.fillMaxWidth().statusBarsPadding().heightIn(min = 64.dp).padding(start = 20.dp, end = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text("Orbit", style = MaterialTheme.typography.headlineMedium, color = c.text, modifier = Modifier.semantics { heading() })
        Spacer(Modifier.weight(1f))
        val online = state.onlineCount
        val total = state.totalCount
        if (total > 0) Row(
            Modifier.clip(PillShape).background(c.surface).padding(horizontal = 12.dp, vertical = 6.dp)
                .semantics(mergeDescendants = true) {
                    contentDescription = "$online of $total devices online"
                    liveRegion = LiveRegionMode.Polite
                }.animateContentSize(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text("$online / $total", style = MaterialTheme.typography.labelLarge.merge(Tabular), color = c.text)
            Spacer(Modifier.width(8.dp))
            Box(Modifier.size(8.dp).clip(CircleShape).background(if (online > 0) c.live else c.offline))
        }
        onAgents?.let { open ->
            val inbox by dev.orbit.app.agent.AgentInbox.get(LocalContext.current).state.collectAsStateWithLifecycle()
            val unread = inbox.unread
            Box {
                IconBtn(R.drawable.ic_sparkles, if (unread == 0) "Agent messages" else if (unread == 1) "Agent messages, 1 unread" else "Agent messages, $unread unread", open, tint = c.text)
                if (unread > 0) Text(
                    if (unread > 9) "9+" else unread.toString(), style = MaterialTheme.typography.labelSmall.merge(Tabular).copy(letterSpacing = 0.sp), color = c.bg,
                    textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                    modifier = Modifier.align(Alignment.TopEnd).padding(top = 6.dp, end = 4.dp).clip(CircleShape).background(c.live)
                        .widthIn(min = 16.dp).padding(horizontal = 4.dp).clearAndSetSemantics {},
                )
            }
        }
        onNotes?.let { IconBtn(R.drawable.ic_notes, "Notes", it, tint = c.text) }
        IconBtn(R.drawable.ic_search, "Search and commands", onSearch, tint = c.text)
        IconBtn(R.drawable.ic_settings, "Settings", onSettings, tint = c.text)
    }
}

@Composable
private fun PullHint(pull: Float, threshold: Float) {
    if (pull <= 0f) return
    val c = Orbit.colors
    val frac = (pull / threshold).coerceIn(0f, 1f)
    Row(
        Modifier.fillMaxWidth().padding(top = 8.dp).offset { IntOffset(0, (pull * 0.2f).roundToInt()) }.graphicsLayer { alpha = frac },
        horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            Modifier.clip(PillShape).background(if (frac >= 1f) c.accent else c.surface).padding(horizontal = 14.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Glyph(R.drawable.ic_search, if (frac >= 1f) c.accentText else c.muted, 16.dp)
            Spacer(Modifier.width(8.dp))
            Text(if (frac >= 1f) "Release to search" else "Pull to search", style = MaterialTheme.typography.labelMedium,
                color = if (frac >= 1f) c.accentText else c.muted)
        }
    }
}

/**
 * Why no PC answers, and what to try. [tailscaleOff]: Tailscale is off on this phone (open it first); [tunnelQuiet]:
 * Tailscale is on but no PC answers through it (opening the Tailscale app wakes a tunnel the phone put to sleep).
 */
internal class Problem(val title: String, val text: String, val tailscaleOff: Boolean, val tunnelQuiet: Boolean = false)

internal fun connectionProblem(context: Context, state: OrbitState, settings: SettingsData?): Problem? {
    val agents = settings?.agents.orEmpty()
    if (agents.isEmpty() || state.lastSyncAt == null) return null
    if (agents.any { state.device(it.id)?.online == true }) return null
    val tsUsed = agents.any { it.host.isNotBlank() }
    val tsOff = tsUsed && NetworkCollector.tailnetNetwork(context) == null
    val fallbacks = settings?.lanEnabled == true
    val err = agents.firstNotNullOfOrNull { a -> state.agentErrors[a.id]?.let { "${a.name}: $it" } }
    // Tailscale is on and every PC reached through it timed out: the PCs are off, or the tunnel passes nothing
    // (battery savers freeze the Tailscale app while its VPN icon stays).
    val tsAgents = agents.filter { it.host.isNotBlank() }
    val quiet = !tsOff && tsAgents.isNotEmpty() && tsAgents.all { state.agentErrors[it.id] == dev.orbit.shared.Steps.NO_ANSWER }
    return when {
        !tsUsed && !fallbacks -> Problem("Home network is off", "Your PCs were paired without Tailscale. Turn on Home network in Settings → Paired PCs.", false)
        tsOff && !fallbacks -> Problem("Tailscale is off on this phone", "Turn Tailscale on, or let Orbit use your home network when it's off.", true)
        tsOff -> Problem("Can't reach your PCs", (err?.let { "$it. " } ?: "") + "Tailscale is off; the home network only works near the PC.", true)
        quiet -> Problem("Your PCs don't answer over Tailscale",
            "Tailscale is on, but nothing came back through it. Check that the PC is on. If it is, open Tailscale once: the phone may have put it to sleep.",
            false, tunnelQuiet = true)
        else -> Problem("Can't reach your PCs", (err?.let { "$it. " } ?: "") + "Check that the PC is on and Orbit is running on it.", false)
    }
}

@Composable
internal fun ProblemCard(p: Problem, trying: Boolean, onRetry: () -> Unit, onConnections: () -> Unit, modifier: Modifier = Modifier) {
    val c = Orbit.colors
    val context = LocalContext.current
    Column(
        modifier.fillMaxWidth().clip(TileShape).background(c.surface).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }
            .padding(16.dp),
    ) {
        Row(verticalAlignment = Alignment.Top) {
            Glyph(if (p.tailscaleOff) R.drawable.ic_globe else R.drawable.ic_wifi_off, c.warn, 20.dp)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text(p.title, style = MaterialTheme.typography.titleSmall, color = c.text)
                Spacer(Modifier.height(2.dp))
                Text(p.text, style = MaterialTheme.typography.bodySmall, color = c.muted)
            }
        }
        Spacer(Modifier.height(12.dp))
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            // Retry is always there: Tailscale may have come back by itself, and the card must never be a dead end.
            if (p.tailscaleOff) {
                PrimaryButton("Open Tailscale", { openTailscale(context) }, Modifier.weight(1f))
                GhostButton("Retry", onRetry, Modifier.weight(1f), icon = R.drawable.ic_refresh, enabled = !trying)
            } else {
                PrimaryButton(if (trying) "Trying…" else "Retry", onRetry, Modifier.weight(1f), icon = R.drawable.ic_refresh, busy = trying)
                if (p.tunnelQuiet) GhostButton("Open Tailscale", { openTailscale(context) }, Modifier.weight(1f))
                else GhostButton("Connections", onConnections, Modifier.weight(1f))
            }
        }
    }
}

@Composable
internal fun PairCard(onScan: () -> Unit, onAddress: () -> Unit) {
    val c = Orbit.colors
    Column(Modifier.fillMaxWidth().clip(TileShape).background(c.surface).padding(20.dp)) {
        Text("Pair a PC to get started", style = MaterialTheme.typography.titleMedium, color = c.text)
        Spacer(Modifier.height(4.dp))
        Text("On your PC open Orbit → Pair a device, then scan the QR code.", style = MaterialTheme.typography.bodySmall, color = c.muted)
        Spacer(Modifier.height(14.dp))
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            PrimaryButton("Scan QR", onScan, Modifier.weight(1f), icon = R.drawable.ic_qr)
            GhostButton("Enter code", onAddress, Modifier.weight(1f))
        }
    }
}
