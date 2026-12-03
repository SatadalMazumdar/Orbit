// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.find

import android.media.AudioAttributes
import android.media.AudioDeviceInfo
import android.media.AudioFormat
import android.media.AudioTrack
import kotlin.math.PI
import kotlin.math.sin

/**
 * A loud, looping "find me" chirp (two short high beeps per second) generated in memory: no sound file, works
 * on any output. [device] pins it to one output (the earbuds' A2DP sink).
 */
class ToneTrack private constructor(private val track: AudioTrack) {
    fun stop() {
        runCatching { track.pause(); track.flush(); track.stop() }
        track.release()
    }

    companion object {
        private const val RATE = 44_100

        /** [soft]: the left-behind alert's shorter, gentler double beep every 1.5 s (PROTOCOL 32). */
        fun start(usage: Int, device: AudioDeviceInfo?, soft: Boolean = false): ToneTrack? = runCatching {
            val pcm = if (soft) softPattern() else pattern()
            val track = AudioTrack.Builder()
                .setAudioAttributes(
                    AudioAttributes.Builder().setUsage(usage).setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build(),
                )
                .setAudioFormat(
                    AudioFormat.Builder().setEncoding(AudioFormat.ENCODING_PCM_16BIT).setSampleRate(RATE)
                        .setChannelMask(AudioFormat.CHANNEL_OUT_MONO).build(),
                )
                .setTransferMode(AudioTrack.MODE_STATIC)
                .setBufferSizeInBytes(pcm.size * 2)
                .build()
            track.write(pcm, 0, pcm.size)
            track.setLoopPoints(0, pcm.size, -1)
            if (device != null) track.preferredDevice = device
            track.play()
            ToneTrack(track)
        }.getOrNull()

        /** 1 s: beep 3.2 kHz 120 ms, gap 80 ms, beep 2.6 kHz 120 ms, silence. Short fades avoid clicks. */
        private fun pattern(): ShortArray {
            val out = ShortArray(RATE)
            fun beep(startMs: Int, lenMs: Int, hz: Double) {
                val start = RATE * startMs / 1000
                val len = RATE * lenMs / 1000
                val fade = RATE / 200
                for (i in 0 until len) {
                    val env = minOf(1.0, i / fade.toDouble(), (len - i) / fade.toDouble())
                    out[start + i] = (sin(2 * PI * hz * i / RATE) * env * Short.MAX_VALUE * 0.9).toInt().toShort()
                }
            }
            beep(0, 120, 3200.0)
            beep(200, 120, 2600.0)
            return out
        }

        /** 1.5 s: two 140 ms beeps at 1.76 kHz (90 ms apart, 70 % level), then silence. */
        private fun softPattern(): ShortArray {
            val out = ShortArray(RATE * 3 / 2)
            fun beep(startMs: Int) {
                val start = RATE * startMs / 1000
                val len = RATE * 140 / 1000
                val fade = RATE / 125
                for (i in 0 until len) {
                    val env = minOf(1.0, i / fade.toDouble(), (len - i) / fade.toDouble())
                    out[start + i] = (sin(2 * PI * 1760.0 * i / RATE) * env * Short.MAX_VALUE * 0.7).toInt().toShort()
                }
            }
            beep(0)
            beep(230)
            return out
        }
    }
}
