// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.data

import dev.orbit.shared.Device
import dev.orbit.shared.Devices
import dev.orbit.shared.Scene
import dev.orbit.shared.Transport
import kotlinx.serialization.Serializable

/**
 * Everything the phone UI and widgets show. [devices] is merged and sorted (PROTOCOL 3/8) and includes
 * phone-hidden devices with `hidden = true` (use [visible] for lists). Counts cover non-hidden, non-accessory devices.
 */
@Serializable
data class OrbitState(
    val devices: List<Device> = emptyList(),
    /** This phone's id ("android-…"); its own row has source "self". */
    val selfId: String = "",
    val syncing: Boolean = false,
    /** RFC3339 of the last completed refresh. */
    val lastSyncAt: String? = null,
    /** agentId → problem ("Timed out", "Wrong network key", …) from the last refresh. */
    val agentErrors: Map<String, String> = emptyMap(),
    val onlineCount: Int = 0,
    val totalCount: Int = 0,
    /** v1.4 scenes from the home agent's `GET /api/scenes` (kept on errors). */
    val scenes: List<Scene> = emptyList(),
    /** agentId → transport of the last request that reached it (PROTOCOL 20.4; the card shows LAN / Bluetooth). */
    val via: Map<String, Transport> = emptyMap(),
) {
    val visible: List<Device> get() = devices.filter { !it.hidden }
    val hiddenDevices: List<Device> get() = devices.filter { it.hidden }
    val self: Device? get() = devices.firstOrNull { it.id == selfId }
    val hasAgents: Boolean get() = devices.any { it.agent }

    fun device(id: String): Device? = devices.firstOrNull { it.id == id }
    fun scene(id: String): Scene? = scenes.firstOrNull { it.id == id }
    fun children(parentId: String): List<Device> = Devices.childrenOf(devices, parentId)
    fun parentName(d: Device): String? = d.parentId?.let { device(it)?.name }

    /** Widget rows: [ids] in order (missing ones skipped); empty → all visible devices. */
    fun widgetDevices(ids: List<String>): List<Device> =
        if (ids.isEmpty()) visible else ids.mapNotNull { id -> device(id)?.takeIf { !it.hidden } }

    fun withCounts(): OrbitState = Devices.countable(devices).let { c ->
        copy(onlineCount = c.count { it.online }, totalCount = c.size)
    }
}

/** Result of [OrbitRepository.runAction] and the pairing calls; [message] is ready to toast. */
data class ActionOutcome(
    val ok: Boolean,
    val message: String,
    /** Sent through a PC to another phone (PHONE-LINK 1): the real outcome arrives later as an action event. */
    val pending: Boolean = false,
)

/** [OrbitRepository.runQuick]: [undo] = devices that got a delayed shutdown/restart (send `cancel` to undo). */
data class QuickOutcome(val ok: Boolean, val message: String, val undo: List<String> = emptyList())
