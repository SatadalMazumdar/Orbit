// SPDX-License-Identifier: GPL-3.0-or-later
@file:OptIn(ExperimentalFoundationApi::class, ExperimentalMaterial3Api::class)

package dev.orbit.app.ui

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.InteractionSource
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.MenuDefaults
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedback
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import dev.orbit.app.R
import dev.orbit.app.data.OrbitState
import dev.orbit.app.sync.granted
import dev.orbit.shared.Battery
import dev.orbit.shared.BatteryLevel
import dev.orbit.shared.Device
import dev.orbit.shared.Kinds
import dev.orbit.shared.PhoneNumbers
import dev.orbit.shared.ui.Motion
import dev.orbit.shared.ui.Radius

val TileShape = RoundedCornerShape(Radius.tile.dp)
val CardShape = RoundedCornerShape(Radius.card.dp)
val ButtonShape = RoundedCornerShape(Radius.button.dp)
val PillShape = RoundedCornerShape(Radius.chip.dp)
val IslandShape = RoundedCornerShape(Radius.island.dp)

/** A :shared lucide drawable (white strokes) tinted. Positional tint/size first: called everywhere as Glyph(res, tint, size). */
@SuppressLint("ModifierParameter")
@Composable
fun Glyph(res: Int, tint: Color = Orbit.colors.muted, size: Dp = 18.dp, modifier: Modifier = Modifier, description: String? = null) =
    Icon(painterResource(res), contentDescription = description, tint = tint, modifier = modifier.size(size))

// --- motion + haptics ---

/** Every press scales to [Motion.pressScale] with the snappy spring (none with reduced motion). */
@Composable
fun Modifier.pressScale(interaction: InteractionSource): Modifier {
    val pressed by interaction.collectIsPressedAsState()
    val reduced = Orbit.reducedMotion
    val s by animateFloatAsState(if (pressed && !reduced) Motion.pressScale else 1f, OrbitSprings.snappy(), label = "press")
    return this.graphicsLayer { scaleX = s; scaleY = s }
}

/** Haptics for confirm, success, error and radial ticks (REDESIGN 4.4). */
class Haptics(private val h: HapticFeedback) {
    fun tick() = h.performHapticFeedback(HapticFeedbackType.SegmentTick)
    fun confirm() = h.performHapticFeedback(HapticFeedbackType.Confirm)
    fun reject() = h.performHapticFeedback(HapticFeedbackType.Reject)
    fun press() = h.performHapticFeedback(HapticFeedbackType.ContextClick)
    fun long() = h.performHapticFeedback(HapticFeedbackType.LongPress)
}

@Composable
fun rememberHaptics(): Haptics {
    val h = LocalHapticFeedback.current
    return remember(h) { Haptics(h) }
}

// --- basics ---

@Composable
fun LogoTile(size: Dp = 28.dp) {
    val c = Orbit.colors
    Box(Modifier.size(size).clip(CircleShape).background(c.accent), contentAlignment = Alignment.Center) {
        Glyph(R.drawable.ic_orbit, c.accentText, size * 0.62f)
    }
}

@Composable
fun StatusDot(online: Boolean, size: Dp = 8.dp) {
    val c = Orbit.colors
    Box(Modifier.size(size).clip(CircleShape).background(if (online) c.live else c.offline))
}

@Composable
fun batteryColor(b: Battery?): Color {
    val c = Orbit.colors
    return when (BatteryLevel.of(b)) {
        BatteryLevel.WARN -> c.warn
        BatteryLevel.BAD -> c.bad
        else -> c.text
    }
}

/** Kind glyph in a small rounded square (share sheet targets). */
@Composable
fun KindTile(kind: String, online: Boolean, size: Int = 32) {
    val c = Orbit.colors
    Box(
        Modifier.size(size.dp).clip(ButtonShape).background(c.raised),
        contentAlignment = Alignment.Center,
    ) { Glyph(Kinds.icon(kind), if (online) c.text else c.faint, (size * 0.53f).dp) }
}

