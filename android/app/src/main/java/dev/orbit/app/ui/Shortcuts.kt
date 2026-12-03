// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import dev.orbit.app.R
import dev.orbit.app.data.OrbitState
import dev.orbit.app.timers.PhoneFocus
import dev.orbit.shared.Quick
import dev.orbit.shared.QuickAction
import dev.orbit.shared.QuickInfo
import dev.orbit.shared.Scene

/** One Shortcut chip: a pinned action / scene, or an unpinned scene (REDESIGN 3: Quick + Scenes merged). */
private class ShortcutItem(val key: String, val pin: QuickAction?, val scene: Scene?, val info: QuickInfo?)

class ShortcutCallbacks(
    val runQuick: (QuickAction) -> Unit,
    val runScene: (Scene) -> Unit,
    val remove: (QuickAction) -> Unit,
    val move: (QuickAction, Int) -> Unit,
    val add: () -> Unit,
    val toggleFocus: (Boolean) -> Unit,
)

/** Horizontal Shortcuts row: pins first, then scenes that aren't pinned, then "+". Long-press a pin: remove / move. */
@Composable
fun ShortcutsRow(pins: List<QuickAction>, state: OrbitState, busy: Set<String>, feedback: Map<String, Feedback>, cb: ShortcutCallbacks) {
    val pinnedScenes = pins.filterIsInstance<QuickAction.RunScene>().map { it.sceneId }.toSet()
    val items = pins.map { q -> ShortcutItem("pin:" + q.id, q, null, Quick.describe(q, state.devices, state.scenes)) } +
        state.scenes.filter { it.id !in pinnedScenes }.map { s -> ShortcutItem("scene:" + s.id, null, s, null) }
    val ctx = LocalContext.current
    val focusOn by PhoneFocus.on(ctx).collectAsState()
    LazyRow(
        Modifier.fillMaxWidth(), contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        item(key = "focus") { // PROTOCOL 25.3: focus on every device (DND, media paused), from any PC
            val on = focusOn == true
            Chip(if (on) "End focus" else "Focus", R.drawable.ic_sleep, MainViewModel.FOCUS_KEY in busy, feedback[MainViewModel.FOCUS_KEY],
                hold = false, danger = false, dimmed = false, onClick = { cb.toggleFocus(!on) }, onLongClick = null, a11y = emptyList())
        }
        items(items, key = { it.key }) { item ->
            val pin = item.pin
            if (pin != null) {
                val info = item.info!!
                val key = MainViewModel.quickKey(pin)
                PinChip(info, key in busy, feedback[key], pin, cb)
            } else {
                val s = item.scene!!
                val key = MainViewModel.sceneKey(s.id)
                Chip(s.label, R.drawable.ic_play, key in busy, feedback[key], hold = s.destructive, danger = s.destructive, dimmed = false,
                    onClick = { cb.runScene(s) }, onLongClick = null, a11y = emptyList())
            }
        }
        item(key = "add") {
            val interaction = remember { MutableInteractionSource() }
            Box(
                Modifier.size(48.dp).pressScale(interaction).clip(PillShape).background(Orbit.colors.raised)
                    .clickable(interaction, null, role = Role.Button, onClickLabel = "Add a shortcut", onClick = cb.add),
                contentAlignment = Alignment.Center,
            ) { Glyph(R.drawable.ic_plus, Orbit.colors.text, 20.dp, description = "Add a shortcut") }
        }
    }
}

@Composable
private fun PinChip(info: QuickInfo, busy: Boolean, fb: Feedback?, q: QuickAction, cb: ShortcutCallbacks) {
    var menu by remember { mutableStateOf(false) }
    Box {
        Chip(
            info.title, info.iconRes, busy, fb, hold = info.hold, danger = info.destructive, dimmed = !info.available,
            onClick = { cb.runQuick(q) }, onLongClick = { menu = true },
            a11y = listOf("Remove from Shortcuts" to { cb.remove(q) }, "Move left" to { cb.move(q, -1) }, "Move right" to { cb.move(q, 1) }),
        )
        OrbitMenu(menu, { menu = false }) {
            MenuItem("Remove", R.drawable.ic_close) { menu = false; cb.remove(q) }
            MenuItem("Move left", R.drawable.ic_chevron_left) { menu = false; cb.move(q, -1) }
            MenuItem("Move right", R.drawable.ic_chevron_right) { menu = false; cb.move(q, 1) }
        }
    }
}

