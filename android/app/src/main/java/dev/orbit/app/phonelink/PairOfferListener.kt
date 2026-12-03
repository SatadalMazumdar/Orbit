// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.phonelink

import android.content.Context
import android.content.Intent
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ProcessLifecycleOwner
import dev.orbit.app.notify.ActionReceiver
import dev.orbit.app.notify.Notifier
import dev.orbit.app.sync.NetworkCollector
import dev.orbit.app.ui.MainActivity
import dev.orbit.shared.HttpError
import dev.orbit.shared.HttpResponse
import dev.orbit.shared.HttpWriter
import dev.orbit.shared.PAIR_OFFER_PORT
import dev.orbit.shared.PairOffer
import dev.orbit.shared.PairOffers
import dev.orbit.shared.Tailnet
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.IOException
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * ONBOARDING 3: the pair-offer listener. Plain HTTP on **this phone's Tailscale IPv4 only**, TCP [PAIR_OFFER_PORT],
 * while someone [hold]s it: [HOLD_SERVICE] (OrbitService runs and "Pairing requests from PCs" is on), [HOLD_ONBOARDING]
 * (onboarding's pair slide is showing; the question shows inline there) or [HOLD_ADD] (the Add sheet is open). No
 * Tailscale address → nothing listens. One accept thread handles one connection at a time with 5 s timeouts; the
 * checks live in :shared [PairOffers]. An accepted offer is [offer] (MainActivity's dialog / the inline question) and,
 * with no Orbit window visible, a high-priority notification with Pair / Ignore.
 */
class PairOfferListener private constructor(private val app: Context) {
    private val offers = PairOffers()
    private val holds = HashSet<String>()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var loop: Job? = null
    private var expiry: Job? = null
    @Volatile private var socket: ServerSocket? = null
    private val killer = Executors.newSingleThreadScheduledExecutor { r -> Thread(r, "orbit-pair-offer-timer").apply { isDaemon = true } }

    private val _offer = MutableStateFlow<PairOffer?>(null)
    /** The offer waiting for Pair / Ignore, null when none. */
    val offer: StateFlow<PairOffer?> = _offer.asStateFlow()

    private val _address = MutableStateFlow<String?>(null)
    /** The Tailscale address listened on, null while not listening. */
    val address: StateFlow<String?> = _address.asStateFlow()

    private val _inline = MutableStateFlow(false)
    /** Onboarding's pair slide shows the question itself (MainActivity shows no dialog meanwhile). */
    val inline: StateFlow<Boolean> = _inline.asStateFlow()

    @Synchronized
    fun hold(key: String) {
        if (!holds.add(key)) return
        _inline.value = HOLD_ONBOARDING in holds
        if (loop == null) loop = scope.launch { while (true) { rebind(); delay(REBIND_MS) } }
        else kick()
    }

    @Synchronized
    fun release(key: String) {
        if (!holds.remove(key)) return
        _inline.value = HOLD_ONBOARDING in holds
        if (holds.isEmpty()) {
            loop?.cancel(); loop = null
            scope.launch { rebind() }
        }
    }

    /** A network came or went: rebind now (the Tailscale address may have changed or gone). */
    fun kick() { scope.launch { rebind() } }

    /**
     * The user answered offer [id]. Pair returns the offer (the caller pairs with its URI exactly like a scanned QR);
     * Ignore refuses its sender for 60 s. Null when [id] is no longer the offer showing.
     */
    fun answer(id: Long, pair: Boolean): PairOffer? {
        val o = offers.answer(id, pair)
        publish()
        return o
    }

    /** The offer showing now, when its URI is [uri] (an Intent's extra is only trusted when it matches). */
    fun pending(uri: String?): PairOffer? = offers.current()?.takeIf { uri != null && it.uri == uri }

    private fun publish() {
        val now = offers.current()
        _offer.value = now
        if (now == null) Notifier.cancel(app, null, Notifier.ID_PAIR_OFFER)
    }

    @Synchronized
    private fun rebind() {
        val want = holds.isNotEmpty()
        val ip = if (want) NetworkCollector.tailscaleIp(app)?.takeIf(Tailnet::isTailscaleIpv4) else null
        val cur = socket
        if (cur != null && !cur.isClosed && ip != null && cur.inetAddress?.hostAddress == ip) return
        cur?.let { runCatching { it.close() } }
        socket = null
        _address.value = null
        if (ip == null) {
            if (!want) { offers.clear(); publish() }
            return
        }
        val ss = try {
            ServerSocket().apply { reuseAddress = true; bind(java.net.InetSocketAddress(InetAddress.getByName(ip), PAIR_OFFER_PORT), 8) }
        } catch (e: IOException) {
            Log.i(TAG, "can't listen on $ip:$PAIR_OFFER_PORT: ${e.message}")
            return
        }
        socket = ss
        _address.value = ip
        Thread({ acceptLoop(ss) }, "orbit-pair-offer").apply { isDaemon = true }.start()
        Log.i(TAG, "listening on $ip:$PAIR_OFFER_PORT")
    }

    private fun acceptLoop(ss: ServerSocket) {
        while (!ss.isClosed) {
            val s = try { ss.accept() } catch (_: IOException) { break }
            runCatching { serve(s) }
            runCatching { s.close() }
        }
    }

    private fun serve(s: Socket) {
        // The whole exchange, not just each read, ends after 5 s.
        val kill = killer.schedule({ runCatching { s.close() } }, PairOffers.TIMEOUT_MS.toLong(), TimeUnit.MILLISECONDS)
        try {
            s.soTimeout = PairOffers.TIMEOUT_MS
            val remote = s.inetAddress?.hostAddress.orEmpty()
            val out = BufferedOutputStream(s.getOutputStream())
            val res = if (!Tailnet.isTailscaleIpv4(remote)) {
                HttpResponse.error(403, "Forbidden")
            } else {
                val req = try {
                    PairOffers.read(BufferedInputStream(s.getInputStream()))
                } catch (e: HttpError) {
                    HttpWriter.head(out, HttpResponse.error(e.status, e.message ?: "Bad request"), keepAlive = false)
                    return
                } ?: return
                val r = offers.handle(req, remote)
                r.offer?.let(::arrived)
                r.response
            }
            HttpWriter.head(out, res, keepAlive = false)
        } finally {
            kill.cancel(false)
        }
    }

    private fun arrived(o: PairOffer) {
        _offer.value = o
        Log.i(TAG, "pair offer from ${o.name} (${o.from})")
        scope.launch {
            val visible = withContext(Dispatchers.Main) {
                ProcessLifecycleOwner.get().lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)
            }
            if (!visible) notifyOffer(o)
        }
        expiry?.cancel()
        expiry = scope.launch {
            delay(PairOffers.OFFER_TTL_MS + 1_000)
            publish()
        }
    }

    /** "Pair with DESK?" with Pair (opens Orbit and pairs) and Ignore. */
    private fun notifyOffer(o: PairOffer) {
        val pair = Intent(app, MainActivity::class.java)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
            .putExtra(MainActivity.EXTRA_PAIR_OFFER, o.uri)
        val pairPi = android.app.PendingIntent.getActivity(app, ("pair-offer|" + o.id).hashCode(), pair,
            android.app.PendingIntent.FLAG_IMMUTABLE or android.app.PendingIntent.FLAG_UPDATE_CURRENT)
        val ignore = Notifier.broadcast(app, ActionReceiver.PAIR_OFFER_IGNORE, mapOf(ActionReceiver.EXTRA_ID to o.id.toString()))
        val n = Notifier.builder(app, Notifier.CH_PAIR)
            .setContentTitle("Pair with ${o.name}?")
            .setContentText("${o.name} (${o.from}) on your tailnet asks to pair with this phone")
            .setStyle(NotificationCompat.BigTextStyle().bigText(
                "${o.name} (${o.from}) on your tailnet asks to pair with this phone. Only pair if you just chose " +
                    "Send to my phone in Orbit on that PC."))
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setCategory(NotificationCompat.CATEGORY_RECOMMENDATION)
            .setContentIntent(Notifier.openApp(app))
            .setAutoCancel(true)
            .setTimeoutAfter(PairOffers.OFFER_TTL_MS)
            .addAction(0, "Pair", pairPi)
            .addAction(0, "Ignore", ignore)
            .build()
        Notifier.post(app, null, Notifier.ID_PAIR_OFFER, n)
    }

    companion object {
        private const val TAG = "OrbitPairOffer"
        private const val REBIND_MS = 15_000L
        const val HOLD_SERVICE = "service"
        const val HOLD_ONBOARDING = "onboarding"
        const val HOLD_ADD = "add"

        @android.annotation.SuppressLint("StaticFieldLeak") // holds the application context only
        @Volatile private var instance: PairOfferListener? = null
        fun get(context: Context): PairOfferListener = instance ?: synchronized(this) {
            instance ?: PairOfferListener(context.applicationContext).also { instance = it }
        }
    }
}
