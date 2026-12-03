// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.agent

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.view.KeyEvent
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.orbit.app.R
import dev.orbit.app.ui.CardShape
import dev.orbit.app.ui.GhostButton
import dev.orbit.app.ui.Glyph
import dev.orbit.app.ui.IconBtn
import dev.orbit.app.ui.NotesInput
import dev.orbit.app.ui.Orbit
import dev.orbit.app.ui.OrbitTheme
import dev.orbit.app.ui.PillShape
import dev.orbit.app.ui.PrimaryButton
import dev.orbit.app.ui.Tabular
import dev.orbit.app.ui.markdownItems
import dev.orbit.app.ui.readingStyle
import dev.orbit.shared.AgentCallBody
import dev.orbit.shared.AgentCalls
import dev.orbit.shared.AgentMsgs
import dev.orbit.shared.Markdown
import dev.orbit.shared.MdBlock
import dev.orbit.shared.MdTarget
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.Duration
import java.time.Instant

/**
 * An agent's call, full screen like a phone call (docs/NOTES.md 6, "calls"): over the lock screen, screen on. Who
 * calls and from which PC, why, the question with its details (Markdown shown as plain styled text: nothing of it is
 * ever run), the answers, the time left, Dismiss. It closes by itself when the call ends anywhere or expires.
 */
class AgentCallActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        window.decorView.filterTouchesWhenObscured = true
        if (Build.VERSION.SDK_INT >= 27) { setShowWhenLocked(true); setTurnScreenOn(true) }
        else @Suppress("DEPRECATION") window.addFlags(WindowManager.LayoutParams.FLAG_SHOW_WHEN_LOCKED or WindowManager.LayoutParams.FLAG_TURN_SCREEN_ON)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        if (AgentCallCenter.active.value == null) { finish(); return }
        setContent {
            OrbitTheme {
                val active by AgentCallCenter.active.collectAsState()
                LaunchedEffect(active == null) { if (active == null) finish() }
                // The last call keeps showing while the screen closes.
                val shown = remember { arrayOfNulls<AgentCalls.Active>(1) }
                active?.let { shown[0] = it }
                shown[0]?.let { CallScreen(it) }
            }
        }
    }

    /** A volume key silences the ringing, as on a phone call; the call stays. */
    override fun onKeyDown(keyCode: Int, event: KeyEvent?): Boolean {
        if ((keyCode == KeyEvent.KEYCODE_VOLUME_DOWN || keyCode == KeyEvent.KEYCODE_VOLUME_UP) && AgentCallCenter.active.value?.ringing == true) {
            AgentCallCenter.silence(this)
            return true
        }
        return super.onKeyDown(keyCode, event)
    }

    @Composable
    private fun CallScreen(a: AgentCalls.Active) {
        val c = Orbit.colors
        val call = a.call
        val scope = rememberCoroutineScope()
        val now by produceState(Instant.now()) { while (true) { delay(500); value = Instant.now() } }
        var sending by remember(call.id) { mutableStateOf<String?>(null) } // the answer on its way; "" = dismissing
        var problem by remember(call.id) { mutableStateOf<String?>(null) }
        var text by rememberSaveable(call.id) { mutableStateOf("") }
        val blocks by produceState<List<MdBlock>>(emptyList(), call.body) { value = withContext(Dispatchers.Default) { Markdown.parse(call.body) } }
        val tint = if (call.priority) c.danger else c.live

        fun send(answer: String) {
            if (sending != null || answer.isBlank()) return
            sending = answer
            problem = null
            scope.launch {
                val why = AgentCallCenter.answer(this@AgentCallActivity, answer)
                sending = null
                problem = why
                if (why == null) android.widget.Toast.makeText(this@AgentCallActivity, "Answer sent to ${call.pcName}", android.widget.Toast.LENGTH_SHORT).show()
            }
        }
        fun dismiss() {
            if (sending != null) return
            sending = ""
            problem = null
            scope.launch {
                val why = AgentCallCenter.dismiss(this@AgentCallActivity)
                sending = null
                problem = why
            }
        }

        Column(Modifier.fillMaxSize().background(c.bg).systemBarsPadding().imePadding()) {
            LazyColumn(Modifier.fillMaxWidth().weight(1f), contentPadding = PaddingValues(start = 24.dp, end = 24.dp, top = 24.dp, bottom = 16.dp)) {
                item("who") {
                    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                        Text(
                            AgentCalls.label(call), style = MaterialTheme.typography.labelLarge, color = tint,
                            modifier = Modifier.clip(PillShape).background(tint.copy(alpha = 0.14f)).padding(horizontal = 14.dp, vertical = 6.dp),
                        )
                        Spacer(Modifier.height(20.dp))
                        Avatar(tint, pulsing = a.ringing)
                        Spacer(Modifier.height(16.dp))
                        Text(call.agent.ifBlank { "An agent" }, style = MaterialTheme.typography.headlineMedium, color = c.text, textAlign = TextAlign.Center,
                            modifier = Modifier.semantics { heading() })
                        Text("on ${call.pcName.ifBlank { "your PC" }}", style = MaterialTheme.typography.bodyLarge, color = c.muted, textAlign = TextAlign.Center)
                        Spacer(Modifier.height(24.dp))
                    }
                }
                if (call.reason.isNotBlank()) item("reason") {
                    Row(Modifier.fillMaxWidth().padding(bottom = 16.dp).clip(CardShape).background(c.surface).padding(14.dp), verticalAlignment = Alignment.Top) {
                        Glyph(R.drawable.ic_alert, if (call.priority) c.danger else c.warn, 18.dp, Modifier.padding(top = 2.dp))
                        Spacer(Modifier.width(12.dp))
                        Text(call.reason, style = MaterialTheme.typography.bodyMedium, color = c.text)
                    }
                }
                item("title") {
                    // Orbit keeps titles short (the rest leads the body); an older PC may still send a long one: smaller then.
                    Text(call.title, style = if (call.title.length > 70) MaterialTheme.typography.titleMedium else MaterialTheme.typography.headlineSmall,
                        color = c.text, modifier = Modifier.padding(bottom = 12.dp).semantics { heading() })
                }
                markdownItems(blocks, emptyList()) { t ->
                    if (t is MdTarget.Url) runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(t.href))) }
                }
            }
            // The answers: always in reach; with many options or a large font they scroll by themselves.
            Column(
                Modifier.fillMaxWidth().heightIn(max = 400.dp).verticalScroll(rememberScrollState()).padding(start = 20.dp, end = 20.dp, top = 8.dp, bottom = 16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Countdown(call, a.since, now)
                problem?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.bad, modifier = Modifier.semantics { liveRegion = LiveRegionMode.Assertive }) }
                call.options.forEachIndexed { i, o ->
                    if (i == 0) PrimaryButton(o, { send(o) }, Modifier.fillMaxWidth(), enabled = sending == null, busy = sending == o)
                    else GhostButton(o, { send(o) }, Modifier.fillMaxWidth(), enabled = sending == null)
                }
                if (call.allowText || call.options.isEmpty()) NotesInput(
                    text, { text = it }, if (call.options.isEmpty()) "Your answer" else "Or write your own answer", R.drawable.ic_edit, single = false, action = ImeAction.Default,
                    trailing = { IconBtn(R.drawable.ic_send, "Send the answer", { send(text) }, tint = c.text, enabled = text.isNotBlank() && sending == null) },
                )
                if (a.ringing) GhostButton("Mute", { AgentCallCenter.silence(this@AgentCallActivity) }, Modifier.fillMaxWidth(), icon = R.drawable.ic_bell_off)
                GhostButton(if (sending == "") "Dismissing…" else "Dismiss", ::dismiss, Modifier.fillMaxWidth(), icon = R.drawable.ic_close, enabled = sending == null, danger = true)
            }
        }
    }

    @Composable
    private fun Countdown(call: AgentCallBody, since: Instant, now: Instant) {
        val c = Orbit.colors
        val until = call.expiresAt ?: return
        val left = AgentMsgs.countdown(until, now) ?: return
        val all = Duration.between(since, until).toMillis().coerceAtLeast(1)
        val share = (Duration.between(now, until).toMillis().toFloat() / all).coerceIn(0f, 1f)
        Column(Modifier.fillMaxWidth().semantics(mergeDescendants = true) { contentDescription = "Time to answer: $left" }, horizontalAlignment = Alignment.CenterHorizontally) {
            Text(left, style = MaterialTheme.typography.labelLarge.merge(Tabular), color = if (share < 0.15f) c.bad else c.muted)
            Spacer(Modifier.height(6.dp))
            LinearProgressIndicator({ share }, Modifier.fillMaxWidth().height(3.dp), color = if (share < 0.15f) c.bad else c.muted, trackColor = c.line,
                strokeCap = StrokeCap.Round, gapSize = 0.dp, drawStopIndicator = {})
        }
    }

    /** The caller: a glyph in a circle, with a slow ring breathing around it while the call rings (not with reduced motion). */
    @Composable
    private fun Avatar(tint: androidx.compose.ui.graphics.Color, pulsing: Boolean) {
        val c = Orbit.colors
        Box(Modifier.size(132.dp), contentAlignment = Alignment.Center) {
            if (pulsing && !Orbit.reducedMotion) {
                val t = rememberInfiniteTransition(label = "call")
                val p by t.animateFloat(0f, 1f, infiniteRepeatable(tween(1600), RepeatMode.Restart), label = "pulse")
                Box(Modifier.size(96.dp).graphicsLayer { scaleX = 1f + p * 0.38f; scaleY = 1f + p * 0.38f; alpha = (1f - p) * 0.45f }.clip(CircleShape).background(tint))
            }
            Box(Modifier.size(96.dp).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) { Glyph(R.drawable.ic_sparkles, tint, 40.dp) }
        }
    }
}
