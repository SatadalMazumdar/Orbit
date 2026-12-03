// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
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
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import dev.orbit.app.R
import dev.orbit.app.data.LiveEvents
import dev.orbit.shared.CallInfo
import dev.orbit.shared.MediaControl
import dev.orbit.shared.Msgs
import kotlinx.coroutines.delay

/** One island per call (REDESIGN 6.1): it morphs through ringing → connecting → active → ended, never re-opens. */
private enum class Phase { Ringing, Connecting, Active, Ended }

private fun phase(c: CallInfo): Phase = when {
    c.state == CallInfo.STATE_RINGING -> Phase.Ringing
    c.state == CallInfo.STATE_ANSWERING -> Phase.Connecting
    c.state == CallInfo.STATE_ENDED -> Phase.Ended
    else -> Phase.Active
}

class IslandCallbacks(
    val act: (IslandCall, String) -> Unit,
    val callBack: (CallInfo) -> Unit,
    val text: (CallInfo) -> Unit,
    val stopRinging: () -> Unit,
    val consent: (LiveEvents.Consent) -> Unit,
)

/** The top of Home: call island(s), "this phone is ringing", consent requests. Empty = nothing drawn. */
@Composable
fun IslandStack(calls: List<IslandCall>, ringing: Boolean, consents: List<LiveEvents.Consent>, cb: IslandCallbacks, modifier: Modifier = Modifier) {
    val reduced = Orbit.reducedMotion
    Column(modifier.fillMaxWidth().animateContentSize(motion(MotionKind.Smooth)), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        calls.forEach { call -> key(call.info.key) { CallIsland(call, cb) } }
        AnimatedVisibility(
            ringing,
            enter = if (reduced) fadeIn(tween(120)) else fadeIn() + expandVertically(OrbitSprings.smooth()),
            exit = if (reduced) fadeOut(tween(120)) else fadeOut() + shrinkVertically(),
        ) {
            Pill(R.drawable.ic_ring, "This phone is ringing", "Find my phone", Orbit.colors.danger) {
                PillButton("Stop", R.drawable.ic_ring_off, Orbit.colors.danger, cb.stopRinging)
            }
        }
        consents.forEach { c ->
            key(c.tag) {
                Pill(R.drawable.ic_key, c.text, "Waiting for your answer", Orbit.colors.warn) {
                    PillButton("Review", R.drawable.ic_chevron_right, Orbit.colors.text) { cb.consent(c) }
                }
            }
        }
    }
}

@Composable
private fun key(k: Any, content: @Composable () -> Unit) = androidx.compose.runtime.key(k) { content() }

@Composable
private fun CallIsland(call: IslandCall, cb: IslandCallbacks) {
    val c = Orbit.colors
    val info = call.info
    val p = phase(info)
    Box(
        Modifier.padding(horizontal = 12.dp).fillMaxWidth().clip(IslandShape)
            .background(if (p == Phase.Ringing) c.raised else c.surface)
            .semantics(mergeDescendants = false) { liveRegion = LiveRegionMode.Polite }
            .padding(10.dp),
    ) {
        AnimatedContent(
            p,
            transitionSpec = { (fadeIn(tween(180)) togetherWith fadeOut(tween(120))).using(SizeTransform(clip = false) { _, _ -> OrbitSprings.smooth() }) },
            label = "island",
        ) { ph ->
            Row(verticalAlignment = Alignment.CenterVertically) {
                Avatar(info, ph)
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(info.label, style = MaterialTheme.typography.titleSmall, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(subtitle(info, ph), style = MaterialTheme.typography.bodySmall.merge(Tabular), color = c.muted,
                        maxLines = 2, overflow = TextOverflow.Ellipsis)
                }
                Buttons(call, ph, cb)
            }
        }
    }
}

