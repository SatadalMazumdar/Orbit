// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.widget

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.RectF
import android.os.SystemClock
import android.widget.RemoteViews
import androidx.compose.runtime.Composable
import androidx.compose.ui.unit.Dp
import androidx.glance.GlanceModifier
import androidx.glance.LocalContext
import androidx.glance.appwidget.AndroidRemoteViews
import androidx.glance.layout.size
import dev.orbit.app.R
import dev.orbit.shared.ui.DarkTokens

/*
 * Motion for widgets. RemoteViews can't run Compose animations, so the moving parts are framework views the launcher
 * animates on its own while the widget is on screen (no widget updates, no battery cost when it's hidden):
 * an indeterminate ProgressBar whose drawable breathes (pulse), turns (radar) or flips frames (equalizer),
 * a ViewFlipper that slides between cards, TextClock and Chronometer for live time.
 */

@Composable
private fun Remote(layout: Int, modifier: GlanceModifier, setup: RemoteViews.() -> Unit = {}) {
    val pkg = LocalContext.current.packageName
    AndroidRemoteViews(RemoteViews(pkg, layout).apply(setup), modifier)
}

/** Breathing green dot: "live / online / charging". */
@Composable
internal fun Pulse(size: Dp, modifier: GlanceModifier = GlanceModifier) = Remote(R.layout.wm_pulse, modifier.size(size))

/** Turning radar beam (Find). */
@Composable
internal fun Radar(size: Dp, modifier: GlanceModifier = GlanceModifier) = Remote(R.layout.wm_radar, modifier.size(size))

/** Dancing bars while something plays. */
@Composable
internal fun Equalizer(size: Dp, modifier: GlanceModifier = GlanceModifier) = Remote(R.layout.wm_eq, modifier.size(size))

/** Big live time + am/pm + date. */
@Composable
internal fun LiveClock(modifier: GlanceModifier = GlanceModifier) = Remote(R.layout.wm_clock, modifier)

/** Live countdown to [atMs] (wall clock), e.g. a pending shutdown. */
@Composable
internal fun Countdown(atMs: Long, big: Boolean = false, modifier: GlanceModifier = GlanceModifier) =
    Remote(if (big) R.layout.wm_timer_big else R.layout.wm_timer, modifier) {
        setChronometer(R.id.wm_timer, SystemClock.elapsedRealtime() + (atMs - now()), null, true)
        setChronometerCountDown(R.id.wm_timer, true)
    }

/** Elapsed track time from [positionMs], ticking while [running]. */
@Composable
internal fun Elapsed(positionMs: Long, running: Boolean, modifier: GlanceModifier = GlanceModifier) =
    Remote(R.layout.wm_timer, modifier) {
        setChronometer(R.id.wm_timer, SystemClock.elapsedRealtime() - positionMs, null, running)
        setTextColor(R.id.wm_timer, DarkTokens.muted.toInt())
    }

/** One ticker card. */
internal data class Card(val icon: Int, val title: String, val sub: String, val tint: Long = DarkTokens.text)

/** Cards that slide up one after another (every 3.5 s). */
@Composable
internal fun Ticker(cards: List<Card>, modifier: GlanceModifier = GlanceModifier) {
    val pkg = LocalContext.current.packageName
    Remote(R.layout.wm_ticker, modifier) {
        for (c in cards) addView(R.id.wm_flipper, RemoteViews(pkg, R.layout.wm_ticker_card).apply {
            setImageViewResource(R.id.wm_icon, c.icon)
            setInt(R.id.wm_icon, "setColorFilter", c.tint.toInt())
            setTextViewText(R.id.wm_title, c.title)
            setTextViewText(R.id.wm_sub, c.sub)
        })
    }
}

/** Static art drawn into small cached bitmaps (Glance has no Canvas). */
internal object WidgetArt {
    private val cache = object : android.util.LruCache<String, Bitmap>(32) {}

    private inline fun cached(key: String, w: Int, h: Int, draw: Canvas.() -> Unit): Bitmap =
        cache.get(key) ?: Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888).also { Canvas(it).draw(); cache.put(key, it) }

    private fun stroke(width: Float, color: Int, alpha: Int = 255) = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.STROKE; strokeWidth = width; strokeCap = Paint.Cap.ROUND; this.color = color; this.alpha = alpha
    }

    /** Nested battery rings, outermost first: (fraction 0..1, color, online). */
    fun orbits(rings: List<Triple<Float, Long, Boolean>>, px: Int): Bitmap =
        cached("o|$px|" + rings.joinToString { "${it.first}${it.second}${it.third}" }, px, px) {
            val w = px * 0.075f
            rings.forEachIndexed { i, (f, color, online) ->
                val inset = w / 2 + 2 + i * w * 1.45f
                val r = RectF(inset, inset, px - inset, px - inset)
                drawOval(r, stroke(w, DarkTokens.line.toInt()))
                drawArc(r, -90f, 360f * f.coerceIn(0.02f, 1f), false, stroke(w, color.toInt(), if (online) 255 else 110))
            }
        }

    /** Vertical battery bar with rounded ends. */
    fun bar(f: Float, color: Long, wPx: Int, hPx: Int): Bitmap = cached("b|$f|$color|$wPx|$hPx", wPx, hPx) {
        val p = Paint(Paint.ANTI_ALIAS_FLAG)
        val rad = wPx / 2f
        p.color = DarkTokens.raised.toInt(); drawRoundRect(RectF(0f, 0f, wPx.toFloat(), hPx.toFloat()), rad, rad, p)
        val top = hPx * (1 - f.coerceIn(0.04f, 1f))
        p.color = color.toInt(); drawRoundRect(RectF(0f, top, wPx.toFloat(), hPx.toFloat()), rad, rad, p)
    }

    /** 270° gauge (volume), open at the bottom. */
    fun gauge(f: Float, color: Long, px: Int): Bitmap = cached("g|$f|$color|$px", px, px) {
        val w = px * 0.09f
        val r = RectF(w, w, px - w, px - w)
        drawArc(r, 135f, 270f, false, stroke(w, DarkTokens.line.toInt()))
        if (f > 0f) drawArc(r, 135f, 270f * f.coerceIn(0f, 1f), false, stroke(w, color.toInt()))
    }
}
