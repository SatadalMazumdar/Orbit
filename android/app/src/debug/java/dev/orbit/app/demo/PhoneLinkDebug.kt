// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.demo

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.phonelink.PhoneHost
import dev.orbit.app.phonelink.PhoneLink
import dev.orbit.app.phonelink.PhoneStore
import dev.orbit.shared.ActionRequest
import dev.orbit.shared.PhonePairUri
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch

/*
 * DEBUG BUILDS ONLY (src/debug): drives the phone link from adb on emulators, which can't scan each other's QR.
 *
 *   adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.PhoneLinkDebugReceiver --es op setup     # Home network + control on
 *   adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.PhoneLinkDebugReceiver --es op code      # logs the pairing URI
 *   adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.PhoneLinkDebugReceiver --es op pair --es uri '<uri>' --es lan 10.0.2.2
 *   adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.PhoneLinkDebugReceiver --es op act --es action sound_mode --es mode vibrate
 *   adb shell am broadcast -n dev.orbit/dev.orbit.app.demo.PhoneLinkDebugReceiver --es op state     # logs paired phones + rows
 *
 * `lan` replaces the code's addresses (emulators reach each other only through the host's port redirect). Output goes to
 * logcat tag OrbitPhoneLinkDebug.
 */
class PhoneLinkDebugReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val pending = goAsync()
        val app = context.applicationContext
        CoroutineScope(Dispatchers.IO).launch {
            try {
                run(app, intent)
            } catch (e: Exception) {
                Log.w(TAG, "failed: $e")
            } finally {
                pending.finish()
            }
        }
    }

    private suspend fun run(app: Context, i: Intent) {
        val store = PhoneStore.get(app)
        when (i.getStringExtra("op")) {
            "setup" -> {
                i.getStringExtra("name")?.let { OrbitSettings.get(app).setPhoneName(it) }
                OrbitSettings.get(app).setLanEnabled(true)
                OrbitSettings.get(app).setOnboardingDone(true)
                store.setControl(true)
                store.setShareLocation(true)
                PhoneHost.get(app).debugLoopback = i.getStringExtra("loopback") == "1"
                PhoneHost.get(app).kick()
                Log.i(TAG, "setup done; listening=${PhoneHost.get(app).listening.value}")
            }
            "code" -> {
                val (info, err) = PhoneHost.get(app).startPairing()
                Log.i(TAG, "code: ${info?.let { PhonePairUri.build(it) } ?: err}; listening=${PhoneHost.get(app).listening.value}")
            }
            "pair" -> {
                var info = PhonePairUri.parse(i.getStringExtra("uri").orEmpty()) ?: return Log.i(TAG, "pair: bad uri").let { }
                i.getStringExtra("lan")?.let { info = info.copy(tsIp = "", lanIps = listOf(it)) }
                i.getStringExtra("port")?.toIntOrNull()?.let { info = info.copy(port = it) }
                val r = PhoneLink.get(app).pair(info)
                Log.i(TAG, "pair: ${r.ok} ${r.message}")
                OrbitRepository.get(app).refresh(manual = true)
            }
            "state" -> {
                OrbitRepository.get(app).refresh(manual = true)
                val st = OrbitRepository.get(app).state.value
                for (p in store.value.phones) {
                    val d = st.device(p.id)
                    Log.i(TAG, "phone ${p.name} ${p.id} lan=${p.lanIps} ts=${p.tsIp} trust=${p.trust} err=${PhoneLink.get(app).errors.value[p.id]}" +
                        " row: online=${d?.online} caps=${d?.caps} sound=${d?.soundMode} dnd=${d?.dnd} torch=${d?.torch} vol=${d?.volume} loc=${d?.location}")
                }
                Log.i(TAG, "listening=${PhoneHost.get(app).listening.value}")
            }
        }
    }

    private companion object {
        const val TAG = "OrbitPhoneLinkDebug"
    }
}
