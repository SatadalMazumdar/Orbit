// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import android.content.Context
import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.orbit.app.R
import dev.orbit.app.data.OrbitState
import dev.orbit.app.data.SettingsData
import dev.orbit.app.phonelink.PairOfferListener
import dev.orbit.app.sync.NetworkCollector
import dev.orbit.shared.ApiResult
import dev.orbit.shared.Kinds
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.cos
import kotlin.math.roundToInt
import kotlin.math.sin

/**
 * First run (REDESIGN 4.2, ONBOARDING 4): welcome (animated rings) → permissions checklist → Tailscale → pair (scan the
 * QR, or take a PC's offer over Tailscale) → connection test → done, which offers the Permissions screen
 * ([onPermissions]: everything at once) and the tour (ending in Quick start).
 */
@Composable
fun OnboardingScreen(
    vm: MainViewModel, state: OrbitState, settings: SettingsData, onScan: () -> Unit, onCode: () -> Unit, onPermissions: () -> Unit,
    onDone: () -> Unit,
) {
    val c = Orbit.colors
    val paired = settings.agents
    var step by rememberSaveable { mutableIntStateOf(WELCOME) }
    var tour by rememberSaveable { mutableStateOf(false) }
    // The first PC paired (or one more): on to the connection test by itself.
    LaunchedEffect(paired.size) { if (step == PAIR && paired.isNotEmpty()) step = TEST }
    // Skipping pairing skips the test too, both ways.
    val back = { step = if (step == DONE && paired.isEmpty()) PAIR else step - 1 }
    BackHandler(step > WELCOME, back)
    val reduced = Orbit.reducedMotion

    Column(Modifier.fillMaxSize().background(c.bg).statusBarsPadding().navigationBarsPadding().padding(horizontal = 24.dp)) {
        Row(Modifier.fillMaxWidth().padding(top = 16.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            repeat(STEPS) { i -> Box(Modifier.weight(1f).height(4.dp).clip(PillShape).background(if (i <= step) c.text else c.line)) }
        }
        AnimatedContent(
            step, Modifier.weight(1f),
            transitionSpec = {
                if (reduced) fadeIn(tween(120)) togetherWith fadeOut(tween(120))
                else {
                    val dir = if (targetState > initialState) 1 else -1
                    (slideInHorizontally(OrbitSprings.smooth()) { it / 3 * dir } + fadeIn()) togetherWith (slideOutHorizontally(tween(180)) { -it / 3 * dir } + fadeOut())
                }
            },
            label = "onboarding",
        ) { s ->
            when (s) {
                WELCOME -> Centered {
                    OrbitingRings()
                    Spacer(Modifier.height(32.dp))
                    Title("Orbit")
                    Body("Your PCs, phones and earbuds in one place. Glance, tap, done.")
                }
                PERMS -> PermissionsStep(vm)
                TAILSCALE -> TailscaleStep()
                PAIR -> PairStep(vm, settings, onScan, onCode)
                TEST -> TestStep(vm, settings)
                else -> Centered {
                    Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                        val pcs = paired.mapNotNull { state.device(it.id) }.take(3)
                        if (pcs.isEmpty()) OrbitRing(RingModel(1f, true, RingTone.Live, true, false), R.drawable.ic_check, 96.dp, signal = RingSignal(RingPulse.Wake, 1))
                        pcs.forEach { d -> OrbitRing(d, 88.dp, signal = RingSignal(RingPulse.Wake, 1)) }
                    }
                    Spacer(Modifier.height(32.dp))
                    Title(if (paired.isEmpty()) "You can pair later" else "You're set")
                    Body(
                        if (paired.isEmpty()) "Home shows how to pair a PC whenever you're ready."
                        else "Paired with ${paired.joinToString(", ") { it.name }}. Long-press a device for its actions, pull down to search."
                    )
                    Spacer(Modifier.height(24.dp))
                    GhostButton("Set up permissions", onPermissions, icon = R.drawable.ic_key)
                    Spacer(Modifier.height(8.dp))
                    GhostButton("What Orbit can do", { tour = true }, icon = R.drawable.tour_sparkles)
                }
            }
        }
        Row(Modifier.fillMaxWidth().padding(vertical = 16.dp), verticalAlignment = Alignment.CenterVertically) {
            when (step) {
                WELCOME -> { Spacer(Modifier.weight(1f)); PrimaryButton("Get started", { step = PERMS }) }
                PAIR -> {
                    TextBtn("Back", back, c.muted)
                    Spacer(Modifier.weight(1f))
                    TextBtn(if (paired.isEmpty()) "Skip for now" else "Next", { step = if (paired.isEmpty()) DONE else TEST }, c.text)
                }
                DONE -> {
                    TextBtn("Pair another PC", { step = PAIR }, c.muted)
                    Spacer(Modifier.weight(1f))
                    PrimaryButton("Open Orbit", onDone)
                }
                else -> {
                    TextBtn("Back", back, c.muted)
                    Spacer(Modifier.weight(1f))
                    PrimaryButton("Next", { step += 1 })
                }
            }
        }
    }
    if (tour) TourDialog({ tour = false }, onPermissions = { tour = false; onPermissions() })
}

