// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyItemScope
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.animation.core.tween
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.orbit.app.R
import dev.orbit.app.agent.AgentInbox
import dev.orbit.app.tags.FindHub
import dev.orbit.app.tags.OwnTags
import dev.orbit.shared.Actions
import dev.orbit.shared.AgentItem
import dev.orbit.shared.AgentMsgs
import dev.orbit.shared.Device
import dev.orbit.shared.Format
import dev.orbit.shared.Kinds
import dev.orbit.shared.QuickAction
import dev.orbit.shared.Tags
import java.time.LocalTime

/** Key of the "Devices" label: the Ring / Minimal "+N" scrolls to it. */
internal const val GLANCE_DEVICES = "devices-label"

/** What the glance home works out from [HomeData] (and the agent inbox), shared by every home style. */
@Stable
internal class GlanceState(
    val noPcs: Boolean,
    val loading: Boolean,
    val problem: Problem?,
    val unread: Int,
    val waiting: List<AgentItem>,
    val hero: Device?,
    val others: List<Device>,
    val leftBehind: Set<String>,
    val attention: List<HomeGlance.Attention>,
    val playing: List<Device>,
    val status: HomeGlance.Status,
    val greeting: String,
)

@Composable
internal fun rememberGlanceState(data: HomeData): GlanceState {
    val state = data.state
    val settings = data.settings
    val context = LocalContext.current
    val noPcs = settings?.agents?.isEmpty() == true
    val loading = !noPcs && state.lastSyncAt == null && state.visible.none { it.agent }
    val appContext = context.applicationContext
    val problem = remember(state.lastSyncAt, state.agentErrors, settings?.lanEnabled, settings?.agents) {
        connectionProblem(appContext, state, settings)
    }
    val inbox by AgentInbox.get(context).state.collectAsStateWithLifecycle()
    val waiting = remember(inbox.items) { AgentMsgs.waiting(inbox.items) }
    val visible = state.visible
    val hero = remember(visible) { HomeGlance.hero(visible) }
    val others = remember(visible, hero?.id) { HomeGlance.others(visible, hero?.id) }
    val leftBehind = remember(visible, settings) { visible.filter { HomeGlance.isLeftBehind(it, state.selfId, settings) }.map { it.id }.toSet() }
    val attention = remember(visible, waiting, leftBehind) { HomeGlance.attention(visible, state.selfId, waiting, leftBehind) }
    val playing = remember(state) { HomeGlance.nowPlaying(mediaDevices(state)) }
    val status = HomeGlance.status(visible, state.selfId, noPcs, loading)
    // Read once per sync: the greeting follows the day without a ticking clock.
    val greeting = remember(state.lastSyncAt) { HomeGlance.greeting(LocalTime.now().hour) }
    return GlanceState(noPcs, loading, problem, inbox.unread, waiting, hero, others, leftBehind, attention, playing, status, greeting)
}

/**
 * The glance home (what Orbit opens on). [style] (Settings → Appearance → Home style):
 * - Detailed: a greeting with one status line, what needs the user, the main PC with its most used actions as big
 *   buttons, the player, Shortcuts and every other device as a one-line row with its one action.
 * - Minimal / Ring: a calm screen-high top view (HomeTop) with the Detailed sections below it, one scroll away, and a
 *   slim player pinned to the bottom while something plays.
 * Same data and callbacks as the classic [HomeScreen], which sits one swipe to the right (HomePager).
 */
