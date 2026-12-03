// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.widget

import android.appwidget.AppWidgetManager
import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.datastore.preferences.core.Preferences
import androidx.glance.GlanceId
import androidx.glance.GlanceModifier
import androidx.glance.LocalContext
import androidx.glance.action.Action
import androidx.glance.action.ActionParameters
import androidx.glance.action.actionParametersOf
import androidx.glance.appwidget.GlanceAppWidget
import androidx.glance.appwidget.GlanceAppWidgetManager
import androidx.glance.appwidget.GlanceAppWidgetReceiver
import androidx.glance.appwidget.SizeMode
import androidx.glance.appwidget.action.ActionCallback
import androidx.glance.appwidget.action.actionRunCallback
import androidx.glance.appwidget.action.actionStartActivity
import androidx.glance.appwidget.provideContent
import androidx.glance.appwidget.state.getAppWidgetState
import androidx.glance.appwidget.state.updateAppWidgetState
import androidx.glance.currentState
import androidx.glance.layout.Box
import androidx.glance.layout.fillMaxSize
import androidx.glance.layout.padding
import androidx.glance.state.PreferencesGlanceStateDefinition
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.data.OrbitState
import dev.orbit.app.data.SettingsData
import dev.orbit.app.lock.AppLock
import dev.orbit.app.lock.AuthActivity
import dev.orbit.app.quick.QuickActivity
import dev.orbit.app.sync.SyncWorker
import dev.orbit.app.ui.DeviceUi
import dev.orbit.shared.Actions
import dev.orbit.shared.Device
import dev.orbit.shared.Quick
import dev.orbit.shared.Usage
import kotlinx.coroutines.delay

/** What a pack widget draws from: cached state, settings, this instance's busy / ✓ / ✕ feedback. */
internal class PackCtx(val st: OrbitState, val s: SettingsData, val fb: Feedback) {
    /** The PC "Lock PC" / "Ring PC" mean (most used, then online, then pairing order). */
    val mainPc: Device? by lazy { Usage.mainPc(st.devices, s.usage, s.agents.map { it.id }, now())?.let(st::device) }

    /** Devices with a battery: this phone, then PCs, then accessories (the [OrbitState.devices] order within each). */
    val batteries: List<Device> by lazy {
        st.visible.filter { it.battery != null }.sortedBy { if (it.isSelf) 0 else if (it.isAccessory) 2 else 1 }
    }

    /** The media to show: something playing (this phone last), else anything paused. */
    val media: Device? by lazy {
        st.visible.filter { it.media != null && it.online }.sortedWith(compareBy({ it.media?.playing != true }, { it.isSelf })).firstOrNull()
    }

    fun busy(d: Device, action: String) = fb.busy == key(d.id, action)
    fun result(d: Device, action: String) = fb.result == key(d.id, action)
}

/**
 * Base of the widget pack (one GlanceAppWidget per widget the user can place). Same data as [OrbitWidget]: the cached
 * state only, redrawn by [Widgets.updateAll].
 */
internal abstract class PackWidget(sizes: Set<DpSize>, private val pad: Int = 12) : GlanceAppWidget() {
    override val sizeMode: SizeMode = SizeMode.Responsive(sizes)
    override val stateDefinition = PreferencesGlanceStateDefinition

    override suspend fun provideGlance(context: Context, id: GlanceId) {
        val settings = OrbitSettings.get(context)
        val initial = settings.snapshot()
        provideContent {
            val prefs = currentState<Preferences>() // read first: every update() then recomposes this scope
            val s by settings.data.collectAsState(initial)
            val c = PackCtx(OrbitRepository.cachedState(context), s, Feedback.from(prefs, now()))
            Box(GlanceModifier.fillMaxSize().widgetBackground().padding(pad.dp)) { Body(c) }
        }
    }

    @Composable
    abstract fun Body(c: PackCtx)
}

/** Feedback key of one button: several buttons of one device keep their own spinner. */
internal fun key(deviceId: String, action: String) = "$deviceId|$action"

/** `media:<control>` runs a media control (MediaControl.*) instead of an action. */
internal const val MEDIA_PREFIX = "media:"

/**
 * Button action for [action] on [d]: shutdown / restart (Undo), hold-to-confirm and screen actions go through
 * [QuickActivity] (it also asks for app-lock auth); everything else runs in the background with feedback.
 */
@Composable
internal fun act(d: Device, action: String): Action {
    if (!action.startsWith(MEDIA_PREFIX) && (Actions.isDestructive(action) || Actions.isScreen(action))) {
        return actionStartActivity(QuickActivity.intent(LocalContext.current, Quick.DEV + action + ":" + d.id))
    }
    return actionRunCallback<PrimaryCallback>(actionParametersOf(DeviceParam to d.id, ActionParam to action, KeyParam to key(d.id, action)))
}

internal val KeyParam = ActionParameters.Key<String>("key")

