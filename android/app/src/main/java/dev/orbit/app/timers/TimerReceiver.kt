// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.timers

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/** PROTOCOL 25.2/25.3 (not exported): timer notification buttons, the phase-end alarm and focus' 4 h auto-end. */
class TimerReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val app = context.applicationContext
        val pending = goAsync()
        scope.launch {
            try {
                when (intent.action) {
                    ALARM -> PhoneTimers.onAlarm(app, intent)
                    FOCUS_END -> PhoneFocus.check(app)
                    PAUSE, RESUME, ADD, STOP -> PhoneTimers.onAction(app, intent)
                }
            } finally {
                pending.finish()
            }
        }
    }

    companion object {
        const val PAUSE = "dev.orbit.TIMER_PAUSE"
        const val RESUME = "dev.orbit.TIMER_RESUME"
        const val ADD = "dev.orbit.TIMER_ADD"
        const val STOP = "dev.orbit.TIMER_STOP"
        const val ALARM = "dev.orbit.TIMER_ALARM"
        const val FOCUS_END = "dev.orbit.FOCUS_END"
        private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    }
}