@Composable
fun GlanceScreen(
    data: HomeData, cb: HomeCallbacks, radial: RadialState, banner: (@Composable () -> Unit)?, onClassic: () -> Unit,
    style: String = UiPrefs.HOME_DETAILED,
) {
    val c = Orbit.colors
    val reduced = Orbit.reducedMotion
    val g = rememberGlanceState(data)
    val calm = style != UiPrefs.HOME_DETAILED
    val list = rememberLazyListState()
    // The calm styles pin a slim player only while something plays; a paused session stays a Detailed card.
    val slim = if (calm) g.playing.firstOrNull { it.media?.playing == true } else null

    Box(Modifier.fillMaxSize().background(c.bg)) {
        LazyColumn(Modifier.fillMaxSize(), list, verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (calm) item("top") {
                HomeTop(style, g, data, cb, banner, list, playerShown = slim != null, Modifier.fillParentMaxHeight())
            } else {
                item("header") { GlanceHeader(g.greeting, g.status, cb.palette, cb.settings) }
                item("island") { IslandStack(data.calls, data.ringing, data.consents, cb.island) }
                banner?.let { b -> padded("banner", reduced) { b() } }
                if (g.noPcs) padded("pair", reduced) { PairCard(cb.scan, cb.address) }
                g.problem?.let { p -> padded("problem", reduced) { ProblemCard(p, data.retrying, cb.refresh, cb.connections) } }
            }
            glanceSections(g, data, cb, reduced, players = !calm, onClassic)
            // Room so the pinned player never covers "Classic view".
            if (slim != null) item("player-room") { Spacer(Modifier.height(SLIM_PLAYER_HEIGHT)) }
        }
        Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().navigationBarsPadding().padding(bottom = 8.dp)) {
            UndoSnackbar(data.undo, cb.undo)
            ToastHost(data.toast, Modifier.align(Alignment.CenterHorizontally))
            slim?.let { d -> SlimPlayer(d, d.id == data.state.selfId, data.busy, cb.media, onOpen = { cb.tiles.open(d) }) }
        }
        RadialMenuOverlay(radial, radial.device?.let { data.signals[it.id] }, cb.radialPick)
    }
}

/**
 * The Detailed sections after the header: what needs the user, the hero PC, the player cards ([players]; the calm
 * styles pin a slim player instead), Shortcuts, the devices list, Agents / Notes and the way to the classic view.
 */
private fun LazyListScope.glanceSections(g: GlanceState, data: HomeData, cb: HomeCallbacks, reduced: Boolean, players: Boolean, onClassic: () -> Unit) {
    val state = data.state
    val hero = g.hero
    if (g.attention.isNotEmpty()) {
        padded("attention-label", reduced) { SectionLabel("Needs you") }
        items(g.attention, key = { it.key }) { a ->
            Box(motion(reduced).padding(horizontal = 16.dp)) { AttentionCard(a, cb) }
        }
    }

    when {
        hero != null -> padded("hero", reduced) {
            HeroCard(hero, meta(hero, state), data, cb)
        }
        g.loading -> padded("hero-loading", reduced) { SkeletonTile() }
    }

    if (players && g.playing.isNotEmpty()) {
        padded("playing-label", reduced) { SectionLabel("Now playing") }
        items(g.playing, key = { "player:" + it.id }) { d ->
            Box(motion(reduced).padding(horizontal = 16.dp)) { MediaCard(d, d.id == state.selfId, data.busy, cb.media) }
        }
    }

    if (!g.noPcs || data.pins.isNotEmpty()) {
        padded("shortcuts-label", reduced) { SectionLabel("Shortcuts") }
        // ShortcutsRow pads itself so its chips scroll edge to edge.
        item("shortcuts") { ShortcutsRow(data.pins, state, data.busy, data.feedback, cb.shortcuts) }
    }

    if (g.others.isNotEmpty()) {
        padded(GLANCE_DEVICES, reduced) { SectionLabel(if (hero != null) "Other devices" else "Devices") }
        padded("devices", reduced) {
            val c = Orbit.colors
            Column(Modifier.fillMaxWidth().clip(TileShape).background(c.surface)) {
                g.others.forEachIndexed { i, d ->
                    if (i > 0) Box(Modifier.fillMaxWidth().padding(start = 74.dp).height(1.dp).background(c.line))
                    DeviceRow(
                        d, meta(d, state), data.signals[d.id],
                        tileNotice(d, d.id in g.leftBehind, onCancel = { cb.cancelPending(d) }, onWithMe = { cb.withMe(d) }),
                        isSelf = d.id == state.selfId, cb = cb.tiles,
                    )
                }
            }
        }
    } else if (!g.loading && !g.noPcs && hero == null) padded("empty", reduced) {
        NoticeCard("No devices to show yet. Pair a PC or add a device.", "Add", cb.scan, icon = R.drawable.ic_plus)
    }

    if (!g.noPcs) padded("places", reduced) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            GhostButton(if (g.unread > 0) "Agents · ${g.unread}" else "Agents", cb.agents, Modifier.weight(1f), icon = R.drawable.ic_sparkles)
            GhostButton("Notes", cb.notes, Modifier.weight(1f), icon = R.drawable.ic_notes)
        }
    }
    item("classic") {
        Box(Modifier.fillMaxWidth().navigationBarsPadding().padding(bottom = 24.dp), contentAlignment = Alignment.Center) {
            TextBtn("Classic view", onClassic, color = Orbit.colors.muted)
        }
    }
}

