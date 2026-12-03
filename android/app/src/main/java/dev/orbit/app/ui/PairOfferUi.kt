// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import dev.orbit.app.R
import dev.orbit.app.phonelink.PairOfferListener
import dev.orbit.shared.PairOffer

// ONBOARDING 3: the "Pair with DESK?" question for a PC's pair offer — a dialog anywhere in Orbit, inline on
// onboarding's pair slide — and the "Waiting for your PC…" panel shown while the listener runs.

private fun offerText(o: PairOffer) =
    "${o.name} (${o.from}) on your tailnet asks to pair with this phone. Only pair if you just chose Send to my phone " +
        "in Orbit on that PC. ${o.name} will be able to send this phone messages, files and requests."

@Composable
fun PairOfferDialog(o: PairOffer, onPair: () -> Unit, onIgnore: () -> Unit) =
    ConfirmDialog("Pair with ${o.name}?", "Pair", onConfirm = onPair, onDismiss = onIgnore, text = offerText(o), danger = false, dismiss = "Ignore", secure = true)

@Composable
fun PairOfferInline(o: PairOffer, onPair: () -> Unit, onIgnore: () -> Unit, modifier: Modifier = Modifier) {
    Panel(modifier.fillMaxWidth()) {
        SettingRow("Pair with ${o.name}?", offerText(o), icon = R.drawable.ic_pc)
        Row(Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            PrimaryButton("Pair", onPair, Modifier.weight(1f))
            GhostButton("Ignore", onIgnore, Modifier.weight(1f))
        }
    }
}

/** Keeps the pair-offer listener running while this is composed ([key]: [PairOfferListener.HOLD_ONBOARDING] / HOLD_ADD). */
@Composable
fun HoldPairOffers(key: String) {
    val context = LocalContext.current
    val l = remember { PairOfferListener.get(context) }
    DisposableEffect(key) {
        l.hold(key)
        onDispose { l.release(key) }
    }
}

/** "Waiting for your PC… In Orbit on your PC choose Send to my phone", with this phone's name and address. */
@Composable
fun WaitingForPc(phoneName: String, address: String, modifier: Modifier = Modifier) {
    val c = Orbit.colors
    Panel(modifier.fillMaxWidth()) {
        SettingRow("Waiting for your PC…", "In Orbit on your PC choose Send to my phone", icon = R.drawable.ic_radar)
        Column(Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp)) {
            Text("$phoneName · $address", style = MaterialTheme.typography.bodyMedium, color = c.text)
        }
    }
}
