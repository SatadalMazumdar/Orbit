// SPDX-License-Identifier: GPL-3.0-or-later
@file:OptIn(ExperimentalSharedTransitionApi::class)

package dev.orbit.app.ui

import android.Manifest
import android.annotation.SuppressLint
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.viewModels
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterExitState
import androidx.compose.animation.ExperimentalSharedTransitionApi
import androidx.compose.animation.SharedTransitionLayout
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import dev.orbit.app.lock.AppLock
import dev.orbit.app.media.PhoneMedia
import dev.orbit.app.phonelink.PairOfferListener
import dev.orbit.app.service.OrbitService
import dev.orbit.app.sync.BluetoothCollector
import dev.orbit.app.tel.TelConsent
import dev.orbit.shared.Actions
import dev.orbit.shared.Command
import dev.orbit.shared.Device
import dev.orbit.shared.MediaControl
import dev.orbit.shared.Quick
import dev.orbit.shared.QuickAction
import dev.orbit.shared.Releases
import dev.orbit.shared.Scene
import dev.orbit.shared.Suggestion
import kotlinx.coroutines.launch

/** FragmentActivity (a ComponentActivity) so BiometricPrompt can attach for "Lock Orbit". */
class MainActivity : FragmentActivity() {
    private val vm: MainViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        if (savedInstanceState == null) handle(intent)
        OrbitService.ensureRunning(this) // PROTOCOL 11: started on app launch (when "Run in background" is on)
        lifecycleScope.launch { repeatOnLifecycle(Lifecycle.State.STARTED) { vm.repo.refreshLoop() } }
        setContent { OrbitTheme { LockGate { OrbitRoot(vm) } } }
    }

    /** V3-API 1: the live event stream runs while Orbit is visible. */
    override fun onStart() {
        super.onStart()
        vm.repo.startLive()
    }

    override fun onStop() {
        vm.repo.stopLive()
        super.onStop()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handle(intent)
    }

    /** orbit://pair links, widget / notification taps (EXTRA_DEVICE). */
    private fun handle(i: Intent?) {
        if (i == null) return
        val data = i.data
        if (i.action == Intent.ACTION_VIEW && data?.scheme == "orbit") vm.pair(data.toString(), external = true)
        // ONBOARDING 3: Pair on the offer notification. Only the offer showing right now counts (this activity is exported).
        // One tap in the notification shade must not pair a PC: it opens the name + address confirmation, like a
        // scanned code. Any tailnet node can send an offer and call itself by the name of the user's own PC.
        i.getStringExtra(EXTRA_PAIR_OFFER)?.let { uri ->
            val l = PairOfferListener.get(this)
            l.pending(uri)?.let { o -> l.answer(o.id, pair = true)?.let { vm.pair(it.uri) } }
            i.removeExtra(EXTRA_PAIR_OFFER)
        }
        i.getStringExtra(EXTRA_DEVICE)?.let { vm.openDevice.value = it }
        // docs/NOTES.md 6: an agent's alert (or a missed call) was tapped.
        i.getStringExtra(EXTRA_AGENT)?.let { key ->
            vm.openDevice.value = ROUTE_AGENT + key
            i.removeExtra(EXTRA_AGENT)
        }
        if (i.getStringExtra(EXTRA_TAB) == "Settings") vm.openDevice.value = ROUTE_SETTINGS
    }

    companion object {
        const val EXTRA_DEVICE = "deviceId"
        /** The offered `orbit://pair?...` URI of the notification's Pair button (ONBOARDING 3). */
        const val EXTRA_PAIR_OFFER = "pairOffer"
        /** v2 "open on this tab"; only "Settings" still means something. */
        const val EXTRA_TAB = "tab"
        internal const val ROUTE_SETTINGS = "\u0000settings"
        /** The agent inbox, on message `pcId/msgId` when one follows ("" = the list). */
        const val EXTRA_AGENT = "agentMsg"
        internal const val ROUTE_AGENT = "\u0000agent:"
    }
}

@SuppressLint("InlinedApi") // only requested on 31+
private const val BT = Manifest.permission.BLUETOOTH_CONNECT