/** A list item with the page's 16 dp side margin and the list's placement / fade motion. */
private fun LazyListScope.padded(key: String, reduced: Boolean, content: @Composable LazyItemScope.() -> Unit) =
    item(key) { Box(motion(reduced).padding(horizontal = 16.dp)) { content() } }

/** Same motion as the classic grid (REDESIGN 4.4): placement spring + fade, none with reduced motion. */
private fun LazyItemScope.motion(reduced: Boolean): Modifier =
    if (reduced) Modifier.animateItem(fadeInSpec = null, placementSpec = null, fadeOutSpec = null)
    else Modifier.animateItem(fadeInSpec = tween(220), placementSpec = OrbitSprings.smooth(), fadeOutSpec = tween(150))

@Composable
private fun GlanceHeader(greeting: String, status: HomeGlance.Status, onSearch: () -> Unit, onSettings: () -> Unit) {
    val c = Orbit.colors
    // Top padding leaves room for the page dots HomePager draws under the status bar.
    Row(Modifier.fillMaxWidth().statusBarsPadding().padding(start = 20.dp, end = 8.dp, top = 18.dp), verticalAlignment = Alignment.Top) {
        Column(Modifier.weight(1f).padding(top = 4.dp)) {
            Text(greeting, style = MaterialTheme.typography.headlineMedium, color = c.text, modifier = Modifier.semantics { heading() })
            Spacer(Modifier.height(4.dp))
            Row(
                Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                val dot = when (status.tone) {
                    HomeGlance.Tone.Good -> c.live
                    HomeGlance.Tone.Warn -> c.warn
                    HomeGlance.Tone.Quiet -> c.offline
                }
                Box(Modifier.size(8.dp).clip(CircleShape).background(dot))
                Spacer(Modifier.width(8.dp))
                Text(status.text, style = MaterialTheme.typography.bodyMedium, color = c.muted)
            }
        }
        IconBtn(R.drawable.ic_search, "Search and commands", onSearch, tint = c.text)
        IconBtn(R.drawable.ic_settings, "Settings", onSettings, tint = c.text)
    }
}

