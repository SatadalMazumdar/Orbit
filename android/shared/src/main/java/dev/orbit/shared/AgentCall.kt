// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable
import java.time.Duration
import java.time.Instant

// Agent calls (docs/NOTES.md 6, "calls"): a question nobody answered, escalated by its agent into a call. The PC
// sends `agent_call` to every paired phone and `agent_call_end` once it is answered, dismissed or expired anywhere.
// A call respects the phone (Silent, Vibrate, Do Not Disturb); a priority call, and any call while the PC's alarm mode
// (bypass) is on, rings through them. The same question may ring again ([AgentCallBody.ring] counts up).

/** `agent_call`. [pc] / [pcName]: the PC that owns the question (the answer goes there). [expires] RFC3339. */
@Serializable
data class AgentCallBody(
    val id: String,
    val pc: String = "",
    val pcName: String = "",
    val agent: String = "",
    val title: String = "",
    /** Markdown. */
    val body: String = "",
    /** Why the agent calls instead of waiting. */
    val reason: String = "",
    val options: List<String> = emptyList(),
    val allowText: Boolean = false,
    val priority: Boolean = false,
    val expires: String? = null,
    /** The PC's alarm mode (bypass): rings through Silent / DND like a priority call. */
    val alarm: Boolean = false,
    /** Which ring of this question it is: a higher one rings again even if the call is still showing. */
    val ring: Int = 1,
) {
    /** Rings through Silent / Do Not Disturb. */
    val breaksThrough: Boolean get() = priority || alarm
    val expiresAt: Instant? get() = Times.parse(expires)
    /** The call as the question it is, for the inbox's answer / dismiss. */
    fun question(): AgentMsg = AgentMsg(id, AgentMsg.QUESTION, agent, title, body, options = options, allowText = allowText || options.isEmpty(),
        state = AgentMsg.OPEN, expires = expires)
}

/** `agent_call_end`: [state] answered | dismissed | expired. */
@Serializable data class AgentCallEndBody(val id: String, val state: String = "")

enum class RingerMode { Normal, Vibrate, Silent }
enum class CallChannel { Call, Priority }
enum class CallSound { None, Ringtone, Alarm }

/**
 * How a call makes itself known. [quiet]: only a silent notification (no full screen, nothing rings).
 * [ownSound]: Orbit plays the sound itself (alarm stream); otherwise the notification channel rings, and the system
 * applies Silent / Vibrate / Do Not Disturb to it.
 */
data class CallAlert(val channel: CallChannel, val sound: CallSound, val vibrate: Boolean, val fullScreen: Boolean, val quiet: Boolean) {
    val ownSound: Boolean get() = sound == CallSound.Alarm
}

/** What actually shows for a call that wants the full screen. */
enum class CallSurface { FullScreen, HeadsUp, Quiet }

object AgentCalls {
    const val CALL = "agent_call"
    const val CALL_END = "agent_call_end"
    /** A phone rings this long at most; then the call is "missed" (it can still be answered until it expires). */
    const val RING_SECONDS = 60L

    const val ANSWERED = "answered"
    const val DISMISSED = "dismissed"
    const val EXPIRED = "expired"

    /**
     * A call respects the phone: it rings with the ringtone only in normal mode, only vibrates in Vibrate, and in
     * Silent or Do Not Disturb it is a quiet notification. A priority call breaks through all of them: alarm sound
     * (it plays on Silent), vibration, full screen.
     */
    fun alert(priority: Boolean, ringer: RingerMode, dnd: Boolean): CallAlert = when {
        priority -> CallAlert(CallChannel.Priority, CallSound.Alarm, vibrate = true, fullScreen = true, quiet = false)
        dnd || ringer == RingerMode.Silent -> CallAlert(CallChannel.Call, CallSound.None, vibrate = false, fullScreen = false, quiet = true)
        ringer == RingerMode.Vibrate -> CallAlert(CallChannel.Call, CallSound.None, vibrate = true, fullScreen = true, quiet = false)
        else -> CallAlert(CallChannel.Call, CallSound.Ringtone, vibrate = true, fullScreen = true, quiet = false)
    }

    /** Android 14+ may not allow full-screen intents: then the call is a heads-up notification with Answer. */
    fun surface(alert: CallAlert, fullScreenAllowed: Boolean): CallSurface = when {
        alert.quiet -> CallSurface.Quiet
        alert.fullScreen && fullScreenAllowed -> CallSurface.FullScreen
        else -> CallSurface.HeadsUp
    }

    /** The call this phone shows now. [end] set = it is over (the screen closes); [missed]: it rang out unanswered. */
    data class Active(val call: AgentCallBody, val since: Instant, val ringing: Boolean = true, val missed: Boolean = false, val end: String? = null) {
        val over: Boolean get() = end != null
    }

    sealed interface Event {
        data class Incoming(val call: AgentCallBody) : Event
        /** `agent_call_end`, or the answer / dismissal made on this phone. */
        data class Ended(val id: String, val state: String) : Event
        /** The user silenced the ring (a volume key): the call stays. */
        data object Silence : Event
        /** Time passed. */
        data object Tick : Event
    }

    fun expired(call: AgentCallBody, now: Instant): Boolean = call.expiresAt?.let { !it.isAfter(now) } ?: false

    /**
     * The call after [e]. A call that already expired never starts; the same call delivered twice doesn't ring
     * again; a priority call isn't pushed aside by an ordinary one (that one waits in the inbox). Ringing stops after
     * [RING_SECONDS] (missed), and the call ends at its expiry or when any device answered or dismissed it.
     */
    fun next(cur: Active?, e: Event, now: Instant): Active? = when (e) {
        is Event.Incoming -> when {
            expired(e.call, now) -> cur
            cur == null || cur.over -> Active(e.call, now)
            cur.call.id == e.call.id && cur.call.pc == e.call.pc -> if (e.call.ring > cur.call.ring) Active(e.call, now) else cur
            cur.call.priority && !e.call.priority -> cur
            else -> Active(e.call, now)
        }
        is Event.Ended -> if (cur != null && !cur.over && cur.call.id == e.id) cur.copy(ringing = false, end = e.state.ifBlank { DISMISSED }) else cur
        Event.Silence -> if (cur != null && !cur.over) cur.copy(ringing = false) else cur
        Event.Tick -> when {
            cur == null || cur.over -> cur
            expired(cur.call, now) -> cur.copy(ringing = false, missed = true, end = EXPIRED)
            cur.ringing && Duration.between(cur.since, now).seconds >= RING_SECONDS -> cur.copy(ringing = false, missed = true)
            else -> cur
        }
    }

    /** Whether a "missed call" notification stays behind: nobody answered or dismissed it anywhere. */
    fun leavesMissed(a: Active): Boolean = a.missed && a.end != ANSWERED && a.end != DISMISSED

    fun label(call: AgentCallBody): String = when {
        call.priority -> "Priority call"
        call.alarm -> "Alarm call"
        else -> "Incoming call"
    }
    fun missedTitle(call: AgentCallBody): String = when {
        call.priority -> "Missed priority call"
        call.alarm -> "Missed alarm call"
        else -> "Missed call"
    }
    fun caller(call: AgentCallBody): String = "${call.agent.ifBlank { "An agent" }} on ${call.pcName.ifBlank { "your PC" }}"
}
