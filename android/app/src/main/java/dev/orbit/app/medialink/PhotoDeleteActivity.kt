// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.medialink

import android.app.KeyguardManager
import android.os.Build
import android.os.Bundle
import android.provider.MediaStore
import androidx.activity.ComponentActivity
import androidx.activity.result.IntentSenderRequest
import androidx.activity.result.contract.ActivityResultContracts
import dev.orbit.app.data.LiveEvents
import dev.orbit.app.notify.Notifier
import dev.orbit.app.tel.TelConsent
import dev.orbit.shared.Photos
import dev.orbit.shared.PhotosReply

/**
 * PROTOCOL 45.4: a PC asked to delete photos. Opened from the "<PC> wants to delete …" full-screen notification
 * ([TelConsent.ask]); shows Android's own confirmation at once (MediaStore.createTrashRequest, Android 11+: the
 * photos go to the phone's trash, where they stay 30 days). Whatever the user decides is posted back to the PC: the
 * ids that are gone now, or "Not deleted". An expired request (2 min) is refused without asking. Not exported.
 *
 * Never while the phone is locked: this (empty, see-through) window may show over the lock screen only so it can ask
 * Android to unlock first (requestDismissKeyguard); the confirmation opens after the user unlocked, and a cancelled
 * unlock answers "Unlock the phone to delete".
 */
class PhotoDeleteActivity : ComponentActivity() {
    private var pcId = ""
    private var req = ""
    private var ids: List<String> = emptyList()
    private var answered = false

    private val confirm = registerForActivityResult(ActivityResultContracts.StartIntentSenderForResult()) { r ->
        val app = applicationContext
        val asked = ids
        val ok = r.resultCode == RESULT_OK
        answer {
            val left = PhonePhotos.present(app.contentResolver, asked)
            val gone = asked.filter { it !in left }
            if (ok || gone.isNotEmpty()) PhotosReply(deleted = gone) else PhotosReply(error = "Not deleted on the phone", status = 409)
        }
        finish()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.decorView.filterTouchesWhenObscured = true
        val i = intent
        pcId = i.getStringExtra(EXTRA_PC).orEmpty()
        req = i.getStringExtra(EXTRA_REQ).orEmpty()
        ids = i.getStringArrayListExtra(EXTRA_IDS).orEmpty().filter { Photos.validId(it) }.take(Photos.MAX_DELETE)
        answered = savedInstanceState?.getBoolean(STATE_ANSWERED) ?: false
        val tag = i.getStringExtra(TelConsent.EXTRA_TAG)
        tag?.let { Notifier.cancel(this, it, Notifier.ID_ITEM) }
        LiveEvents.removeConsent(tag)
        if (savedInstanceState != null) return // the system dialog is (still) up; its result comes to [confirm]
        if (pcId.isEmpty() || req.isEmpty() || ids.isEmpty() || Build.VERSION.SDK_INT < 30) { answered = true; return finish() }
        if (TelConsent.expired(i.getLongExtra(TelConsent.EXTRA_AT, 0L))) {
            answer { PhotosReply(error = "The request expired on the phone", status = 409) }
            return finish()
        }
        val km = getSystemService(KeyguardManager::class.java)
        if (km != null && km.isKeyguardLocked) {
            setShowWhenLocked(true) // nothing to see here; needed to ask for the unlock
            km.requestDismissKeyguard(this, object : KeyguardManager.KeyguardDismissCallback() {
                override fun onDismissSucceeded() { if (!km.isKeyguardLocked) confirmNow() else refuseLocked() }
                override fun onDismissCancelled() = refuseLocked()
                override fun onDismissError() = refuseLocked()
            })
            return
        }
        confirmNow()
    }

    private fun refuseLocked() {
        answer { PhotosReply(error = "Not deleted: unlock the phone to delete", status = 409) }
        finish()
    }

    /** The phone is unlocked: Android's own trash confirmation. */
    private fun confirmNow() {
        if (isFinishing) return
        setShowWhenLocked(false)
        val app = applicationContext
        val present = PhonePhotos.present(app.contentResolver, ids)
        if (present.isEmpty()) {
            answer { PhotosReply(deleted = ids) } // already gone
            return finish()
        }
        val pi = runCatching { MediaStore.createTrashRequest(contentResolver, PhonePhotos.uris(ids.filter { it in present }), true) }.getOrNull()
        if (pi == null) {
            answer { PhotosReply(error = "Android didn't allow deleting them", status = 409) }
            return finish()
        }
        confirm.launch(IntentSenderRequest.Builder(pi.intentSender).build())
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putBoolean(STATE_ANSWERED, answered)
    }

    private fun answer(make: () -> PhotosReply) {
        if (answered) return
        answered = true
        val app = applicationContext
        val pc = pcId
        val r = req
        PhonePhotos.launch { PhonePhotos.reply(app, pc, r, make()) }
    }

    companion object {
        const val EXTRA_PC = "pc"
        const val EXTRA_REQ = "req"
        const val EXTRA_IDS = "ids"
        private const val STATE_ANSWERED = "answered"
    }
}
