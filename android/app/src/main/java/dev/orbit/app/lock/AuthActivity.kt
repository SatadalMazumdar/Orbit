// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.lock

import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.widget.Toast
import androidx.core.net.toUri
import androidx.fragment.app.FragmentActivity
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.ui.ScreenActivity
import dev.orbit.shared.Actions
import dev.orbit.shared.Scenes
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Small transparent auth step for power actions & screen control started outside the app UI (widgets,
 * notifications) when "Lock Orbit → Also for power actions & screen control" is on. The prompt doubles as the
 * destructive-action confirmation; on success the action runs (or the viewer opens) and the result is toasted.
 */
class AuthActivity : FragmentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val deviceId = intent.getStringExtra(EXTRA_DEVICE)
        val action = intent.getStringExtra(EXTRA_ACTION)
        if (deviceId == null || action == null) return finish()
        val cached = OrbitRepository.cachedState(this)
        val title = when {
            action == PC_SHOT -> dev.orbit.app.quick.PcShotRunner.confirmText(cached.device(deviceId)?.name ?: "this PC")
            Scenes.isSceneAction(action) -> "Run ${cached.scene(Scenes.idOf(action))?.label ?: "scene"}?"
            else -> Actions.confirmText(action, cached.device(deviceId)?.name ?: "this device")
        }
        // Re-created after a rotation: the prompt fragment survives and needs a callback again.
        val prompt = AppLock.prompt(this) { ok ->
            if (ok) run(deviceId, action)
            finish()
        }
        if (savedInstanceState == null) {
            runCatching { prompt.authenticate(AppLock.info(title, "Confirm it's you")) }
                .onFailure { finish() }
        }
    }

    private fun run(deviceId: String, action: String) {
        if (action == PC_SHOT) {
            val d = OrbitRepository.cachedState(this).device(deviceId)
            dev.orbit.app.quick.PcShotRunner.grab(this, dev.orbit.shared.PcShots.Pc(deviceId, d?.name ?: "PC", d?.online == true))
            return
        }
        if (Actions.isScreen(action)) {
            startActivity(ScreenActivity.intent(this, deviceId, touchpad = action == Actions.TOUCHPAD))
            return
        }
        val app = applicationContext
        scope.launch {
            val repo = OrbitRepository.get(app)
            val r = if (Scenes.isSceneAction(action)) repo.runScene(Scenes.idOf(action)) else repo.runAction(deviceId, action)
            withContext(Dispatchers.Main) { Toast.makeText(app, r.message, Toast.LENGTH_SHORT).show() }
        }
    }

    companion object {
        private const val EXTRA_DEVICE = "deviceId"
        private const val EXTRA_ACTION = "action"
        /** PROTOCOL 31.2 grab of [EXTRA_DEVICE]'s screen from the "Screenshot PC" tile / picker (never a PC action id). */
        const val PC_SHOT = "orbit:pc_shot"
        private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

        fun intent(context: Context, deviceId: String, action: String): Intent =
            Intent(context, AuthActivity::class.java)
                .putExtra(EXTRA_DEVICE, deviceId).putExtra(EXTRA_ACTION, action)
                .setData("orbit-auth://$action/${deviceId.hashCode()}".toUri()) // distinct PendingIntents per button
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
}
