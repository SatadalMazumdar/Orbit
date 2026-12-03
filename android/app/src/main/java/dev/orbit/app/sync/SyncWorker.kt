// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.sync

import android.content.Context
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import dev.orbit.app.data.OrbitRepository
import dev.orbit.app.service.OrbitService
import java.util.concurrent.TimeUnit

/** Background refresh (PROTOCOL 8): every 15 min with a network, plus on-demand one-shots. */
class SyncWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        OrbitRepository.get(applicationContext).refresh(manual = inputData.getBoolean(KEY_MANUAL, false))
        OrbitService.ensureRunning(applicationContext) // restart after the system killed it (when a start is allowed)
        // Orbit Notes (docs/NOTES.md 4): waiting edits go out and the offline copy catches up, once Notes is in use.
        dev.orbit.app.notes.NotesVault.get(applicationContext).background()
        return Result.success()
    }

    companion object {
        private const val PERIODIC = "orbit-sync"
        private const val NOW = "orbit-refresh-now"
        private const val KEY_MANUAL = "manual"
        private val connected = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()

        /** Idempotent; call on app start. */
        fun schedule(context: Context) {
            val req = PeriodicWorkRequestBuilder<SyncWorker>(15, TimeUnit.MINUTES).setConstraints(connected).build()
            WorkManager.getInstance(context).enqueueUniquePeriodicWork(PERIODIC, ExistingPeriodicWorkPolicy.UPDATE, req)
        }

        /** One refresh as soon as a network is available (survives the caller, e.g. a widget tap). */
        fun refreshNow(context: Context) {
            val req = OneTimeWorkRequestBuilder<SyncWorker>()
                .setConstraints(connected)
                .setInputData(androidx.work.workDataOf(KEY_MANUAL to true))
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork(NOW, ExistingWorkPolicy.KEEP, req)
        }
    }
}