@Composable
private fun subtitle(c: CallInfo, p: Phase): String {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(p) { while (p == Phase.Active) { now = System.currentTimeMillis(); delay(1000) } }
    val dur = if (c.since > 0) MediaControl.clock((now - c.since).coerceAtLeast(0)) else ""
    return when (p) {
        Phase.Ringing -> "Incoming · ${c.phoneName}"
        Phase.Connecting -> "Connecting…"
        Phase.Active -> listOf(dur, "on ${c.phoneName.ifBlank { "phone" }}").filter { it.isNotBlank() }.joinToString(" · ")
        Phase.Ended -> "Call ended" + if (dur.isNotEmpty()) " · $dur" else ""
    }
}

@Composable
private fun Buttons(call: IslandCall, p: Phase, cb: IslandCallbacks) {
    val c = Orbit.colors
    val info = call.info
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
        when (p) {
            Phase.Ringing -> {
                RoundButton(R.drawable.ic_close, "Decline", c.danger, Color.White) { cb.act(call, Msgs.CALL_DECLINE) }
                RoundButton(R.drawable.ic_phone, "Answer", c.live, c.bg) { cb.act(call, Msgs.CALL_ANSWER) }
            }
            Phase.Connecting, Phase.Active -> {
                RoundButton(R.drawable.ic_close, "End call", c.danger, Color.White) { cb.act(call, Msgs.CALL_HANGUP) }
            }
            Phase.Ended -> {
                if (!info.number.isNullOrBlank()) {
                    RoundButton(R.drawable.ic_send, "Text ${info.label}", c.raisedHover, c.text) { cb.text(info) }
                    PillButton("Call back", R.drawable.ic_phone, c.text) { cb.callBack(info) }
                }
            }
        }
    }
}

/** Initial in a ring: pulses while ringing, sweeps while connecting, full while active. */
@Composable
private fun Avatar(c: CallInfo, p: Phase) {
    val col = Orbit.colors
    val reduced = Orbit.reducedMotion
    val visible by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val loop = !reduced && visible.isAtLeast(Lifecycle.State.STARTED)
    val pulse = if (loop && p == Phase.Ringing) {
        rememberInfiniteTransition(label = "callPulse").animateFloat(1f, 1.18f, infiniteRepeatable(tween(700, easing = LinearEasing), RepeatMode.Reverse), label = "s").value
    } else 1f
    val signal = if (p == Phase.Connecting) RingSignal(RingPulse.Pending, 1) else null
    Box(Modifier.size(48.dp), contentAlignment = Alignment.Center) {
        OrbitRing(
            RingModel(1f, thin = p != Phase.Active, tone = if (p == Phase.Ended) RingTone.Offline else RingTone.Live, online = p != Phase.Ended, charging = false),
            null, 48.dp, Modifier.graphicsLayer { scaleX = pulse; scaleY = pulse }, signal,
        )
        Text(c.label.trim().take(1).uppercase(), style = MaterialTheme.typography.titleMedium, color = col.text)
    }
}

@Composable
private fun RoundButton(icon: Int, label: String, bg: Color, fg: Color, onClick: () -> Unit) {
    Box(
        Modifier.size(48.dp).clip(CircleShape).background(bg).clickable(role = Role.Button, onClickLabel = label, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) { Glyph(icon, fg, 20.dp, description = label) }
}

@Composable
private fun PillButton(label: String, icon: Int, tint: Color, onClick: () -> Unit) {
    val c = Orbit.colors
    Row(
        Modifier.heightIn(min = 48.dp).clip(PillShape).background(c.raisedHover).clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Glyph(icon, tint, 16.dp)
        Spacer(Modifier.width(6.dp))
        Text(label, style = MaterialTheme.typography.labelLarge, color = tint)
    }
}

/** Island-shaped notice (ringing, consent). */
@Composable
private fun Pill(icon: Int, title: String, subtitle: String, tint: Color, action: @Composable () -> Unit) {
    val c = Orbit.colors
    Row(
        Modifier.padding(horizontal = 12.dp).fillMaxWidth().clip(IslandShape).background(c.raised)
            .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Assertive }
            .padding(start = 16.dp, end = 8.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Glyph(icon, tint, 20.dp)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleSmall, color = c.text, maxLines = 2, overflow = TextOverflow.Ellipsis)
            Text(subtitle, style = MaterialTheme.typography.bodySmall, color = c.muted)
        }
        action()
    }
}
