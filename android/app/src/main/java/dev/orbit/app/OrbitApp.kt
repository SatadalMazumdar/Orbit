// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app

import android.app.Application
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.data.OrbitSettings
import dev.orbit.app.lock.AppLock
import dev.orbit.app.notify.Notifier
import dev.orbit.app.share.ClipSync
import dev.orbit.app.sync.SyncWorker
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

class OrbitApp : Application() {
    override fun onCreate() {
        super.onCreate()
        dev.orbit.shared.OrbitApi.onNetworkError = { where, e ->
            android.util.Log.w("OrbitNet", "$where: ${e.javaClass.name}: ${e.message}" + (e.cause?.let { " (cause ${it.javaClass.name}: ${it.message})" } ?: ""))
        }
        Notifier.createChannels(this)
        dev.orbit.app.agent.AgentCallCenter.channels(this) // docs/NOTES.md 6 "calls"
        SyncWorker.schedule(this)
        ClipSync.register(this)
        dev.orbit.app.share.ClipImageSync.clearCache(this) // PROTOCOL 41: no received image outlives the process
        AppLock.init()
        dev.orbit.app.medialink.EchoGuard.recover(this) // PROTOCOL 29.2: a crash while "Play on PC speakers" muted this phone
        // docs/SYNC.md: Do Not Disturb listener + sync flags, and the "media on other devices" notification.
        dev.orbit.app.sync.DeviceSync.start(this)
        dev.orbit.app.media.OtherMedia.start(this)
        dev.orbit.app.find.LeftBehindAlert.init(this) // PROTOCOL 32
        // --- calendar/timers/focus (PROTOCOL 25) ---
        dev.orbit.app.calendar.PhoneCalendar.start(this)
        dev.orbit.app.timers.PhoneFocus.check(this) // a focus session past 4 h ends (restores what it changed)
        // PROTOCOL 29.5: "Send new screenshots to <PC>" (observer only while on and allowed)
        dev.orbit.app.medialink.ScreenshotWatcher.start(this)
        CoroutineScope(SupervisorJob() + Dispatchers.IO).launch {
            // Security v2: the shared network key is gone; agents paired with it must be paired again.
            runCatching { OrbitSettings.get(this@OrbitApp).migrateV2() }
            // v3: modules the user had set up in v2 stay on; a fresh install starts with calls/notifications off.
            runCatching { OrbitRepository.get(this@OrbitApp).migrateModules() }
        }
        // v3 live state (docs/V3-API.md 1): the PCs' event streams run while any Orbit window is visible.
        ProcessLifecycleOwner.get().lifecycle.addObserver(object : DefaultLifecycleObserver {
            override fun onStart(owner: LifecycleOwner) = OrbitRepository.get(this@OrbitApp).startLive()
            override fun onStop(owner: LifecycleOwner) = OrbitRepository.get(this@OrbitApp).stopLive()
        })
    }
}
