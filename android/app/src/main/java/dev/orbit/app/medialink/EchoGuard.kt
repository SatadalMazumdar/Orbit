// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.medialink

import android.content.Context
import android.media.AudioManager

/**
 * No echo when audio moves between devices (PROTOCOL 29.2 "mute"). Listening to a PC mutes that PC's speakers (the
 * agent restores them); playing this phone on a PC's speakers mutes this phone's media volume, restored here when the
 * link ends. A flag in prefs covers a crash in between: [recover] (app start) unmutes what Orbit muted.
 *
 * Both sides may silence the captured audio too (driver / OEM dependent): [SilenceWatch] notices exact digital
 * silence while something should be playing, and the link gives the sound back and remembers it for that device.
 */
object EchoGuard {
    private const val PREFS = "echo_guard"
    private const val KEY_PHONE_MUTED = "phone_muted"
    /** Silence this long right after muting (while media plays) = muting silenced the capture too. */
    const val SILENCE_MS = 3_000L

    private fun am(ctx: Context) = ctx.getSystemService(AudioManager::class.java)
    private fun prefs(ctx: Context) = ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    /** Mutes this phone's media; true when Orbit muted it (it wasn't already), so [unmutePhone] restores it. */
    fun mutePhone(ctx: Context): Boolean {
        val am = am(ctx) ?: return false
        if (am.isStreamMute(AudioManager.STREAM_MUSIC)) return false
        runCatching { am.adjustStreamVolume(AudioManager.STREAM_MUSIC, AudioManager.ADJUST_MUTE, 0) }.getOrElse { return false }
        prefs(ctx).edit().putBoolean(KEY_PHONE_MUTED, true).apply()
        return true
    }

    fun unmutePhone(ctx: Context) {
        runCatching { am(ctx)?.adjustStreamVolume(AudioManager.STREAM_MUSIC, AudioManager.ADJUST_UNMUTE, 0) }
        prefs(ctx).edit().remove(KEY_PHONE_MUTED).apply()
    }

    /** App start: Orbit died while it held this phone muted for "Play on PC speakers". */
    fun recover(ctx: Context) {
        if (prefs(ctx).getBoolean(KEY_PHONE_MUTED, false) && LinkService.live[dev.orbit.shared.MediaLinks.SPEAKERS] == null) unmutePhone(ctx)
    }

    /** True when [n] bytes of PCM16 in [buf] are all zero (digital silence, not a quiet passage). */
    fun silent(buf: ByteArray, n: Int): Boolean {
        for (i in 0 until n) if (buf[i] != 0.toByte()) return false
        return true
    }
}

/**
 * Watches the PCM after muting started ([arm]): real sound proves the capture still works (it stops watching); exact
 * silence for [EchoGuard.SILENCE_MS] makes [feed] true until the caller acts ([disarm]) — the caller checks that
 * something is actually playing first (silence is normal when nothing plays).
 */
class SilenceWatch {
    @Volatile private var armed = false
    @Volatile private var armedAt = 0L
    private var since = 0L

    fun arm() { since = 0L; armedAt = android.os.SystemClock.elapsedRealtime(); armed = true }
    fun disarm() { armed = false }

    fun feed(buf: ByteArray, n: Int, now: Long = android.os.SystemClock.elapsedRealtime()): Boolean {
        if (!armed || n <= 0) return false
        if (!EchoGuard.silent(buf, n)) {
            // audio buffered before the mute (≤ 200 ms on the PC, the jitter buffer here) proves nothing
            if (now - armedAt > SETTLE_MS) armed = false else since = 0L
            return false
        }
        if (since == 0L) since = now
        return now - since >= EchoGuard.SILENCE_MS
    }

    private companion object { const val SETTLE_MS = 600L }
}
