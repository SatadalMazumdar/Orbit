// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import dev.orbit.shared.CallInfo
import dev.orbit.shared.Msgs
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * Screen-recording hook: debug DemoMode (src/debug) sets [calls] to drive the call island through its states
 * without a phone call. Nothing in src/main writes it; null = not in use (the island shows the repository's calls).
 */
object UiOverrides {
    val calls = MutableStateFlow<List<CallInfo>?>(null)

    /** Plays the state machine of V3-API 4 for a demo call. */
    fun act(scope: CoroutineScope, c: CallInfo, action: String) {
        fun set(f: (CallInfo) -> CallInfo?) = calls.update { list -> list?.mapNotNull { if (it.key == c.key) f(it) else it } }
        scope.launch {
            when (action) {
                Msgs.CALL_ANSWER -> {
                    set { it.copy(state = CallInfo.STATE_ANSWERING) }
                    delay(1200)
                    set { it.copy(state = CallInfo.STATE_ACTIVE, since = System.currentTimeMillis()) }
                }
                Msgs.CALL_DECLINE, Msgs.CALL_HANGUP -> {
                    set { it.copy(state = CallInfo.STATE_ENDED) }
                    delay(2500)
                    set { null }
                }
            }
        }
    }
}
