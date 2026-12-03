// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.widget

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.RectF
import android.os.Build
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.glance.ColorFilter
import androidx.glance.GlanceModifier
import androidx.glance.Image
import androidx.glance.ImageProvider
import androidx.glance.action.Action
import androidx.glance.action.ActionParameters
import androidx.glance.action.actionParametersOf
import androidx.glance.action.actionStartActivity
import androidx.glance.appwidget.appWidgetBackground
import androidx.glance.appwidget.cornerRadius
import androidx.glance.background
import androidx.glance.layout.size
import androidx.glance.text.FontWeight
import androidx.glance.text.TextAlign
import androidx.glance.text.TextStyle
import androidx.glance.unit.ColorProvider
import dev.orbit.app.R
import dev.orbit.app.ui.MainActivity
import dev.orbit.app.ui.RingModel
import dev.orbit.app.ui.RingTone
import dev.orbit.shared.Battery
import dev.orbit.shared.BatteryLevel
import dev.orbit.shared.ui.DarkTokens
import kotlin.math.cos
import kotlin.math.sin

/** Widget palette: always the dark tokens (the widget sits on any wallpaper) on a translucent bg. */
internal object W {
    private fun p(argb: Long) = ColorProvider(Color(argb))
    val bg = p(0xEB09090B)
    val text = p(DarkTokens.text)
    val muted = p(DarkTokens.muted)
    val faint = p(0xFF8A8A93)
    val raised = p(DarkTokens.raised)
    val live = p(DarkTokens.live)
    val ok = p(DarkTokens.ok)
    val offline = p(DarkTokens.offline)
    val danger = p(DarkTokens.danger)
    val warn = p(DarkTokens.warn)
    val bad = p(DarkTokens.bad)

    fun level(b: Battery?) = when (BatteryLevel.of(b)) {
        BatteryLevel.WARN -> warn
        BatteryLevel.BAD -> bad
        else -> text
    }

    fun style(color: ColorProvider = text, size: Int = 13, medium: Boolean = false, align: TextAlign? = null) =
        TextStyle(color = color, fontSize = size.sp, fontWeight = if (medium) FontWeight.Medium else FontWeight.Normal, textAlign = align)
}

/** Root background: rounded translucent bg (system widget radius on 12+, drawable below). */
internal fun GlanceModifier.widgetBackground(): GlanceModifier = appWidgetBackground().then(
    if (Build.VERSION.SDK_INT >= 31) GlanceModifier.background(W.bg).cornerRadius(android.R.dimen.system_app_widget_background_radius)
    else GlanceModifier.background(ImageProvider(R.drawable.widget_bg)),
)

@Composable
internal fun Glyph(res: Int, color: ColorProvider, size: Dp = 14.dp, modifier: GlanceModifier = GlanceModifier, description: String? = null) =
    Image(ImageProvider(res), contentDescription = description, modifier = modifier.size(size), colorFilter = ColorFilter.tint(color))

/**
 * The orbit ring (REDESIGN 4.1) in its static widget form: same [RingModel] as the app, drawn into a bitmap
 * (track, battery arc colored by level, dim offline, a dot at the arc's end while charging).
 */
internal object WidgetRing {
    private val cache = object : android.util.LruCache<String, Bitmap>(24) {}

    fun bitmap(m: RingModel, sizePx: Int): Bitmap {
        val key = "${m.fraction}|${m.thin}|${m.tone}|${m.online}|${m.charging}|$sizePx"
        cache.get(key)?.let { return it }
        val bmp = Bitmap.createBitmap(sizePx, sizePx, Bitmap.Config.ARGB_8888)
        val cv = Canvas(bmp)
        val stroke = sizePx * 0.07f * (if (m.thin) 0.6f else 1f)
        val inset = sizePx * 0.1f
        val rect = RectF(inset, inset, sizePx - inset, sizePx - inset)
        val track = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            style = Paint.Style.STROKE; strokeWidth = stroke; color = DarkTokens.line.toInt()
        }
        cv.drawOval(rect, track)
        val color = when (m.tone) {
            RingTone.Live -> DarkTokens.live
            RingTone.Warn -> DarkTokens.warn
            RingTone.Bad -> DarkTokens.bad
            RingTone.Offline -> DarkTokens.offline
        }.toInt()
        val arc = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            style = Paint.Style.STROKE; strokeWidth = stroke; strokeCap = Paint.Cap.ROUND; this.color = color
            alpha = if (m.online) 255 else 120
        }
        val sweep = 360f * m.fraction
        cv.drawArc(rect, -90f, sweep, false, arc)
        if (m.charging) {
            val a = Math.toRadians((sweep - 90f).toDouble())
            val r = rect.width() / 2
            val cx = rect.centerX() + r * cos(a).toFloat()
            val cy = rect.centerY() + r * sin(a).toFloat()
            val dot = Paint(Paint.ANTI_ALIAS_FLAG).apply { this.color = DarkTokens.live.toInt() }
            cv.drawCircle(cx, cy, stroke * 1.4f, dot)
        }
        cache.put(key, bmp)
        return bmp
    }
}

internal val DeviceParam = ActionParameters.Key<String>(MainActivity.EXTRA_DEVICE)

/** Opens the app (on [deviceId]'s screen when given). */
internal fun openApp(deviceId: String? = null): Action =
    if (deviceId == null) actionStartActivity<MainActivity>() else actionStartActivity<MainActivity>(actionParametersOf(DeviceParam to deviceId))

internal fun now() = System.currentTimeMillis()