@Composable
fun SectionLabel(text: String, modifier: Modifier = Modifier, trailing: @Composable (() -> Unit)? = null) {
    Row(
        modifier.fillMaxWidth().padding(top = 10.dp).then(settingHighlight(text)).padding(start = 4.dp, top = 6.dp, bottom = 6.dp)
            .semantics(mergeDescendants = true) { heading() },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(text, style = MaterialTheme.typography.titleSmall, color = Orbit.colors.muted, modifier = Modifier.weight(1f))
        trailing?.invoke()
    }
}

/** Card: surface layer, 16 dp radius, no border (depth comes from the layer). */
@Composable
fun Panel(
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    onLongClick: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val c = Orbit.colors
    var m = modifier.fillMaxWidth().clip(CardShape).background(c.surface)
    if (onClick != null || onLongClick != null) m = m.combinedClickable(onClick = onClick ?: {}, onLongClick = onLongClick)
    Column(m, content = content)
}

@Composable
fun PrimaryButton(
    text: String, onClick: () -> Unit, modifier: Modifier = Modifier, icon: Int? = null,
    enabled: Boolean = true, busy: Boolean = false,
) {
    val c = Orbit.colors
    val interaction = remember { MutableInteractionSource() }
    Button(
        onClick, modifier.heightIn(min = 48.dp).pressScale(interaction), enabled = enabled && !busy, shape = PillShape,
        colors = ButtonDefaults.buttonColors(c.accent, c.accentText, c.accent.copy(alpha = 0.4f), c.accentText.copy(alpha = 0.7f)),
        contentPadding = PaddingValues(horizontal = 20.dp), elevation = null, interactionSource = interaction,
    ) {
        if (busy) CircularProgressIndicator(Modifier.size(14.dp), color = c.accentText, strokeWidth = 1.5.dp)
        else if (icon != null) Glyph(icon, LocalContentColor.current, 16.dp)
        if (busy || icon != null) Spacer(Modifier.width(8.dp))
        Text(text, style = MaterialTheme.typography.labelLarge)
    }
}

@Composable
fun GhostButton(
    text: String, onClick: () -> Unit, modifier: Modifier = Modifier, icon: Int? = null,
    enabled: Boolean = true, danger: Boolean = false,
) {
    val c = Orbit.colors
    val interaction = remember { MutableInteractionSource() }
    OutlinedButton(
        onClick, modifier.heightIn(min = 48.dp).pressScale(interaction), enabled = enabled, shape = PillShape,
        colors = ButtonDefaults.outlinedButtonColors(containerColor = c.raised, contentColor = if (danger) c.danger else c.text),
        border = BorderStroke(0.dp, Color.Transparent), contentPadding = PaddingValues(horizontal = 18.dp), interactionSource = interaction,
    ) {
        if (icon != null) {
            Glyph(icon, LocalContentColor.current, 16.dp)
            Spacer(Modifier.width(8.dp))
        }
        Text(text, style = MaterialTheme.typography.labelLarge)
    }
}

@Composable
fun TextBtn(text: String, onClick: () -> Unit, color: Color = Orbit.colors.text, enabled: Boolean = true) =
    TextButton(onClick, Modifier.heightIn(min = 48.dp), enabled = enabled, shape = PillShape, colors = ButtonDefaults.textButtonColors(contentColor = color)) {
        Text(text, style = MaterialTheme.typography.labelLarge)
    }

@Composable
fun IconBtn(res: Int, description: String, onClick: () -> Unit, modifier: Modifier = Modifier, tint: Color = Orbit.colors.muted, enabled: Boolean = true) =
    IconButton(onClick, modifier.size(48.dp), enabled = enabled) {
        Glyph(res, if (enabled) tint else tint.copy(alpha = 0.35f), 20.dp, description = description)
    }

