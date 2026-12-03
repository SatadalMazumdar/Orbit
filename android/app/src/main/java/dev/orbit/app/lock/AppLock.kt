// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.lock

import android.content.Context
import android.os.Build
import android.os.SystemClock
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_STRONG
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_WEAK
import androidx.biometric.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import androidx.biometric.BiometricPrompt
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.ProcessLifecycleOwner
import dev.orbit.app.data.SettingsData
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * "Lock Orbit" (PROTOCOL 15): BiometricPrompt with fingerprint/face or the phone's PIN when the app opens, again
 * after 1 min in the background. [needsActionAuth] covers the sub-option "Also for power actions & screen control".
 */
object AppLock {
    private const val RELOCK_MS = 60_000L

    private val _unlocked = MutableStateFlow(false)
    /** This process has been unlocked and not been in the background for more than a minute since. */
    val unlocked: StateFlow<Boolean> = _unlocked.asStateFlow()
    private var stoppedAt = 0L

    /** STRONG | DEVICE_CREDENTIAL; API 28–29 can't combine those, so WEAK there. */
    private val authenticators: Int =
        if (Build.VERSION.SDK_INT == 28 || Build.VERSION.SDK_INT == 29) BIOMETRIC_WEAK or DEVICE_CREDENTIAL
        else BIOMETRIC_STRONG or DEVICE_CREDENTIAL

    /** Main thread, once per process (OrbitApp). */
    fun init() {
        ProcessLifecycleOwner.get().lifecycle.addObserver(LifecycleEventObserver { _, e ->
            when (e) {
                Lifecycle.Event.ON_STOP -> stoppedAt = SystemClock.elapsedRealtime()
                Lifecycle.Event.ON_START ->
                    if (stoppedAt != 0L && SystemClock.elapsedRealtime() - stoppedAt > RELOCK_MS) _unlocked.value = false
                else -> Unit
            }
        })
    }

    /** A screen lock or biometric is set up (without one the lock is never applied, so nobody gets locked out). */
    fun available(context: Context): Boolean =
        BiometricManager.from(context).canAuthenticate(authenticators) == BiometricManager.BIOMETRIC_SUCCESS

    fun isLocked(context: Context, s: SettingsData): Boolean = s.appLock && !_unlocked.value && available(context)

    fun needsActionAuth(context: Context, s: SettingsData?, action: String): Boolean =
        s != null && s.appLock && s.lockActions && dev.orbit.shared.Actions.needsAuth(action) && available(context)

    /** Destructive scenes (PROTOCOL 16) are covered by the same sub-option. */
    fun needsSceneAuth(context: Context, s: SettingsData?, scene: dev.orbit.shared.Scene?): Boolean =
        s != null && s.appLock && s.lockActions && scene?.destructive == true && available(context)

    /** v2 quick actions: each target action (or the scene) under the same sub-option. */
    fun needsQuickAuth(context: Context, s: SettingsData?, q: dev.orbit.shared.QuickAction, scenes: List<dev.orbit.shared.Scene>): Boolean =
        when (q) {
            is dev.orbit.shared.QuickAction.OnDevice -> needsActionAuth(context, s, q.action)
            is dev.orbit.shared.QuickAction.AllPcs -> needsActionAuth(context, s, q.action)
            // A scene this phone hasn't loaded may be destructive: ask.
            is dev.orbit.shared.QuickAction.RunScene -> scenes.firstOrNull { it.id == q.sceneId }
                ?.let { needsSceneAuth(context, s, it) } ?: (s != null && s.appLock && s.lockActions && available(context))
            is dev.orbit.shared.QuickAction.SendClipboard -> false
        }

    /** Creates the prompt; must be called again in onCreate after a recreation so the result still arrives. */
    fun prompt(activity: FragmentActivity, onResult: (Boolean) -> Unit): BiometricPrompt =
        BiometricPrompt(activity, ContextCompat.getMainExecutor(activity), object : BiometricPrompt.AuthenticationCallback() {
            override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                _unlocked.value = true
                onResult(true)
            }
            override fun onAuthenticationError(errorCode: Int, errString: CharSequence) = onResult(false)
        })

    fun info(title: String, subtitle: String? = null): BiometricPrompt.PromptInfo =
        BiometricPrompt.PromptInfo.Builder().setTitle(title).setSubtitle(subtitle).setAllowedAuthenticators(authenticators).build()

    /** Prompts on [activity]; [onResult] true after success. */
    fun authenticate(activity: FragmentActivity, title: String, subtitle: String? = null, onResult: (Boolean) -> Unit) {
        runCatching { prompt(activity, onResult).authenticate(info(title, subtitle)) }.onFailure { onResult(false) }
    }
}
