// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tags

import android.content.Context
import dev.orbit.app.data.OrbitSettings
import dev.orbit.shared.Accessory
import dev.orbit.shared.Actions
import dev.orbit.shared.Battery
import dev.orbit.shared.Device
import dev.orbit.shared.Kinds
import dev.orbit.shared.TagGatt
import dev.orbit.shared.Tags
import java.security.SecureRandom

/**
 * This phone's tags as accessories (docs/PHONE-LINK.md 5): what the phone reports to PCs, how its own tiles look,
 * adding and removing. Find Hub tags: kind tag, source "findhub", never connected (no battery, no left-behind).
 * Plain tags: kind tag, battery while connected, ring while connected.
 */
object OwnTags {
    private val random = SecureRandom()

    /** Accessories for the Report; also (re)arms the background links. */
    fun accessories(context: Context): List<Accessory> {
        TagLink.watchAll(context)
        return TagStore.all(context).map { t ->
            if (t.findHub) Accessory(id = t.id, name = t.name, kind = Kinds.TAG, source = Tags.SOURCE_FIND_HUB)
            else Accessory(
                id = t.id, name = t.name, kind = Kinds.TAG, connected = t.connected,
                battery = t.battery?.takeIf { t.connected }?.let { Battery(level = it) },
                lastConnected = t.lastConnected, ring = t.connected,
            )
        }
    }

    /** [d] (built by the repository from [acc]) with the tag's actions and caps. Non-tags pass through. */
    fun decorate(acc: Accessory, d: Device): Device = when {
        acc.source == Tags.SOURCE_FIND_HUB ->
            d.copy(online = false, actions = emptyList(), caps = listOf(Tags.CAP_FIND_HUB), primary = Tags.ACTION_FIND)
        acc.kind == Kinds.TAG && acc.ring == true ->
            d.copy(actions = listOf(Actions.RING, Actions.RING_STOP), caps = listOf("ring"), primary = Actions.RING)
        else -> d
    }

    fun isTag(context: Context, d: Device): Boolean = d.isAccessory && TagStore.get(context, d.id) != null
    fun isPlainTag(context: Context, accessoryId: String): Boolean = TagStore.get(context, accessoryId)?.findHub == false

    /** The icon picked for one of this phone's tags, null for anything else. */
    fun iconOf(context: Context, d: Device): Int? = TagStore.get(context, d.id)?.let { TagIcon.of(it.icon).res }

    fun addFindHub(context: Context, name: String, icon: TagIcon): Tag {
        val hex = ByteArray(4).also(random::nextBytes).joinToString("") { "%02x".format(it) }
        return Tag(id = Tags.findHubId(hex), name = name.trim().take(40), icon = icon.key).also { TagStore.put(context, it) }
    }

    /** A verified plain tag; [leftBehind] turns the phone's left-behind alert on for it (off by default for tags). */
    suspend fun addPlain(context: Context, p: TagSetup.Checked, name: String, icon: TagIcon, linkLoss: Boolean, leftBehind: Boolean): Tag {
        val id = TagGatt.accessoryId(p.picked.mac) ?: error("bad address")
        val tag = Tag(
            id = id, name = name.trim().take(40).ifBlank { "Tag" }, icon = icon.key, associationId = p.picked.associationId,
            linkLoss = linkLoss && p.features.linkLoss, hasLinkLoss = p.features.linkLoss, hasBattery = p.features.battery,
            battery = p.battery,
        )
        TagStore.put(context, tag)
        if (leftBehind) OrbitSettings.get(context).setLeftBehind(id, true)
        TagPairing.observe(context, p.picked.mac)
        TagLink.watch(context, id)
        return tag
    }

    /** Removes one of this phone's tags (association, links, stored state). */
    suspend fun remove(context: Context, id: String) {
        val tag = TagStore.get(context, id) ?: return
        TagLink.forget(context, tag.id)
        TagGatt.macOf(tag.id)?.let { TagPairing.disassociate(context, it, tag.associationId) }
        TagStore.remove(context, tag.id)
        OrbitSettings.get(context).setHidden("acc:${tag.id}", false)
    }
}