@Composable
fun Field(
    value: String, onChange: (String) -> Unit, label: String, modifier: Modifier = Modifier,
    placeholder: String? = null, keyboard: KeyboardOptions = KeyboardOptions.Default, mono: Boolean = false,
    error: Boolean = false, visual: VisualTransformation = VisualTransformation.None, onDone: (() -> Unit)? = null,
) {
    val c = Orbit.colors
    OutlinedTextField(
        value, onChange, modifier.fillMaxWidth(), singleLine = true,
        label = { Text(label) },
        placeholder = placeholder?.let { p -> { Text(p, color = c.faint) } },
        isError = error, keyboardOptions = keyboard, visualTransformation = visual,
        keyboardActions = if (onDone != null) androidx.compose.foundation.text.KeyboardActions(onDone = { onDone() }) else androidx.compose.foundation.text.KeyboardActions.Default,
        shape = ButtonShape,
        textStyle = MaterialTheme.typography.bodyLarge.let { if (mono) it.merge(Tabular) else it },
        colors = OutlinedTextFieldDefaults.colors(
            focusedTextColor = c.text, unfocusedTextColor = c.text, focusedBorderColor = c.muted, unfocusedBorderColor = c.line,
            focusedContainerColor = Color.Transparent, unfocusedContainerColor = Color.Transparent,
            focusedLabelColor = c.muted, unfocusedLabelColor = c.faint, cursorColor = c.text,
            errorBorderColor = c.bad, errorLabelColor = c.bad, errorCursorColor = c.text,
        ),
    )
}

@Composable
fun OrbitSwitch(checked: Boolean, onChange: ((Boolean) -> Unit)?) {
    val c = Orbit.colors
    Switch(
        checked, onChange,
        colors = SwitchDefaults.colors(
            checkedThumbColor = c.bg, checkedTrackColor = c.live, checkedBorderColor = c.live,
            uncheckedThumbColor = c.muted, uncheckedTrackColor = c.raised, uncheckedBorderColor = c.line,
        ),
    )
}

@Composable
fun OrbitCheckbox(checked: Boolean, onChange: ((Boolean) -> Unit)?) {
    val c = Orbit.colors
    Checkbox(checked, onChange, colors = CheckboxDefaults.colors(checkedColor = c.accent, uncheckedColor = c.faint, checkmarkColor = c.accentText))
}

/** 2 dp indeterminate line while syncing. */
@Composable
fun ProgressLine(visible: Boolean) {
    Box(Modifier.fillMaxWidth().height(2.dp)) {
        if (visible) LinearProgressIndicator(
            Modifier.fillMaxWidth().height(2.dp), color = Orbit.colors.muted, trackColor = Color.Transparent,
            strokeCap = StrokeCap.Round, gapSize = 0.dp,
        )
    }
}

@Composable
fun ConfirmDialog(
    title: String, confirm: String, onConfirm: () -> Unit, onDismiss: () -> Unit, text: String? = null, danger: Boolean = true,
    dismiss: String = "Cancel", secure: Boolean = false,
) {
    val c = Orbit.colors
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = { TextBtn(confirm, onConfirm, if (danger) c.danger else c.text) },
        dismissButton = { TextBtn(dismiss, onDismiss, c.muted) },
        title = {
            if (secure) NoObscuredTouches()
            Text(title, style = MaterialTheme.typography.titleLarge)
        },
        text = text?.let { t -> { Text(t, style = MaterialTheme.typography.bodyMedium) } },
        containerColor = c.surface, titleContentColor = c.text, textContentColor = c.muted,
        shape = IslandShape, tonalElevation = 0.dp,
    )
}

/**
 * While composed, taps on this window are dropped when another app draws over it. For questions another app can
 * bring up (pairing: orbit://pair links and the offer notification reach an exported activity), so an overlay
 * can't cover the text and collect the tap on Pair.
 */
@Composable
fun NoObscuredTouches() {
    val view = androidx.compose.ui.platform.LocalView.current
    DisposableEffect(view) {
        val was = view.filterTouchesWhenObscured
        view.filterTouchesWhenObscured = true
        onDispose { view.filterTouchesWhenObscured = was }
    }
}