private const val WELCOME = 0
private const val PERMS = 1
private const val TAILSCALE = 2
private const val PAIR = 3
private const val TEST = 4
private const val DONE = 5
private const val STEPS = 6

/** Permissions Orbit needs to be useful at all; every other row is marked optional (ONBOARDING 4.2). */
private val CORE_PERMS = listOf("notifications", "battery")

@Composable
private fun Centered(content: @Composable ColumnScope.() -> Unit) =
    Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center, content = content)

/** A slide taller than the screen (lists): scrolls, starts at the top. */
@Composable
private fun Scrolling(content: @Composable ColumnScope.() -> Unit) =
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(top = 24.dp),
        horizontalAlignment = Alignment.CenterHorizontally, content = content,
    )

/**
 * ONBOARDING 4.2: one row per permission of the Permissions screen ([permissionEntries], asked through the same
 * [PermAsker]), core ones first, the rest marked optional; states re-read on resume.
 */
@Composable
private fun PermissionsStep(vm: MainViewModel) {
    val context = LocalContext.current
    val asker = rememberPermAsker()
    var tick by remember { mutableIntStateOf(0) }
    val resume = rememberResumeTick()
    val entries = remember(tick, resume) { permissionEntries(context) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        asker.noteResults()
        tick++
        permissionsChanged(context, vm)
    }
    val (core, optional) = entries.partition { it.id in CORE_PERMS }
    val grant: (PermEntry) -> Unit = { e -> asker.grant(e) { launcher.launch(it) } }
    Scrolling {
        Title("Permissions")
        Body("Allow what you'll use. You can change any of it later in Settings → Permissions.")
        Spacer(Modifier.height(16.dp))
        Column(Modifier.fillMaxWidth()) {
            PermRows(core, entries, optional = false, grant)
            if (optional.isNotEmpty()) {
                SectionLabel("Optional")
                PermRows(optional, entries, optional = true, grant)
            }
        }
    }
}

@Composable
private fun PermRows(list: List<PermEntry>, all: List<PermEntry>, optional: Boolean, grant: (PermEntry) -> Unit) {
    val c = Orbit.colors
    Panel {
        list.forEachIndexed { i, e ->
            if (i > 0) Divider()
            val first = e.after?.let { a -> all.firstOrNull { it.id == a } }?.takeIf { !it.granted && !e.granted }
            SettingRow(e.title, if (first != null) "Allow ${first.title} first" else e.why, icon = e.icon) {
                when {
                    e.granted -> Tag("Allowed", c.live)
                    first != null -> Tag("Off", c.muted)
                    else -> Row(verticalAlignment = Alignment.CenterVertically) {
                        if (optional) Tag("Optional")
                        TextBtn("Allow", { grant(e) })
                    }
                }
            }
        }
    }
}

