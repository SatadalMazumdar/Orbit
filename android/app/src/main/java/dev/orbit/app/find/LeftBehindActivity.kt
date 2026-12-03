// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.find

import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import dev.orbit.app.R
import dev.orbit.app.ui.Glyph
import dev.orbit.app.ui.GhostButton
import dev.orbit.app.ui.Orbit
import dev.orbit.app.ui.OrbitTheme
import dev.orbit.app.ui.PrimaryButton
import dev.orbit.shared.LeftBehindAlerts

/**
 * PROTOCOL 32: the full-screen left-behind alert (over the lock screen, screen on). "It's with me / I know where"
 * and "Snooze all 1 h" answer it on every device; it closes by itself once the alert is answered anywhere.
 */
class LeftBehindActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.decorView.filterTouchesWhenObscured = true
        if (Build.VERSION.SDK_INT >= 27) { setShowWhenLocked(true); setTurnScreenOn(true) }
        else @Suppress("DEPRECATION") window.addFlags(WindowManager.LayoutParams.FLAG_SHOW_WHEN_LOCKED or WindowManager.LayoutParams.FLAG_TURN_SCREEN_ON)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        setContent {
            OrbitTheme {
                val c = Orbit.colors
                val open by LeftBehindAlert.open(this).collectAsState()
                val list = open.orEmpty()
                LaunchedEffect(list.isEmpty()) { if (list.isEmpty()) finish() }
                val a = list.firstOrNull() ?: return@OrbitTheme
                Column(
                    Modifier.fillMaxSize().background(c.bg).padding(28.dp),
                    horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
                ) {
                    Box(Modifier.size(112.dp).clip(CircleShape).background(c.danger.copy(alpha = 0.16f)), contentAlignment = Alignment.Center) {
                        Glyph(if (a.kind == LeftBehindAlerts.KIND_PHONE) R.drawable.ic_phone else R.drawable.ic_headphones, c.danger, 52.dp)
                    }
                    Spacer(Modifier.height(24.dp))
                    Text("${a.item} left behind", style = MaterialTheme.typography.headlineMedium, color = c.text, textAlign = TextAlign.Center)
                    Spacer(Modifier.height(10.dp))
                    Text(LeftBehindAlert.text(a), style = MaterialTheme.typography.bodyLarge, color = c.muted, textAlign = TextAlign.Center)
                    if (list.size > 1) Text("and ${list.size - 1} more", style = MaterialTheme.typography.bodyMedium, color = c.muted)
                    Spacer(Modifier.height(32.dp))
                    PrimaryButton("It's with me / I know where", { LeftBehindAlert.dismiss(this@LeftBehindActivity, a.id) },
                        Modifier.fillMaxWidth(), icon = R.drawable.ic_check)
                    Spacer(Modifier.height(12.dp))
                    val test = a.id.startsWith(LeftBehindAlerts.TEST_PREFIX)
                    GhostButton(if (test) "Close test" else "Snooze all 1 h", { LeftBehindAlert.snoozeAll(this@LeftBehindActivity) }, Modifier.fillMaxWidth(), icon = R.drawable.ic_sleep)
                    if (a.lat != null && a.lon != null) {
                        Spacer(Modifier.height(12.dp))
                        GhostButton("Map", {
                            LeftBehindAlert.silence(this@LeftBehindActivity)
                            runCatching { startActivity(Intent(Intent.ACTION_VIEW, "geo:${a.lat},${a.lon}?q=${a.lat},${a.lon}".toUri())) }
                        }, Modifier.fillMaxWidth(), icon = R.drawable.ic_map_pin)
                    }
                    Spacer(Modifier.height(16.dp))
                    Text(if (test) "A test: shown on this phone only." else "Answering here stops it on every device.", style = MaterialTheme.typography.bodySmall, color = c.faint)
                }
            }
        }
    }
}
