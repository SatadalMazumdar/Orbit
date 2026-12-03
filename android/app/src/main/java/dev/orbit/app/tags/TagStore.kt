// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tags

import android.content.Context
import androidx.core.content.edit
import dev.orbit.app.R
import dev.orbit.shared.Tags
import dev.orbit.shared.decodeJsonOrNull
import dev.orbit.shared.encodeJson
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.serialization.Serializable

/** Icon choices for a tag (shown on this phone; other devices show the generic tag icon). */
enum class TagIcon(val key: String, val label: String, val res: Int) {
    TAG("tag", "Tag", R.drawable.ic_tag),
    KEYS("keys", "Keys", R.drawable.ic_key),
    WALLET("wallet", "Wallet", R.drawable.ic_tag_wallet),
    BAG("bag", "Bag", R.drawable.ic_tag_bag);

    companion object {
        fun of(key: String?): TagIcon = entries.firstOrNull { it.key == key } ?: TAG
    }
}

/**
 * A tag this phone lists (docs/PHONE-LINK.md 5). [id]: "fh:<8 hex>" (Find Hub) or "bt:<MAC>" (plain Bluetooth tag,
 * associated through CompanionDeviceManager as [associationId]). The runtime fields (connected, battery, last
 * connected) are kept so a restarted process reports the last known state until the tag shows up again.
 */
@Serializable
data class Tag(
    val id: String,
    val name: String,
    val icon: String = TagIcon.TAG.key,
    val associationId: Int? = null,
    /** Beep on the tag when the phone goes out of range (Link Loss alert level high), when the tag supports it. */
    val linkLoss: Boolean = false,
    val hasLinkLoss: Boolean = false,
    val hasBattery: Boolean = false,
    val connected: Boolean = false,
    val battery: Int? = null,
    val lastConnected: String? = null,
) {
    val findHub: Boolean get() = Tags.isFindHubId(id)
}

/** Own SharedPreferences file (tags are this phone's alone; nothing here is secret). Reads are cached. */
object TagStore {
    private const val FILE = "orbit_tags"
    private const val KEY = "tags"
    private val lock = Any()
    private val _tags = MutableStateFlow<List<Tag>?>(null)

    /** Every change, for UIs that list tags. */
    fun flow(context: Context): StateFlow<List<Tag>?> = _tags.also { all(context) }

    fun all(context: Context): List<Tag> = _tags.value ?: synchronized(lock) {
        _tags.value ?: decodeJsonOrNull<List<Tag>>(prefs(context).getString(KEY, null)).orEmpty().also { _tags.value = it }
    }

    fun get(context: Context, id: String): Tag? = all(context).firstOrNull { it.id == id.removePrefix("acc:") }

    fun put(context: Context, tag: Tag) = write(context) { list -> list.filterNot { it.id == tag.id } + tag }

    /** Applies [f] to tag [id] if present; returns the new value. */
    fun update(context: Context, id: String, f: (Tag) -> Tag): Tag? {
        var out: Tag? = null
        write(context) { list -> list.map { if (it.id == id) f(it).also { n -> out = n } else it } }
        return out
    }

    fun remove(context: Context, id: String) = write(context) { list -> list.filterNot { it.id == id.removePrefix("acc:") } }

    private fun write(context: Context, f: (List<Tag>) -> List<Tag>) = synchronized(lock) {
        val next = f(all(context))
        prefs(context).edit { putString(KEY, encodeJson(next)) }
        _tags.value = next
    }

    private fun prefs(context: Context) = context.applicationContext.getSharedPreferences(FILE, Context.MODE_PRIVATE)
}