/** Single text input dialog; [validate] returns an error message or null. */
@Composable
fun TextDialog(
    title: String, label: String, initial: String, confirm: String, onConfirm: (String) -> Unit, onDismiss: () -> Unit,
    placeholder: String? = null, mono: Boolean = false, keyboard: KeyboardOptions = KeyboardOptions.Default,
    validate: (String) -> String? = { null },
) {
    val c = Orbit.colors
    var value by rememberSaveable { mutableStateOf(initial) }
    var error by remember { mutableStateOf<String?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = {
            TextBtn(confirm, {
                error = validate(value)
                if (error == null) onConfirm(value.trim())
            })
        },
        dismissButton = { TextBtn("Cancel", onDismiss, c.muted) },
        title = { Text(title, style = MaterialTheme.typography.titleLarge) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Field(value, { value = it; error = null }, label, placeholder = placeholder, mono = mono, keyboard = keyboard, error = error != null)
                error?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.bad) }
            }
        },
        containerColor = c.surface, titleContentColor = c.text, textContentColor = c.muted,
        shape = IslandShape, tonalElevation = 0.dp,
    )
}

/** Row inside a [Panel]: title, optional subtitle, trailing content. */
@Composable
fun SettingRow(
    title: String, subtitle: String? = null, onClick: (() -> Unit)? = null, icon: Int? = null,
    subtitleColor: Color = Orbit.colors.muted, trailing: @Composable (() -> Unit)? = null,
) {
    val c = Orbit.colors
    Row(
        Modifier.fillMaxWidth().then(settingHighlight(title)).then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier)
            .heightIn(min = 56.dp).padding(horizontal = 16.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) {
            Glyph(icon, c.muted, 20.dp)
            Spacer(Modifier.width(14.dp))
        }
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleSmall, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
            subtitle?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = subtitleColor) }
        }
        trailing?.let {
            Spacer(Modifier.width(8.dp))
            it()
        }
    }
}

@Composable
fun Divider() = Box(Modifier.fillMaxWidth().padding(horizontal = 16.dp).height(1.dp).background(Orbit.colors.line))

/** Screen header: title + optional subtitle left, [actions] right. */
@Composable
fun ScreenHeader(title: String, subtitle: String? = null, onBack: (() -> Unit)? = null, actions: @Composable (() -> Unit)? = null) {
    val c = Orbit.colors
    Row(
        Modifier.fillMaxWidth().statusBarsPadding().heightIn(min = 56.dp).padding(start = if (onBack != null) 4.dp else 20.dp, end = 8.dp, top = 4.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        onBack?.let { IconBtn(R.drawable.ic_chevron_left, "Back", it, tint = c.text) }
        Column(Modifier.weight(1f).semantics(mergeDescendants = true) { heading() }) {
            Text(title, style = MaterialTheme.typography.titleLarge, color = c.text)
            subtitle?.let { Text(it, style = MaterialTheme.typography.bodySmall.merge(Tabular), color = c.muted, maxLines = 1, overflow = TextOverflow.Ellipsis) }
        }
        actions?.invoke()
    }
}

@Composable
fun SheetHandle() = Box(
    Modifier.padding(top = 10.dp, bottom = 6.dp).size(width = 36.dp, height = 4.dp)
        .clip(RoundedCornerShape(2.dp)).background(Orbit.colors.line),
)

/** Modal sheet in the Orbit style (surface, handle, no tonal tint) with an in-sheet toast. */
@Composable
fun OrbitSheet(
    onDismiss: () -> Unit, toast: Toast?, content: @Composable () -> Unit,
) {
    val c = Orbit.colors
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = c.surface, contentColor = c.text, tonalElevation = 0.dp,
        scrimColor = Color.Black.copy(alpha = if (c.isDark) 0.6f else 0.32f),
        shape = RoundedCornerShape(topStart = Radius.island.dp, topEnd = Radius.island.dp),
        dragHandle = { SheetHandle() },
    ) {
        Box {
            content()
            ToastHost(toast, Modifier.align(Alignment.BottomCenter))
        }
    }
}

@Composable
fun TextChip(label: String, selected: Boolean = false, icon: Int? = null, onClick: () -> Unit) {
    val c = Orbit.colors
    val interaction = remember { MutableInteractionSource() }
    Row(
        Modifier.heightIn(min = 48.dp).pressScale(interaction).clip(PillShape).background(if (selected) c.accent else c.raised)
            .clickable(interaction, null, role = Role.Button, onClick = onClick).padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        icon?.let { Glyph(it, if (selected) c.accentText else c.text, 16.dp); Spacer(Modifier.width(8.dp)) }
        Text(label, style = MaterialTheme.typography.labelLarge, color = if (selected) c.accentText else c.text, maxLines = 1)
    }
}