/** Pill chip with inline result: spinner → ✓ / ✕. [hold]: hold to confirm (sign out, hibernate, destructive scenes). */
@Composable
private fun Chip(
    label: String, icon: Int, busy: Boolean, fb: Feedback?, hold: Boolean, danger: Boolean, dimmed: Boolean,
    onClick: () -> Unit, onLongClick: (() -> Unit)?, a11y: List<Pair<String, () -> Unit>>,
) {
    val c = Orbit.colors
    val interaction = remember { MutableInteractionSource() }
    val inner: @Composable (Boolean) -> Unit = { hint ->
        Row(Modifier.heightIn(min = 48.dp).padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
            AnimatedContent(
                when { busy -> 1; fb?.ok == true -> 2; fb?.ok == false -> 3; else -> 0 },
                transitionSpec = { fadeIn(tween(120)) togetherWith fadeOut(tween(90)) }, label = "chipIcon",
            ) { s ->
                Box(Modifier.size(18.dp), contentAlignment = Alignment.Center) {
                    when (s) {
                        1 -> CircularProgressIndicator(Modifier.size(14.dp), color = c.muted, strokeWidth = 1.5.dp)
                        2 -> Glyph(R.drawable.ic_check, c.ok, 18.dp)
                        3 -> Glyph(R.drawable.ic_close, c.bad, 18.dp)
                        else -> Glyph(icon, if (danger) c.danger else c.text, 18.dp)
                    }
                }
            }
            Spacer(Modifier.width(8.dp))
            Text(if (hint) "Hold to confirm" else label, style = MaterialTheme.typography.labelLarge,
                color = if (hint) c.danger else if (dimmed) c.muted else c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
    val base = Modifier.pressScale(interaction).clip(PillShape).background(c.raised)
        .semantics { customActions = a11y.map { (l, r) -> CustomAccessibilityAction(l) { r(); true } } }
    if (hold) HoldSurface(label, onClick, base, PillShape, enabled = !busy) { hint -> inner(hint) }
    else Box(base.combinedClickable(interaction, null, enabled = !busy, role = Role.Button, onLongClick = onLongClick, onClick = onClick)) { inner(false) }
}

/** "+" on the Shortcuts row: every device action, scene and all-PC action to pin (a sheet, not a screen). */
@Composable
fun ShortcutPicker(pins: List<QuickAction>, state: OrbitState, toast: Toast?, onAdd: (QuickAction) -> Unit, onDismiss: () -> Unit) {
    val c = Orbit.colors
    val ids = pins.map { it.id }.toSet()
    val groups = Quick.candidates(state.devices, state.scenes)
    OrbitSheet(onDismiss, toast) {
        LazyColumn(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, bottom = 16.dp)) {
            item {
                Text("Add a shortcut", style = MaterialTheme.typography.headlineSmall, color = c.text, modifier = Modifier.padding(horizontal = 4.dp))
                Text("One tap from Home, the widget and the launcher icon (${pins.size}/${Quick.MAX_PINS}).",
                    style = MaterialTheme.typography.bodySmall, color = c.muted, modifier = Modifier.padding(horizontal = 4.dp, vertical = 4.dp))
            }
            groups.forEach { (title, list) ->
                val addable = list.filter { it.id !in ids }
                if (addable.isEmpty()) return@forEach
                item { SectionLabel(title) }
                item {
                    Panel {
                        addable.forEachIndexed { i, q ->
                            if (i > 0) Divider()
                            val info = Quick.describe(q, state.devices, state.scenes)
                            val full = ids.size >= Quick.MAX_PINS
                            SettingRow(info.title, info.subtitle.ifBlank { null }, if (full) null else ({ onAdd(q) }), icon = info.iconRes) {
                                IconBtn(R.drawable.ic_plus, "Add ${info.title}", { onAdd(q) }, enabled = !full, tint = c.text)
                            }
                        }
                    }
                }
            }
            item { Spacer(Modifier.height(40.dp)) }
        }
    }
}