/** Runs [action] for the widget [glanceId] with busy → ✓ / ✕ feedback under [fbKey]. */
internal suspend fun runFromWidget(context: Context, glanceId: GlanceId, deviceId: String, action: String, fbKey: String) {
    val settings = OrbitSettings.get(context).snapshot()
    if (!action.startsWith(MEDIA_PREFIX) && AppLock.needsActionAuth(context, settings, action)) {
        runCatching { context.startActivity(AuthActivity.intent(context, deviceId, action)) }
        return
    }
    if (Feedback.from(getAppWidgetState(context, PreferencesGlanceStateDefinition, glanceId), now()).busy != null) return
    val widget = Widgets.of(context, glanceId)
    updateAppWidgetState(context, glanceId) {
        it.remove(OrbitWidget.RESULT)
        it[OrbitWidget.BUSY] = fbKey
        it[OrbitWidget.BUSY_AT] = now()
    }
    widget.update(context, glanceId)
    val repo = OrbitRepository.get(context)
    val d = OrbitRepository.cachedState(context).device(deviceId)
    val r = when {
        action.startsWith(MEDIA_PREFIX) -> repo.mediaControl(deviceId, action.removePrefix(MEDIA_PREFIX))
        action == Actions.PLAY_PAUSE && d?.media != null -> repo.mediaControl(deviceId, dev.orbit.shared.MediaControl.PLAY_PAUSE)
        else -> repo.runAction(deviceId, action).also { repo.recordUsage(deviceId, action) }
    }
    val done = now()
    updateAppWidgetState(context, glanceId) {
        it.remove(OrbitWidget.BUSY); it.remove(OrbitWidget.BUSY_AT)
        it[OrbitWidget.RESULT] = fbKey
        it[OrbitWidget.RESULT_OK] = r.ok
        it[OrbitWidget.RESULT_AT] = done
    }
    widget.update(context, glanceId)
    delay(OrbitWidget.FEEDBACK_MS)
    updateAppWidgetState(context, glanceId) { if (it[OrbitWidget.RESULT_AT] == done) { it.remove(OrbitWidget.RESULT); it.remove(OrbitWidget.RESULT_AT) } }
    widget.update(context, glanceId)
}

/** Icon of a button: spinner while busy, ✓ / ✕ for a moment after, else [icon]. */
internal fun PackCtx.icon(d: Device, action: String, icon: Int = DeviceUi.icon(d, action)): Int = when {
    busy(d, action) -> dev.orbit.app.R.drawable.ic_refresh
    result(d, action) -> if (fb.ok) dev.orbit.app.R.drawable.ic_check else dev.orbit.app.R.drawable.ic_close
    else -> icon
}

internal fun PackCtx.tint(d: Device, action: String, normal: androidx.glance.unit.ColorProvider = W.text) = when {
    busy(d, action) -> W.muted
    result(d, action) -> if (fb.ok) W.ok else W.bad
    else -> normal
}

/** Shared by every pack receiver: the first widget placed gets fresh data. */
abstract class PackReceiver : GlanceAppWidgetReceiver() {
    override fun onEnabled(context: Context) {
        super.onEnabled(context)
        SyncWorker.refreshNow(context)
    }
}

class BatteryOrbitReceiver : PackReceiver() { override val glanceAppWidget: GlanceAppWidget = BatteryOrbitWidget() }
class BatteryBarsReceiver : PackReceiver() { override val glanceAppWidget: GlanceAppWidget = BatteryBarsWidget() }
class NowPlayingReceiver : PackReceiver() { override val glanceAppWidget: GlanceAppWidget = NowPlayingWidget() }
class TickerReceiver : PackReceiver() { override val glanceAppWidget: GlanceAppWidget = TickerWidget() }
class ClockReceiver : PackReceiver() { override val glanceAppWidget: GlanceAppWidget = ClockWidget() }
class PowerPadReceiver : PackReceiver() { override val glanceAppWidget: GlanceAppWidget = PowerPadWidget() }
class QuickPinsReceiver : PackReceiver() { override val glanceAppWidget: GlanceAppWidget = QuickPinsWidget() }
class AccessoriesReceiver : PackReceiver() { override val glanceAppWidget: GlanceAppWidget = AccessoriesWidget() }
class FindReceiver : PackReceiver() { override val glanceAppWidget: GlanceAppWidget = FindWidget() }
class VolumeReceiver : PackReceiver() { override val glanceAppWidget: GlanceAppWidget = VolumeWidget() }

/** Receiver class name → its widget (feedback must update the widget the button belongs to). */
internal val PACK: Map<String, () -> GlanceAppWidget> = mapOf(
    StatusWidgetReceiver::class.java.name to ::OrbitWidget,
    BatteryOrbitReceiver::class.java.name to ::BatteryOrbitWidget,
    BatteryBarsReceiver::class.java.name to ::BatteryBarsWidget,
    NowPlayingReceiver::class.java.name to ::NowPlayingWidget,
    TickerReceiver::class.java.name to ::TickerWidget,
    ClockReceiver::class.java.name to ::ClockWidget,
    PowerPadReceiver::class.java.name to ::PowerPadWidget,
    QuickPinsReceiver::class.java.name to ::QuickPinsWidget,
    AccessoriesReceiver::class.java.name to ::AccessoriesWidget,
    FindReceiver::class.java.name to ::FindWidget,
    VolumeReceiver::class.java.name to ::VolumeWidget,
)

internal fun Widgets.of(context: Context, glanceId: GlanceId): GlanceAppWidget = runCatching {
    val id = GlanceAppWidgetManager(context).getAppWidgetId(glanceId)
    AppWidgetManager.getInstance(context).getAppWidgetInfo(id)?.provider?.className?.let { PACK[it]?.invoke() }
}.getOrNull() ?: OrbitWidget()