/** ONBOARDING 4.3: Tailscale installed, VPN up with a 100.64/10 address, this phone's address; Get / Open Tailscale. */
@Composable
private fun TailscaleStep() {
    val c = Orbit.colors
    val context = LocalContext.current
    val resume = rememberResumeTick()
    var poll by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) { while (true) { delay(2_000); poll++ } } // the VPN may come up while this shows
    val installed = remember(resume, poll) { isInstalled(context, TAILSCALE_PKG) }
    val ip = remember(resume, poll) { NetworkCollector.tailscaleIp(context) }
    Scrolling {
        Box(Modifier.size(96.dp).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) {
            Glyph(R.drawable.ic_globe, c.text, 40.dp)
        }
        Spacer(Modifier.height(24.dp))
        Title("Tailscale")
        Body("Orbit reaches your PCs through Tailscale, at home and away. Sign in with the same account on this phone and your PC.")
        Spacer(Modifier.height(16.dp))
        Panel(Modifier.fillMaxWidth()) {
            SettingRow("Tailscale app", if (installed) "Installed" else "Not installed", icon = R.drawable.ic_globe,
                subtitleColor = if (installed) c.muted else c.warn) { Tag(if (installed) "OK" else "Missing", if (installed) c.live else c.warn) }
            Divider()
            SettingRow("VPN connected", if (ip != null) "Connected to your tailnet" else "Off · turn it on in the Tailscale app", icon = R.drawable.ic_key,
                subtitleColor = if (ip != null) c.muted else c.warn) { Tag(if (ip != null) "OK" else "Off", if (ip != null) c.live else c.warn) }
            Divider()
            SettingRow("This phone's address", ip ?: "None yet", icon = R.drawable.ic_phone, subtitleColor = if (ip != null) c.text else c.muted)
        }
        Spacer(Modifier.height(16.dp))
        when {
            !installed -> PrimaryButton("Get Tailscale", { getTailscale(context) }, Modifier.fillMaxWidth())
            ip == null -> PrimaryButton("Open Tailscale", { openTailscale(context) }, Modifier.fillMaxWidth())
            else -> GhostButton("Open Tailscale", { openTailscale(context) }, Modifier.fillMaxWidth())
        }
        if (ip == null) {
            Spacer(Modifier.height(8.dp))
            Text(
                "No Tailscale? Orbit also pairs over your home Wi-Fi when the PC's code allows it.",
                style = MaterialTheme.typography.bodySmall, color = c.muted, textAlign = TextAlign.Center,
            )
        }
    }
}

/**
 * ONBOARDING 4.4: Scan QR (as before) and, while Tailscale is up, "Waiting for your PC…" — the pair-offer listener
 * runs while this slide shows and an offer is asked right here.
 */
@Composable
private fun PairStep(vm: MainViewModel, settings: SettingsData, onScan: () -> Unit, onCode: () -> Unit) {
    val c = Orbit.colors
    val context = LocalContext.current
    HoldPairOffers(PairOfferListener.HOLD_ONBOARDING)
    val listener = remember { PairOfferListener.get(context) }
    val address by listener.address.collectAsStateWithLifecycle()
    val offer by listener.offer.collectAsStateWithLifecycle()
    Scrolling {
        Box(Modifier.size(96.dp).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) {
            Glyph(R.drawable.ic_qr, c.text, 40.dp)
        }
        Spacer(Modifier.height(24.dp))
        Title("Pair your PC")
        Body("On your PC open Orbit → Pair a device and scan its code. Each PC is paired separately and only trusts this phone after you pair it.")
        Spacer(Modifier.height(16.dp))
        offer?.let { o ->
            PairOfferInline(o, onPair = { listener.answer(o.id, pair = true)?.let(vm::pairOffer) }, onIgnore = { listener.answer(o.id, pair = false) })
            Spacer(Modifier.height(16.dp))
        }
        PrimaryButton("Scan QR", onScan, Modifier.fillMaxWidth(), icon = R.drawable.ic_qr)
        Spacer(Modifier.height(8.dp))
        GhostButton("Enter address and code", onCode, Modifier.fillMaxWidth())
        Spacer(Modifier.height(16.dp))
        val a = address
        if (a == null) {
            Text(
                "Turn on Tailscale and your PC can send the pairing to this phone instead.",
                style = MaterialTheme.typography.bodySmall, color = c.muted, textAlign = TextAlign.Center,
            )
        } else if (offer == null) WaitingForPc(settings.phoneName, a)
    }
}

/** One PC's connection test: [ms] and [via] when it answered, else [error]. */
private class TestResult(val ms: Int? = null, val via: String? = null, val error: String? = null)

