// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.msg

import android.content.Context
import dev.orbit.shared.decodeJsonOrNull
import dev.orbit.shared.encodeJson
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.Serializable
import java.io.File

/**
 * What other devices sent to this phone (links, texts, clipboard, files, alerts, mirrored notifications), newest
 * first, for the Messages tab, Home's unread strip and the Notifications list (Settings, PROTOCOL 33). Notifications
 * still get posted as before unless "In Orbit only" keeps them here. Mirrored notifications stay in memory only; the
 * rest is kept in the app's private files (last [MAX]).
 */
object Inbox {
    const val LINK = "link"
    const val TEXT = "text"
    const val CLIP = "clip"
    const val FILE = "file"
    const val ALERT = "alert"
    const val NOTIFICATION = "notification"

    private const val MAX = 60
    private const val FILE_NAME = "inbox.json"

    /**
     * [from] display name, [fromId] the sender's device id (Reply); [uri]: our saved copy of a received file, only when
     * it may be opened directly; [time] epoch ms. [app]: the sending app's name, [appKey] its key in the pop-up
     * allowlist ([dev.orbit.shared.OtherDevicePopups.key]), for notifications and app-like alerts.
     */
    @Serializable
    data class Item(
        val id: String, val kind: String, val from: String, val title: String, val text: String = "",
        val url: String? = null, val uri: String? = null, val mime: String? = null, val time: Long = System.currentTimeMillis(),
        val fromId: String? = null, val app: String? = null, val appKey: String? = null,
    )

    private val _items = MutableStateFlow<List<Item>>(emptyList())
    val items: StateFlow<List<Item>> = _items.asStateFlow()
    private var loaded = false

    @Synchronized
    fun load(context: Context) {
        if (loaded) return
        loaded = true
        val stored = decodeJsonOrNull<List<Item>>(runCatching { File(context.filesDir, FILE_NAME).readText() }.getOrNull()).orEmpty()
        _items.value = (_items.value + stored).distinctBy { it.id }.sortedByDescending { it.time }.take(MAX)
    }

    @Synchronized
    fun add(context: Context, item: Item) {
        load(context)
        _items.value = (listOf(item.copy(title = item.title.take(300), text = item.text.take(2000))) + _items.value.filterNot { it.id == item.id }).take(MAX)
        save(context)
    }

    @Synchronized
    fun remove(context: Context, id: String) {
        _items.value = _items.value.filterNot { it.id == id }
        save(context)
    }

    @Synchronized
    fun clear(context: Context) {
        _items.value = emptyList()
        save(context)
    }

    /** Drops every item of these [kinds] ("Clear all" of the Notifications list). */
    @Synchronized
    fun clear(context: Context, kinds: Set<String>) {
        load(context)
        _items.value = _items.value.filterNot { it.kind in kinds }
        save(context)
    }

    private fun save(context: Context) {
        runCatching {
            val tmp = File(context.filesDir, "$FILE_NAME.tmp")
            tmp.writeText(encodeJson(_items.value.filter { it.kind != NOTIFICATION }))
            tmp.renameTo(File(context.filesDir, FILE_NAME))
        }
    }
}