@SuppressLint("InlinedApi") // only requested on 33+
private const val NOTIF = Manifest.permission.POST_NOTIFICATIONS

private const val HOME = "home"
private const val SETTINGS = "settings"
private const val PERMISSIONS = "permissions"
private const val DEVICE = "device:"
private const val AGENTS = "agents:" // the agent inbox (AgentScreen); + `pcId/msgId` to open one message
private const val NOTE = "note:" // Notes on one note (a report opened from the agent inbox)
private const val NOTES = "notes:" // Orbit Notes (NotesScreen); + the PC it was opened from, or nothing from Home

@Composable
private fun OrbitRoot(vm: MainViewModel) {
    val context = LocalContext.current
    val activity = LocalActivity.current
    val c = Orbit.colors
    val reduced = Orbit.reducedMotion
    val haptics = rememberHaptics()
    val state by vm.state.collectAsStateWithLifecycle()
    val settings by vm.settings.collectAsStateWithLifecycle()
    val toast by vm.toast.collectAsStateWithLifecycle()
    val busy by vm.busy.collectAsStateWithLifecycle()
    val feedback by vm.feedback.collectAsStateWithLifecycle()
    val signals by vm.signals.collectAsStateWithLifecycle()
    val undo by vm.undo.collectAsStateWithLifecycle()
    val retrying by vm.refreshing.collectAsStateWithLifecycle()
    val openRequest by vm.openDevice.collectAsStateWithLifecycle()
    val calls by vm.calls.collectAsStateWithLifecycle()
    val consentList by vm.consents.collectAsStateWithLifecycle()
    val ringing by vm.ringing.collectAsStateWithLifecycle()
    val contacts by vm.contacts.collectAsStateWithLifecycle()
    val labsScreen by vm.labsScreen.collectAsStateWithLifecycle()

    var route by rememberSaveable { mutableStateOf(HOME) }
    var paletteOpen by rememberSaveable { mutableStateOf(false) }
    var addMode by rememberSaveable { mutableStateOf<AddMode?>(null) }
    var pickShortcut by rememberSaveable { mutableStateOf(false) }
    var settingsFocus by rememberSaveable { mutableStateOf<String?>(null) }
    var renaming by rememberSaveable { mutableStateOf<String?>(null) }
    // Permissions (route) opened from Settings goes back there; from anywhere else, Home.
    var permsFromSettings by rememberSaveable { mutableStateOf(false) }
    // Permissions over onboarding (a dialog: onboarding isn't part of the navigation).
    var onboardingPerms by rememberSaveable { mutableStateOf(false) }
    // The guide opened by itself after an update: the last version seen before it ("" = never recorded).
    var guideSince by rememberSaveable { mutableStateOf<String?>(null) }
    var removing by rememberSaveable { mutableStateOf<String?>(null) }
    val radial = remember { RadialState() }
    // Home's pager (HomePager): here, outside the screen transition, so Back from a device screen returns to the page
    // the user left; a new start opens on the glance page.
    val homePager = rememberPagerState(initialPage = HomePages.GLANCE) { HomePages.COUNT }

    LaunchedEffect(openRequest) {
        val id = openRequest ?: return@LaunchedEffect
        route = when {
            id == MainActivity.ROUTE_SETTINGS -> SETTINGS
            id.startsWith(MainActivity.ROUTE_AGENT) -> AGENTS + id.removePrefix(MainActivity.ROUTE_AGENT)
            else -> DEVICE + id
        }
        paletteOpen = false; addMode = null
        vm.openDevice.value = null
    }
    // Agent messages (docs/NOTES.md 6): the unread badge is brought up to date whenever Orbit comes to the front.
    androidx.lifecycle.compose.LifecycleEventEffect(androidx.lifecycle.Lifecycle.Event.ON_RESUME) {
        dev.orbit.app.agent.AgentInbox.get(context).requestRefresh()
    }
    LaunchedEffect(Unit) {
        vm.haptic.collect { if (it == HapticKind.Confirm) haptics.confirm() else haptics.reject() }
    }

    // Bluetooth (Android 12+): ask once on first launch, then a one-line card while denied. Notifications after it.
    val prefs = remember { UiPrefs.get(context) }
    var btGranted by remember { mutableStateOf(BluetoothCollector.hasPermission(context)) }
    var btAsked by remember { mutableStateOf(prefs.flag("bt_asked")) }
    var btCardDismissed by rememberSaveable { mutableStateOf(false) }
    val notifLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }
    val askNotificationsOnce: () -> Unit = {
        if (Build.VERSION.SDK_INT >= 33 && !prefs.flag("notif_asked") &&
            ContextCompat.checkSelfPermission(context, NOTIF) != PackageManager.PERMISSION_GRANTED) {
            prefs.setFlag("notif_asked")
            notifLauncher.launch(NOTIF)
        }
    }
    val btLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        btGranted = ok
        if (ok) vm.refresh()
        askNotificationsOnce()
    }
    val requestBt: () -> Unit = {
        if (btAsked && activity != null && !ActivityCompat.shouldShowRequestPermissionRationale(activity, BT)) openAppSettings(context)
        else {
            prefs.setFlag("bt_asked")
            btAsked = true
            btLauncher.launch(BT)
        }
    }
    val s0 = settings
    LaunchedEffect(s0?.onboardingDone) {
        if (s0?.onboardingDone != true) return@LaunchedEffect
        if (Build.VERSION.SDK_INT >= 31 && !btGranted && !btAsked) requestBt() else askNotificationsOnce()
    }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { btGranted = BluetoothCollector.hasPermission(context) }
    val btBanner: (@Composable () -> Unit)? = when {
        Build.VERSION.SDK_INT >= 31 && !btGranted && !btCardDismissed && btAsked -> {
            { NoticeCard("Allow Nearby devices to show earbud and watch battery.", "Allow", requestBt, { btCardDismissed = true }) }
        }
        else -> null
    }

    // Wi-Fi name needs location (its prominent disclosure first).
    val disclose = rememberDisclosureGate()
    val locLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { res ->
        if (res.values.any { it }) vm.setShowSsid(true) else vm.toast("Allow location for Orbit to show the Wi-Fi name", false)
    }
    val onShowSsid: (Boolean) -> Unit = { on ->
        when {
            !on -> vm.setShowSsid(false)
            hasLocation(context) -> vm.setShowSsid(true)
            else -> disclose.request(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION)) {
                if (it.isNotEmpty()) locLauncher.launch(it)
            }
        }
    }

    val scan: () -> Unit = { scanPairQr(activity ?: context, vm::pair) { vm.toast(it, false) } }
    val pins = remember(settings, state) { vm.pins(settings, state) }

    // "Lock Orbit → also for power actions & screen control" asks for biometrics first.
    val withAuth: (Boolean, String, () -> Unit) -> Unit = { needed, title, run ->
        val fa = activity as? FragmentActivity
        if (fa != null && needed) AppLock.authenticate(fa, title, "Confirm it's you") { ok -> if (ok) run() } else run()
    }
    val openScreen: (Device, Boolean) -> Unit = { d, touchpad -> context.startActivity(ScreenActivity.intent(context, d.id, touchpad)) }
    val run: (Device, String) -> Unit = { d, action ->
        withAuth(AppLock.needsActionAuth(context, settings, action), Actions.confirmText(action, d.name, d.customActions)) {
            if (Actions.isScreen(action)) openScreen(d, action == Actions.TOUCHPAD) else vm.act(d, action)
        }
    }
    val runQuick: (QuickAction, Int, Boolean) -> Unit = { q, delaySec, alsoToast ->
        when {
            q is QuickAction.SendClipboard -> vm.sendClipboard(context.getSystemService(ClipboardManager::class.java)?.primaryClip, alsoToast = alsoToast)
            q is QuickAction.OnDevice && Actions.isScreen(q.action) -> state.device(q.deviceId)?.let { run(it, q.action) }
            else -> {
                val name = Quick.describe(q, state.devices, state.scenes).name
                withAuth(AppLock.needsQuickAuth(context, settings, q, state.scenes), "$name?") { vm.runQuick(q, delaySec, alsoToast = alsoToast) }
            }
        }
    }
    val media = remember(vm) {
        MediaCallbacks(
            control = { d, a, pos -> vm.mediaControl(d, a, pos) },
            outputs = { d -> vm.audioOutputs(d) },
            setOutput = vm::setAudioOutput,
            phoneOutput = { d -> if (d.id == vm.state.value.selfId) PhoneMedia.openOutputSwitcher(context) else vm.mediaControl(d, MediaControl.OUTPUT_PICKER) },
        )
    }
    val onScene: (Scene) -> Unit = { scene -> withAuth(AppLock.needsSceneAuth(context, settings, scene), "Run ${scene.label}?") { vm.runScene(scene) } }
    val callNumber: (String, String) -> Unit = { name, number ->
        val from = callPhones(state).firstOrNull { it.id == settings?.lastCallFrom }
        if (from != null) vm.callVia(from.id, from.name, number, name) else callHere(context, number)
    }
    val onCommand: (Suggestion) -> Unit = { sg ->
        when (val cmd = sg.command) {
            is Command.Run -> runQuick(cmd.action, cmd.delaySec, true)
            is Command.Open -> route = DEVICE + cmd.deviceId
            is Command.Call -> callNumber(cmd.name, cmd.number)
            is Command.Text -> textHere(context, cmd.number)
            is Command.Setting -> when (cmd.id) {
                "pair" -> scan()
                "add" -> addMode = AddMode.Menu
                "quick" -> pickShortcut = true
                "permissions" -> { permsFromSettings = false; route = PERMISSIONS }
                else -> { route = SETTINGS; settingsFocus = cmd.id }
            }
        }
    }
    LaunchedEffect(paletteOpen) { if (paletteOpen && contacts == null && hasContacts(context)) vm.loadContacts() }

    // Navigation: Home ↔ Device / Settings. Deliberately plain (v3 "back quits / gets stuck" fix):
    //  - one source of truth ([route]); the transition just follows it, nothing else drives an animation;
    //  - Back is a plain BackHandler that is enabled exactly when there is a screen to go back from. Overlays (palette,
    //    radial menu, sheets, dialogs) register their own handlers later, so they win while shown, and a stale overlay
    //    flag can never make Back fall through and quit;
    //  - every navigation is a new [Page], so the screen being navigated TO is always the top layer. With plain route
    //    keys, a transition reversed mid-way (open, then a quick Back) kept the fading-out screen on top, and it
    //    swallowed every tap until its animation ended ("stuck").
    val pageIds = remember { intArrayOf(0) }
    val page = remember(route) { Page(route, pageIds[0]++) }
    LaunchedEffect(route) { radial.close() }
    BackHandler(enabled = route != HOME) { route = if (route == PERMISSIONS && permsFromSettings) SETTINGS else HOME }

    // After an update: the guide ("New in X" for every version not seen yet, the tour, Quick start) opens once by itself.
    // Never on a fresh install: onboarding records the running version, so only a later version is new.
    val pendingPairNow by vm.pendingPair.collectAsStateWithLifecycle()
    val pendingPhoneNow by vm.pendingPhone.collectAsStateWithLifecycle()
    val current = remember { appVersion(context) }
    val releases = remember { loadReleases(context) }
    LaunchedEffect(s0?.onboardingDone, pendingPairNow == null && pendingPhoneNow == null) {
        val st = s0 ?: return@LaunchedEffect
        if (!st.onboardingDone) { prefs.setSeenVersion(current); return@LaunchedEffect }
        val seen = prefs.seenVersion()
        val busy = pendingPairNow != null || pendingPhoneNow != null || guideSince != null
        if (Releases.shouldAutoShow(releases, current, seen, onboarded = true, busy = busy)) {
            guideSince = seen
            prefs.setSeenVersion(current) // once: also when the app is closed while it shows
        }
    }

    val s = settings
    if (s != null && !s.onboardingDone) {
        Box(Modifier.fillMaxSize().background(c.bg)) {
            OnboardingScreen(vm, state, s, onScan = scan, onCode = { addMode = AddMode.Address }, onPermissions = { onboardingPerms = true }) { vm.setOnboarding(true) }
            ToastHost(toast, Modifier.align(androidx.compose.ui.Alignment.BottomCenter))
        }
    } else SharedTransitionLayout(Modifier.fillMaxSize().background(c.bg)) {
        CompositionLocalProvider(LocalSharedScope provides this) {
            AnimatedContent(
                targetState = page,
                label = "nav",
                transitionSpec = {
                    when {
                        reduced -> fadeIn(tween(120)) togetherWith fadeOut(tween(120))
                        targetState.route == SETTINGS -> slideInHorizontally(OrbitSprings.smooth()) { it / 4 } + fadeIn() togetherWith fadeOut(tween(160))
                        initialState.route == SETTINGS -> fadeIn(tween(200)) togetherWith slideOutHorizontally(tween(220)) { it / 4 } + fadeOut(tween(180))
                        else -> fadeIn(tween(240)) togetherWith fadeOut(tween(200))
                    }
                },
                contentKey = { it },
            ) { shown ->
                val screen = shown.route
                CompositionLocalProvider(LocalScreenScope provides this) {
                    val device = screen.takeIf { it.startsWith(DEVICE) }?.removePrefix(DEVICE)?.let(state::device)
                    when {
                        device != null -> DeviceScreen(
                            device, state, s, signals[device.id], busy, labsScreen, toast, undo,
                            DeviceCallbacks(
                                back = { route = HOME },
                                run = run,
                                runIn = { d, a, sec -> withAuth(AppLock.needsActionAuth(context, settings, a), Actions.confirmText(a, d.name)) { vm.act(d, a, sec) } },
                                volume = { d, v -> vm.act(d, Actions.VOLUME_SET, value = v) },
                                open = { route = DEVICE + it.id },
                                media = media,
                                sendClipboard = { _ -> vm.sendClipboard(context.getSystemService(ClipboardManager::class.java)?.primaryClip) },
                                sendFiles = { d, uris -> vm.shareFiles(d.id, d.name, uris) },
                                sendText = { d, t -> vm.shareText(d.id, d.name, t) },
                                screen = { d, touchpad -> withAuth(AppLock.needsActionAuth(context, settings, Actions.SCREEN), "Control ${d.name}?") { openScreen(d, touchpad) } },
                                rename = if (vm.canRename(device)) { x -> renaming = x.id } else null,
                                hide = { route = HOME; vm.setHidden(it, true) },
                                remove = if (vm.isExtra(device)) { x -> removing = x.id } else null,
                                leftBehind = { id, on -> vm.setLeftBehind(id, on) },
                                withMe = vm::withMe,
                                undo = vm::undoNow,
                                pairedPhone = { d -> vm.phoneLink.isPaired(d.id) },
                                shot = { d -> withAuth(AppLock.needsActionAuth(context, settings, Actions.SCREEN), dev.orbit.app.quick.PcShotRunner.confirmText(d.name)) {
                                    dev.orbit.app.quick.PcShotRunner.grab(context, dev.orbit.shared.PcShots.Pc(d.id, d.name, d.online))
                                } },
                                unavailable = { vm.toast(it, false) },
                                notes = { route = NOTES + it.id },
                            ),
                        )
                        screen.startsWith(AGENTS) -> AgentScreen(
                            screen.removePrefix(AGENTS).ifEmpty { null }, onBack = { route = HOME }, onNote = { route = NOTE + it },
                        )
                        screen.startsWith(NOTE) -> NotesScreen(null, openNote = screen.removePrefix(NOTE)) { route = AGENTS }
                        screen.startsWith(NOTES) -> {
                            val id = screen.removePrefix(NOTES)
                            NotesScreen(id.ifEmpty { null }) { route = if (id.isEmpty()) HOME else DEVICE + id }
                        }
                        screen == SETTINGS && s != null -> SettingsScreen(
                            vm, state, s, onShowSsid, onBack = { route = HOME }, onScan = scan, onAdd = { addMode = AddMode.Menu },
                            onRunSetup = { route = HOME; vm.setOnboarding(false) },
                            onPermissions = { permsFromSettings = true; route = PERMISSIONS },
                            focus = settingsFocus, onFocused = { settingsFocus = null },
                        )
                        screen == PERMISSIONS -> PermissionsScreen(vm) { route = if (permsFromSettings) SETTINGS else HOME }
                        else -> HomePager(
                            HomeData(state, s, signals, busy, feedback, pins, calls, ringing, consentList.filter { !TelConsent.expired(it.at) }, toast, undo, retrying),
                            HomeCallbacks(
                                tiles = TileCallbacks(
                                    open = { route = DEVICE + it.id },
                                    run = run,
                                    radialOpen = { d, at -> radial.show(d, at, DeviceUi.radialActions(d)) { haptics.tick() } },
                                    radialDrag = radial::drag,
                                    radialRelease = { radial.device?.let { d -> radial.release()?.let { a -> if (a == RADIAL_OPEN) route = DEVICE + d.id else run(d, a) } } },
                                ),
                                shortcuts = ShortcutCallbacks(
                                    runQuick = { q -> runQuick(q, 0, false) }, runScene = onScene,
                                    remove = { vm.toggleQuick(it) }, move = vm::moveQuick, add = { pickShortcut = true }, toggleFocus = vm::toggleFocus,
                                ),
                                island = IslandCallbacks(
                                    act = vm::callAction,
                                    callBack = { ci -> ci.number?.let { n -> vm.callVia(ci.phoneId, ci.phoneName, n, ci.label) } },
                                    text = { ci -> ci.number?.let { textHere(context, it) } },
                                    stopRinging = vm::stopRinging,
                                    consent = { runCatching { context.startActivity(it.intent) } },
                                ),
                                media = media,
                                radialPick = { d, a -> haptics.confirm(); if (a == RADIAL_OPEN) route = DEVICE + d.id else run(d, a) },
                                palette = { paletteOpen = true },
                                settings = { route = SETTINGS },
                                scan = scan,
                                address = { addMode = AddMode.Address },
                                connections = { route = SETTINGS; settingsFocus = "connections" },
                                refresh = vm::retryConnection,
                                cancelPending = { d -> run(d, Actions.CANCEL) },
                                withMe = vm::withMe,
                                undo = vm::undoNow,
                                notes = { route = NOTES },
                                agents = { route = AGENTS },
                            ),
                            radial, btBanner, homePager,
                        )
                    }
                }
            }
        }
    }

    AnimatedVisibility(
        paletteOpen,
        enter = if (reduced) fadeIn(tween(120)) else fadeIn(tween(160)) + slideInVertically(OrbitSprings.smooth()) { -it / 6 },
        exit = if (reduced) fadeOut(tween(120)) else fadeOut(tween(140)) + slideOutVertically(tween(160)) { -it / 8 },
    ) {
        PaletteOverlay(
            state, settings, contacts?.contacts.orEmpty(), onRun = onCommand, onClose = { paletteOpen = false },
            active = transition.targetState == EnterExitState.Visible,
        )
    }
    guideSince?.let { since ->
        val news = remember(since) { Releases.unseen(releases, since, current) }
        GuideDialog(news, { guideSince = null }, onPermissions = {
            guideSince = null
            if (s?.onboardingDone == true) { permsFromSettings = false; route = PERMISSIONS } else onboardingPerms = true
        })
    }
    if (onboardingPerms) PermissionsDialog(vm) { onboardingPerms = false }
    addMode?.let { m -> AddSheet(vm, settings, m, toast, btGranted, requestBt, scan, onDismiss = { addMode = null }) }
    if (pickShortcut) ShortcutPicker(pins, state, toast, onAdd = { vm.toggleQuick(it) }, onDismiss = { pickShortcut = false })
    renaming?.let(state::device)?.let { d ->
        TextDialog(
            "Rename", "Name", d.name, "Save",
            onConfirm = { vm.rename(d, it); renaming = null }, onDismiss = { renaming = null },
            validate = { if (it.isBlank()) "Enter a name" else null },
        )
    }
    removing?.let(state::device)?.let { d ->
        ConfirmDialog("Remove ${d.name}?", "Remove", onConfirm = {
            removing = null; route = HOME; vm.removeExtraDevice(d)
        }, onDismiss = { removing = null })
    }
    val slowShare by vm.slowShare.collectAsStateWithLifecycle()
    slowShare?.let { sh ->
        ConfirmDialog(
            "Send over Bluetooth?", "Send", onConfirm = { vm.shareFiles(sh.to, sh.toName, sh.uris, confirmed = true) },
            onDismiss = vm::cancelSlowShare, text = sh.text, danger = false,
        )
    }
    // ONBOARDING 3: a PC's pair offer while Orbit is open (onboarding's pair slide asks inline instead).
    val offers = remember { PairOfferListener.get(context) }
    val offer by offers.offer.collectAsStateWithLifecycle()
    val offerInline by offers.inline.collectAsStateWithLifecycle()
    offer?.takeIf { !offerInline }?.let { o ->
        PairOfferDialog(o, onPair = { offers.answer(o.id, pair = true)?.let { addMode = null; vm.pairOffer(it) } }, onIgnore = { offers.answer(o.id, pair = false) })
    }
    // PHONE-LINK 2: a scanned phone code stops here until the user confirms.
    val pendingPhone by vm.pendingPhone.collectAsStateWithLifecycle()
    pendingPhone?.let { p ->
        ConfirmDialog(
            "Pair with ${p.name}?", "Pair", onConfirm = { vm.confirmPhonePair(p) }, onDismiss = vm::cancelPhonePair,
            text = "Only pair if this is your own phone and it shows “Pair a phone” right now. You'll control it from here, and " +
                "${p.name} can control this phone as far as you allow in Settings → Paired phones.\n\n" +
                "${p.address} · key " + p.pin.take(8).chunked(4).joinToString(" ") + "…" + p.pin.takeLast(4),
            danger = false, secure = true,
        )
    }
    // PROTOCOL 19.2: QR, deep link and manual pairing all stop here until the user confirms name + address.
    val pendingPair by vm.pendingPair.collectAsStateWithLifecycle()
    pendingPair?.let { pp ->
        val p = pp.info
        val old = pp.old
        if (old == null) ConfirmDialog(
            "Pair with ${p.name} (${p.address})?", "Pair",
            onConfirm = { addMode = null; vm.confirmPair(pp) }, onDismiss = vm::cancelPair,
            text = "Only pair if this is your PC and you just opened “Pair a device” on it. ${p.name} will be able to " +
                "send this phone messages, files and requests." + if (p.overLan) " Pairing over your home network (key checked)." else "",
            danger = false, secure = true,
        ) else ConfirmDialog(
            "Replace pairing for ${old.name}?", "Replace",
            onConfirm = { addMode = null; vm.confirmPair(pp) }, onDismiss = vm::cancelPair,
            text = "This phone is already paired with ${old.name}. Replacing swaps its token and key for the ones in this code.\n\n" +
                "Now: " + pairingLine(old.host, old.links.lanIps, old.links.pin) + "\n" +
                "New: " + pairingLine(p.host.ifEmpty { old.host }, p.lanIps.ifEmpty { old.links.lanIps }, p.pin ?: old.links.pin) + "\n\n" +
                "Only continue if you just opened “Pair a device” on that PC.",
            secure = true,
        )
    }
}

/** One visit to a screen: a new [id] per navigation, so AnimatedContent always layers the newest screen on top. */
@Immutable
private data class Page(val route: String, val id: Int)

/** "Tailscale 100.x · home 192.168.1.20 · key AbCd EfGh…" for the replace-pairing dialog. */
private fun pairingLine(host: String, lanIps: List<String>, pin: String?): String = listOfNotNull(
    host.takeIf { it.isNotBlank() }?.let { "Tailscale $it" },
    lanIps.firstOrNull()?.let { "home $it" },
    pin?.let { "key " + it.take(8).chunked(4).joinToString(" ") + "…" + it.takeLast(4) } ?: "no home-network key",
).joinToString(" · ")

private fun hasLocation(context: Context) = listOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION)
    .any { ContextCompat.checkSelfPermission(context, it) == PackageManager.PERMISSION_GRANTED }

private fun hasContacts(context: Context) =
    ContextCompat.checkSelfPermission(context, Manifest.permission.READ_CONTACTS) == PackageManager.PERMISSION_GRANTED

private fun openAppSettings(context: Context) {
    runCatching {
        context.startActivity(
            Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null))
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }
}
