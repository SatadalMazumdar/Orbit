// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.notify

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import dev.orbit.app.find.AccessoryRinger
import dev.orbit.app.find.LastSeen
import dev.orbit.app.find.Ringer
import dev.orbit.app.msg.FileSaver
import dev.orbit.app.tel.RemoteCalls
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/**
 * Notification buttons (not exported): Stop ringing, stop the earbuds tone, "They're with me", other phone's call,
 * other devices' media controls and its Snooze 1 h, Ignore on a PC's pair offer.
 */
class ActionReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        when (intent.action) {
            STOP_RING -> Ringer.stop(context)
            // docs/NOTES.md 6 "calls": Dismiss on an agent's call notification (tells the PC: it ends on every device).
            AGENT_CALL_DISMISS -> {
                val app = context.applicationContext
                val pending = goAsync()
                scope.launch {
                    try { dev.orbit.app.agent.AgentCallCenter.dismiss(app) } finally { pending.finish() }
                }
            }
            // Mute on an agent's ringing call: this phone stops ringing, the call stays open.
            AGENT_CALL_SILENCE -> dev.orbit.app.agent.AgentCallCenter.silence(context)
            STOP_ACCESSORY_RING -> AccessoryRinger.stopTone(context)
            // PROTOCOL 32: answered here, cleared on every device
            LB_DISMISS -> intent.getStringExtra(EXTRA_ID)?.let { dev.orbit.app.find.LeftBehindAlert.dismiss(context, it) }
            LB_SNOOZE -> dev.orbit.app.find.LeftBehindAlert.snoozeAll(context)
            WITH_ME -> {
                val id = intent.getStringExtra(EXTRA_ID) ?: return
                val app = context.applicationContext
                val pending = goAsync()
                scope.launch {
                    try { LastSeen.mute(app, id) } finally { pending.finish() }
                }
            }
            SAVE_FILE -> {
                val id = intent.getStringExtra(EXTRA_ID) ?: return
                val via = intent.getStringExtra(EXTRA_TO) ?: return
                val size = intent.getStringExtra(EXTRA_SIZE)?.toLongOrNull() ?: return
                val name = intent.getStringExtra(EXTRA_NAME) ?: "file"
                val from = intent.getStringExtra(EXTRA_FROM).orEmpty()
                val tag = intent.getStringExtra(EXTRA_TAG) ?: "file:$id"
                val app = context.applicationContext
                val share = intent.getStringExtra(EXTRA_SHARE)?.let { runCatching { dev.orbit.shared.OrbitJson.decodeFromString(dev.orbit.shared.ShareBody.serializer(), it) }.getOrNull() }
                // Outlives the receiver: big downloads take longer than goAsync allows.
                scope.launch { runCatching { FileSaver.download(app, via, id, name, size, from, tag, share) } }
            }
            CANCEL_TRANSFER -> intent.getStringExtra(EXTRA_TAG)?.let { FileSaver.cancel(it) } // PROTOCOL 43
            SAVE_FOLDER -> { // PROTOCOL 43.3: one Save for a big folder send
                val batch = intent.getStringExtra(EXTRA_ID) ?: return
                val from = intent.getStringExtra(EXTRA_FROM).orEmpty()
                val name = intent.getStringExtra(EXTRA_NAME) ?: "folder"
                val app = context.applicationContext
                scope.launch { runCatching { FileSaver.saveFolder(app, batch, from, name) } }
            }
            COPY_IMAGE -> {
                // PROTOCOL 31.1 "Copy": only our own saved screenshot (a MediaStore image or our FileProvider file).
                val uri = intent.getStringExtra(EXTRA_ID)?.let { android.net.Uri.parse(it) } ?: return
                val own = uri.scheme == "content" && (uri.authority == android.provider.MediaStore.AUTHORITY ||
                    uri.authority == "${context.packageName}.files")
                if (own) {
                    val app = context.applicationContext
                    val tag = intent.getStringExtra(EXTRA_TAG)
                    val pending = goAsync()
                    scope.launch {
                        try {
                            val ok = dev.orbit.app.medialink.PcShotSaver.copy(app, uri, tag)
                            // Android 13+ confirms a copy itself.
                            if (!ok || android.os.Build.VERSION.SDK_INT < 33) kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.Main) {
                                android.widget.Toast.makeText(app, if (ok) "Screenshot copied" else "Couldn't copy the screenshot", android.widget.Toast.LENGTH_SHORT).show()
                            }
                        } finally { pending.finish() }
                    }
                }
            }
            OTHER_MEDIA -> {
                val device = intent.getStringExtra(EXTRA_ID) ?: return
                val action = intent.getStringExtra(EXTRA_ACTION) ?: return
                val app = context.applicationContext
                val pending = goAsync()
                scope.launch {
                    try { dev.orbit.app.media.OtherMedia.control(app, device, action) } finally { pending.finish() }
                }
            }
            OTHER_MEDIA_SNOOZE -> {
                val app = context.applicationContext
                val pending = goAsync()
                scope.launch {
                    try { dev.orbit.app.media.OtherMedia.snooze(app) } finally { pending.finish() }
                }
            }
            // ONBOARDING 3: "Ignore" on a PC's pair offer (that PC is refused for 60 s)
            PAIR_OFFER_IGNORE -> intent.getStringExtra(EXTRA_ID)?.toLongOrNull()?.let {
                dev.orbit.app.phonelink.PairOfferListener.get(context).answer(it, pair = false)
            }
            CALL_ACTION -> {
                val to = intent.getStringExtra(EXTRA_TO) ?: return
                val action = intent.getStringExtra(EXTRA_ACTION) ?: return
                val name = intent.getStringExtra(EXTRA_NAME).orEmpty()
                val call = intent.getStringExtra(EXTRA_CALL)
                val app = context.applicationContext
                val pending = goAsync()
                scope.launch {
                    try { RemoteCalls.act(app, to, name, call, action) } finally { pending.finish() }
                }
            }
        }
    }

    companion object {
        const val STOP_RING = "dev.orbit.STOP_RING"
        const val AGENT_CALL_DISMISS = "dev.orbit.AGENT_CALL_DISMISS"
        const val AGENT_CALL_SILENCE = "dev.orbit.AGENT_CALL_SILENCE"
        const val STOP_ACCESSORY_RING = "dev.orbit.STOP_ACCESSORY_RING"
        const val WITH_ME = "dev.orbit.WITH_ME"
        const val LB_DISMISS = "dev.orbit.LB_DISMISS"
        const val LB_SNOOZE = "dev.orbit.LB_SNOOZE"
        const val CALL_ACTION = "dev.orbit.CALL_ACTION"
        const val SAVE_FILE = "dev.orbit.SAVE_FILE"
        const val CANCEL_TRANSFER = "dev.orbit.CANCEL_TRANSFER"
        const val SAVE_FOLDER = "dev.orbit.SAVE_FOLDER"
        const val COPY_IMAGE = "dev.orbit.COPY_IMAGE"
        const val OTHER_MEDIA = "dev.orbit.OTHER_MEDIA"
        const val OTHER_MEDIA_SNOOZE = "dev.orbit.OTHER_MEDIA_SNOOZE"
        const val PAIR_OFFER_IGNORE = "dev.orbit.PAIR_OFFER_IGNORE"
        const val EXTRA_SIZE = "size"
        const val EXTRA_FROM = "from"
        const val EXTRA_TAG = "tag"
        const val EXTRA_SHARE = "share"
        const val EXTRA_ID = "id"
        const val EXTRA_TO = "to"
        const val EXTRA_NAME = "name"
        const val EXTRA_CALL = "call"
        const val EXTRA_ACTION = "action"
        private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    }
}
