// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.msg

import android.content.Context
import dev.orbit.shared.FolderGate
import dev.orbit.shared.FolderState
import dev.orbit.shared.OrbitJson
import dev.orbit.shared.PendingFile
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer
import java.io.File
import java.io.FileOutputStream

/**
 * The phone's [FolderGate] (PROTOCOL 43.3), kept in the app's private `files/incoming/folders.json` so files that wait
 * for a folder's Save survive the app being stopped.
 */
object FolderConsent {
    private val serializer = MapSerializer(String.serializer(), FolderState.serializer())
    private var gate: FolderGate? = null

    private fun file(context: Context) = File(File(context.filesDir, "incoming").apply { mkdirs() }, "folders.json")

    private fun load(context: Context): FolderGate = gate ?: FolderGate(
        runCatching { OrbitJson.decodeFromString(serializer, file(context).readText()).toMutableMap() }.getOrElse { mutableMapOf() },
    ).also { gate = it }

    private fun save(context: Context, g: FolderGate) {
        val f = file(context)
        val tmp = File(f.parentFile, f.name + ".tmp")
        runCatching {
            FileOutputStream(tmp).use { out ->
                out.write(OrbitJson.encodeToString(serializer, g.states).encodeToByteArray())
                out.fd.sync()
            }
            if (!tmp.renameTo(f)) tmp.delete()
        }
    }

    @Synchronized
    fun offer(context: Context, p: PendingFile): FolderGate.Step {
        val g = load(context)
        return g.offer(p, System.currentTimeMillis()).also { save(context, g) }
    }

    @Synchronized
    fun approve(context: Context, batch: String): List<PendingFile> {
        val g = load(context)
        return g.approve(batch, System.currentTimeMillis()).also { save(context, g) }
    }
}