@Composable
fun OrbitMenu(expanded: Boolean, onDismiss: () -> Unit, content: @Composable () -> Unit) {
    val c = Orbit.colors
    DropdownMenu(
        expanded, onDismiss, containerColor = c.raised, shape = CardShape,
        tonalElevation = 0.dp, shadowElevation = 6.dp,
    ) { content() }
}

@Composable
fun MenuItem(text: String, icon: Int, danger: Boolean = false, onClick: () -> Unit) {
    val c = Orbit.colors
    DropdownMenuItem(
        text = { Text(text, style = MaterialTheme.typography.bodyMedium) }, onClick = onClick,
        leadingIcon = { Glyph(icon, if (danger) c.danger else c.muted, 18.dp) },
        colors = MenuDefaults.itemColors(textColor = if (danger) c.danger else c.text),
        modifier = Modifier.heightIn(min = 48.dp),
    )
}

/** One-line notice with an action (permission denied, connection problems). */
@Composable
fun NoticeCard(text: String, action: String, onAction: () -> Unit, onDismiss: (() -> Unit)? = null, icon: Int = R.drawable.ic_bluetooth, warn: Boolean = false) {
    val c = Orbit.colors
    Panel {
        Row(Modifier.padding(start = 16.dp, end = 4.dp, top = 4.dp, bottom = 4.dp).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }, verticalAlignment = Alignment.CenterVertically) {
            Glyph(icon, if (warn) c.warn else c.muted, 18.dp)
            Spacer(Modifier.width(12.dp))
            Text(text, style = MaterialTheme.typography.bodySmall, color = c.text, modifier = Modifier.weight(1f))
            TextBtn(action, onAction)
            onDismiss?.let { IconBtn(R.drawable.ic_close, "Dismiss", it) }
        }
    }
}

/** Small outlined pill ("This phone"). */
@Composable
fun Tag(text: String, color: Color = Orbit.colors.muted) {
    val c = Orbit.colors
    Text(
        text, style = MaterialTheme.typography.labelSmall, color = color, maxLines = 1,
        modifier = Modifier.clip(PillShape).border(1.dp, c.line, PillShape).padding(horizontal = 8.dp, vertical = 2.dp),
    )
}

// --- helpers shared by screens ---

internal const val TAILSCALE_PKG = "com.tailscale.ipn"

/** Opens the Tailscale app, or its store page when it isn't installed. */
fun openTailscale(context: Context) {
    val launch = context.packageManager.getLaunchIntentForPackage(TAILSCALE_PKG)
    val intent = launch ?: Intent(Intent.ACTION_VIEW, "market://details?id=$TAILSCALE_PKG".toUri())
    val ok = runCatching { context.startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.isSuccess
    if (!ok) runCatching {
        context.startActivity(Intent(Intent.ACTION_VIEW, "https://tailscale.com/download/android".toUri()).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }
}

/** Phones that can place calls for this one (PROTOCOL 14: their Device lists `call`). */
fun callPhones(st: OrbitState): List<Device> = st.visible.filter { it.id != st.selfId && !it.isAccessory && "call" in it.actions }

/**
 * Calls [number] from this phone: straight away when Orbit may place calls and the number is plain digits (no MMI /
 * USSD codes), else through the dialer for the user to press Call.
 */
@SuppressLint("MissingPermission") // CALL_PHONE checked right here
fun callHere(context: Context, number: String) {
    val clean = PhoneNumbers.sanitize(number)
    val intent = if (clean != null && granted(context, android.Manifest.permission.CALL_PHONE)) Intent(Intent.ACTION_CALL, Uri.fromParts("tel", clean, null))
    else Intent(Intent.ACTION_DIAL, Uri.fromParts("tel", number, null))
    runCatching { context.startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
}

fun textHere(context: Context, number: String) {
    runCatching { context.startActivity(Intent(Intent.ACTION_SENDTO, Uri.fromParts("smsto", number, null)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
}

fun List<String>.move(i: Int, by: Int): List<String> {
    val j = (i + by).coerceIn(0, lastIndex)
    return toMutableList().also { it.add(j, it.removeAt(i)) }
}