/** The main PC: ring, name, how it's connected, and its most used actions as big buttons (no long-press needed). */
@Composable
private fun HeroCard(d: Device, meta: String, data: HomeData, cb: HomeCallbacks) {
    val c = Orbit.colors
    val haptics = rememberHaptics()
    val interaction = remember { MutableInteractionSource() }
    val actions = HomeGlance.heroActions(d)
    val pending = d.pending?.takeIf { d.online && it.action.isNotBlank() }
    Column(Modifier.fillMaxWidth().clip(TileShape).background(c.surface)) {
        Row(
            Modifier.fillMaxWidth().clickable(interaction, null, role = Role.Button, onClickLabel = "Open ${d.name}") { cb.tiles.open(d) }
                .semantics {
                    stateDescription = listOf(if (ringModel(d).online) "online" else "offline", Format.batteryLabel(d).replace("%", " percent"))
                        .filter { it.isNotBlank() }.joinToString(", ")
                }
                .padding(start = 16.dp, end = 8.dp, top = 16.dp, bottom = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            OrbitRing(d, 64.dp, Modifier.shared("ring-${d.id}"), data.signals[d.id], hero = true)
            Spacer(Modifier.width(14.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    d.name, style = MaterialTheme.typography.titleLarge, color = if (d.online) c.text else c.muted,
                    maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.shared("name-${d.id}"),
                )
                Text(
                    pending?.let { p -> Actions.pendingVerb(p.action) + (p.atInstant?.let { " " + Format.clock(it) } ?: "") } ?: meta,
                    style = MaterialTheme.typography.bodySmall.merge(Tabular), color = if (pending != null) c.warn else c.muted,
                    maxLines = 2, overflow = TextOverflow.Ellipsis,
                )
            }
            val battery = Format.batteryLabel(d)
            if (battery.isNotEmpty()) Text(
                battery, style = MaterialTheme.typography.labelMedium.merge(Tabular),
                color = if (!d.online) c.faint else if (d.battery?.charging == true) c.live else batteryColor(d.battery),
                modifier = Modifier.padding(horizontal = 4.dp),
            )
            Glyph(R.drawable.ic_chevron_right, c.faint, 18.dp)
        }
        Row(Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            actions.forEach { a ->
                if (a == HomeGlance.CLIPBOARD) {
                    val key = MainViewModel.quickKey(QuickAction.SendClipboard)
                    val fb = data.feedback[key]
                    HeroButton(
                        "Clipboard", "Send clipboard to your PCs",
                        when (fb?.ok) { true -> R.drawable.ic_check; false -> R.drawable.ic_close; null -> R.drawable.ic_clipboard },
                        busy = key in data.busy, Modifier.weight(1f),
                    ) { haptics.press(); cb.shortcuts.runQuick(QuickAction.SendClipboard) }
                } else {
                    val label = DeviceUi.label(d, a)
                    HeroButton(label, "$label ${d.name}", DeviceUi.icon(d, a), busy = false, Modifier.weight(1f)) {
                        haptics.press(); cb.tiles.run(d, a)
                    }
                }
            }
            // Offline: Wake when it can, and always a way to look again (the card must never be a dead end).
            if (!d.online) HeroButton(
                if (data.retrying) "Trying…" else "Retry", "Check again whether ${d.name} is online", R.drawable.ic_refresh,
                busy = data.retrying, Modifier.weight(1f), onClick = cb.refresh,
            )
        }
    }
}

/** A big square-ish action: icon over a label, full 48 dp+ target, the label wraps to two lines with large fonts. */
@Composable
private fun HeroButton(label: String, description: String, icon: Int, busy: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val c = Orbit.colors
    val interaction = remember { MutableInteractionSource() }
    Column(
        modifier.heightIn(min = 76.dp).pressScale(interaction).clip(ButtonShape).background(c.raised)
            .clickable(interaction, null, enabled = !busy, role = Role.Button, onClickLabel = label, onClick = onClick)
            .semantics(mergeDescendants = true) { contentDescription = description }
            .padding(horizontal = 4.dp, vertical = 12.dp),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
    ) {
        Box(Modifier.size(24.dp), contentAlignment = Alignment.Center) {
            if (busy) CircularProgressIndicator(Modifier.size(18.dp), color = c.muted, strokeWidth = 2.dp)
            else Glyph(icon, c.text, 22.dp)
        }
        Spacer(Modifier.height(6.dp))
        Text(label, style = MaterialTheme.typography.labelMedium, color = c.text, maxLines = 2, textAlign = TextAlign.Center, overflow = TextOverflow.Ellipsis)
    }
}

/** One line of the devices list: tap opens it, long-press opens the radial menu (as on the classic tiles). */
@Composable
private fun DeviceRow(d: Device, meta: String, signal: RingSignal?, notice: TileNotice?, isSelf: Boolean, cb: TileCallbacks) {
    val c = Orbit.colors
    val haptics = rememberHaptics()
    val context = LocalContext.current
    var ringBox by remember { mutableStateOf<LayoutCoordinates?>(null) }
    val findHub = Tags.isFindHub(d)
    val tagIcon = remember(d.id) { OwnTags.iconOf(context, d) }
    val model = ringModel(d)
    val lit = model.online || findHub
    val primary = DeviceUi.primaryAction(d)

    Row(
        Modifier.fillMaxWidth().heightIn(min = 72.dp)
            .deviceGestures(d, cb) { ringBox?.takeIf { it.isAttached }?.boundsInRoot()?.center ?: Offset.Zero }
            .semantics {
                stateDescription = listOf(if (model.online) "online" else "offline", Format.batteryLabel(d).replace("%", " percent"))
                    .filter { it.isNotBlank() }.joinToString(", ")
            }
            .padding(start = 14.dp, end = 4.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        OrbitRing(
            if (findHub) RingModel(1f, thin = true, tone = RingTone.Offline, online = true, charging = false) else model,
            tagIcon ?: Kinds.icon(d.kind), 44.dp, Modifier.onGloballyPositioned { ringBox = it }.shared("ring-${d.id}"), signal,
        )
        Spacer(Modifier.width(16.dp))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    d.name, style = MaterialTheme.typography.titleSmall, color = if (lit) c.text else c.muted,
                    maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false).shared("name-${d.id}"),
                )
                if (isSelf) {
                    Spacer(Modifier.width(6.dp))
                    Glyph(R.drawable.ic_phone, c.faint, 12.dp, description = "This phone")
                }
            }
            Text(
                notice?.text ?: if (findHub) "In Find Hub" else meta, style = MaterialTheme.typography.bodySmall.merge(Tabular),
                color = if (notice?.warn == true) c.warn else c.muted, maxLines = 1, overflow = TextOverflow.Ellipsis,
            )
        }
        val battery = Format.batteryLabel(d)
        if (battery.isNotEmpty()) Text(
            battery, style = MaterialTheme.typography.labelMedium.merge(Tabular),
            color = when {
                !model.online -> c.faint
                d.battery?.charging == true -> c.live
                d.battery == null -> c.muted
                else -> batteryColor(d.battery)
            },
            modifier = Modifier.padding(start = 8.dp),
        )
        val noticeAction = notice?.action
        when {
            noticeAction != null -> TextBtn(noticeAction.first, noticeAction.second, color = c.warn)
            findHub -> IconBtn(R.drawable.ic_radar, "Find ${d.name}", { haptics.press(); FindHub.open(context) }, tint = c.text)
            primary != null -> IconBtn(
                DeviceUi.icon(d, primary), "${DeviceUi.label(d, primary)} ${d.name}", { haptics.press(); cb.run(d, primary) },
                tint = if (signal?.pulse == RingPulse.Pending) c.muted else c.text,
            )
            else -> Spacer(Modifier.width(48.dp))
        }
    }
}