/** ONBOARDING 4.5: every paired PC reached over the transport in use, with the time of an authenticated ping. */
@Composable
private fun TestStep(vm: MainViewModel, settings: SettingsData) {
    val c = Orbit.colors
    val paired = settings.agents
    var run by remember { mutableIntStateOf(0) }
    var results by remember { mutableStateOf(mapOf<String, TestResult>()) }
    val ids = paired.map { it.id }
    LaunchedEffect(run, ids) {
        results = emptyMap()
        coroutineScope {
            ids.forEach { id ->
                launch {
                    // The first request may pick a transport and connect; the second is the time that counts.
                    var r = vm.repo.callAgentById(id, 6_000) { ping(authed = true) }
                    if (r is ApiResult.Ok) r = vm.repo.callAgentById(id, 6_000) { ping(authed = true) }
                    val res = when (r) {
                        is ApiResult.Ok -> TestResult(ms = r.latencyMs, via = vm.repo.transport(id)?.label)
                        is ApiResult.Err -> TestResult(error = r.message)
                    }
                    results = results + (id to res)
                }
            }
        }
    }
    Scrolling {
        Box(Modifier.size(96.dp).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) {
            Glyph(R.drawable.ic_pc, c.text, 40.dp)
        }
        Spacer(Modifier.height(24.dp))
        Title("Connection test")
        Body(if (paired.isEmpty()) "No PC paired yet." else "How this phone reaches your PC" + (if (paired.size > 1) "s" else "") + " right now.")
        Spacer(Modifier.height(16.dp))
        if (paired.isNotEmpty()) {
            Panel(Modifier.fillMaxWidth()) {
                paired.forEachIndexed { i, a ->
                    if (i > 0) Divider()
                    val r = results[a.id]
                    SettingRow(
                        a.name,
                        when {
                            r == null -> "Testing…"
                            r.ms != null -> "${r.ms} ms" + (r.via?.let { " · $it" } ?: "")
                            else -> "Couldn't reach · ${r.error}"
                        },
                        icon = R.drawable.ic_pc,
                        subtitleColor = when { r == null -> c.muted; r.ms != null -> c.text; else -> c.warn },
                    ) {
                        when {
                            r?.ms != null -> Tag("OK", c.live)
                            r != null -> Tag("Failed", c.warn)
                        }
                    }
                }
            }
            Spacer(Modifier.height(16.dp))
            GhostButton("Test again", { run++ }, Modifier.fillMaxWidth(), enabled = results.size >= paired.size)
        }
    }
}

private fun isInstalled(context: Context, pkg: String): Boolean =
    @Suppress("DEPRECATION")
    runCatching { context.packageManager.getPackageInfo(pkg, 0); true }.getOrDefault(false)

/** Play Store page of Tailscale, else its web page. */
private fun getTailscale(context: Context) {
    fun open(uri: String) = runCatching {
        context.startActivity(Intent(Intent.ACTION_VIEW, uri.toUri()).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }.isSuccess
    if (!open("market://details?id=$TAILSCALE_PKG")) open("https://play.google.com/store/apps/details?id=$TAILSCALE_PKG")
}

@Composable
private fun Title(text: String) = Text(
    text, style = MaterialTheme.typography.headlineLarge, color = Orbit.colors.text, textAlign = TextAlign.Center,
    modifier = Modifier.semantics { heading() },
)

@Composable
private fun Body(text: String) {
    Spacer(Modifier.height(8.dp))
    Text(text, style = MaterialTheme.typography.bodyLarge, color = Orbit.colors.muted, textAlign = TextAlign.Center)
}

/** Three device rings slowly orbiting a center logo (static with reduced motion). */
@Composable
private fun OrbitingRings() {
    val reduced = Orbit.reducedMotion
    val angle = if (reduced) 30f else rememberInfiniteTransition(label = "welcome")
        .animateFloat(0f, 360f, infiniteRepeatable(tween(24_000, easing = LinearEasing), RepeatMode.Restart), label = "a").value
    val radius = 92f
    val rings = listOf(
        Triple(Kinds.PC, RingModel(1f, true, RingTone.Live, true, false), 0f),
        Triple(Kinds.LAPTOP, RingModel(0.64f, false, RingTone.Live, true, true), 120f),
        Triple(Kinds.PHONE, RingModel(0.22f, false, RingTone.Warn, true, false), 240f),
    )
    Box(Modifier.size(260.dp), contentAlignment = Alignment.Center) {
        LogoTile(64.dp)
        rings.forEach { (kind, m, base) ->
            val a = Math.toRadians((angle + base).toDouble())
            OrbitRing(m, Kinds.icon(kind), 64.dp, Modifier.offset { IntOffset((radius * cos(a) * density).roundToInt(), (radius * sin(a) * density).roundToInt()) })
        }
    }
}
