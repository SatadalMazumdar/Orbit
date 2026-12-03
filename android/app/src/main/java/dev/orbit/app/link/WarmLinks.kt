// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.link

import android.content.Context
import android.os.SystemClock
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.sync.BluetoothCollector
import dev.orbit.shared.Kinds
import dev.orbit.shared.Transport
import dev.orbit.shared.WarmLink
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/**
 * The warm Bluetooth link (PROTOCOL 20.2), run by OrbitService: once requests to a paired PC failed over Tailscale
 * and the home network ([Links.directDown]; not merely untried), one RFCOMM connection to it stays open — the bonded device at its stored address only —
 * kept busy with `GET /api/ping` (sent with the device token: the PC closes links that never authenticated after
 * 15 s) every [WarmLink.KEEPALIVE_MS] (the PC closes idle links after 2 min). App requests
 * share that proxy. Which PCs is [WarmLink.decide]; re-evaluated every [TICK_MS] and at once on [kick] (network /
 * Bluetooth changes) or a new transport. Released when Tailscale / home network works again, the switch goes off or
 * Bluetooth turns off.
 */
class WarmLinks(private val app: Context, private val scope: CoroutineScope) {
    private val repo = OrbitRepository.get(app)
    private val kicks = Channel<Unit>(Channel.CONFLATED)
    private val lastAt = HashMap<String, Long>()
    private val failures = HashMap<String, Int>()

    /** Re-evaluate now (a network or the Bluetooth radio changed). */
    fun kick() { kicks.trySend(Unit) }

    fun start(): Job = scope.launch {
        launch {
            combine(repo.settings.data, repo.links.via, repo.links.directDown) { s, via, down ->
                listOf(s.btEnabled, s.agents.map { it.id to it.links.btAddr }, via, down)
            }
                .distinctUntilChanged()
                .collect { kick() }
        }
        try {
            while (isActive) {
                runCatching { tick() }
                withTimeoutOrNull(TICK_MS) { kicks.receive() }
            }
        } finally {
            repo.links.bt.hold(emptySet()) { true } // back to the idle close
        }
    }

    private suspend fun tick() {
        val s = repo.settings.snapshot()
        val links = repo.links
        val bt = links.bt
        val st = repo.state.value
        val permission = BluetoothCollector.hasPermission(app)
        val radio = bt.adapterOn()
        val candidates = s.agents.mapIndexed { i, a ->
            val kind = st.device(a.id)?.kind
            WarmLink.Candidate(
                agentId = a.id,
                isPc = kind != Kinds.PHONE && kind != Kinds.TABLET,
                addrKnown = a.links.btAddr != null,
                bonded = permission && radio && bt.isBonded(a.links.btAddr),
                via = links.current(a.id),
                lastUsedAt = s.usage.filterKeys { it.startsWith(a.id + "|") }.values.maxOfOrNull { it.lastAt } ?: 0L,
                order = i,
                // only once Tailscale and the home network failed for it (or it has neither): not at service start
                directDown = a.id in links.directDown.value || !links.hasDirect(a, s),
            )
        }
        val hold = WarmLink.decide(s.btEnabled, permission, radio, candidates)
        // Released links close at once when Tailscale / home network answers again (or Bluetooth is off); otherwise
        // (a request may be on its way over it) they close when idle.
        bt.hold(hold.toSet()) { id -> s.btEnabled && radio && links.current(id).let { it == null || it == Transport.BLUETOOTH } }
        (lastAt.keys - hold.toSet()).forEach { lastAt.remove(it); failures.remove(it) }
        val now = SystemClock.elapsedRealtime()
        for (id in hold) {
            if (!WarmLink.due(lastAt[id], failures[id] ?: 0, now)) continue
            val a = s.agent(id) ?: continue
            val token = s.tokenFor(a) ?: continue
            val wasUnreachable = links.current(id) == null
            val ok = links.keepWarm(a, token, PING_TIMEOUT)
            lastAt[id] = SystemClock.elapsedRealtime()
            failures[id] = if (ok) 0 else (failures[id] ?: 0) + 1
            // The PC just came into Bluetooth range: show it online now, not at the next refresh (that request
            // tries Tailscale / home network first, then takes the warm link).
            if (ok && wasUnreachable) scope.launch { repo.refresh() }
        }
    }

    companion object {
        private const val TICK_MS = 15_000L
        private const val PING_TIMEOUT = 5000
    }
}