/** One "Needs you" card: what happened in a line, one button that deals with it. */
@Composable
private fun AttentionCard(a: HomeGlance.Attention, cb: HomeCallbacks) {
    when (a) {
        is HomeGlance.Attention.Questions -> {
            val m = a.first.msg
            val what = m.title.ifBlank { m.body.lineSequence().firstOrNull().orEmpty() }.take(80)
            Notice(
                R.drawable.ic_sparkles, if (a.count == 1) "An agent is asking" else "${a.count} agent questions are waiting",
                listOf(what, a.first.pcName).filter { it.isNotBlank() }.joinToString(" · "), "Answer", cb.agents, tint = Orbit.colors.accent,
            )
        }
        is HomeGlance.Attention.Pending -> {
            val p = a.device.pending ?: return
            val at = p.atInstant?.let { " at " + Format.clock(it) } ?: ""
            Notice(R.drawable.ic_power, "${a.device.name}: ${Actions.pendingVerb(p.action).lowercase()}$at", "Tap Cancel to keep it on",
                "Cancel", { cb.cancelPending(a.device) }, tint = Orbit.colors.warn)
        }
        is HomeGlance.Attention.LeftBehind -> Notice(
            R.drawable.ic_map_pin, "${a.device.name} left behind?", Format.lastSeen(a.device).ifEmpty { "Not connected" },
            "With me", { cb.withMe(a.device) }, tint = Orbit.colors.warn,
        )
        is HomeGlance.Attention.LowBattery -> Notice(
            R.drawable.ic_battery_low, "${a.device.name} is at ${a.level}%", "Charge it soon", "Open", { cb.tiles.open(a.device) },
            tint = Orbit.colors.warn,
        )
    }
}

@Composable
private fun Notice(icon: Int, title: String, text: String, action: String, onAction: () -> Unit, tint: Color) {
    val c = Orbit.colors
    Row(
        Modifier.fillMaxWidth().clip(TileShape).background(c.surface).padding(start = 16.dp, end = 8.dp, top = 12.dp, bottom = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Glyph(icon, tint, 20.dp)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }) {
            Text(title, style = MaterialTheme.typography.titleSmall, color = c.text)
            if (text.isNotBlank()) Text(text, style = MaterialTheme.typography.bodySmall, color = c.muted, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        Spacer(Modifier.width(8.dp))
        GhostButton(action, onAction)
    }
}
