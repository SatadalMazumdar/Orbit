// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.time.Instant

/** Device list helpers shared by the phone UI and widgets: PROTOCOL 3 ordering and merging. */
object Devices {
    /**
     * PROTOCOL order: self, agents, phones/tablets, watches, other accessories, servers, others; online first, then
     * name. Accessories whose parent is in the list follow it directly (watches first). [selfId] null → the device
     * with source "self" is self.
     */
    fun sorted(devices: List<Device>, selfId: String? = null): List<Device> {
        val (children, top) = splitNested(devices)
        val byParent = children.groupBy { it.parentId }
        val topSorted = top.sortedWith(compareBy<Device> { group(it, selfId) }.then(byOnlineThenName))
        val childOrder = compareBy<Device> { if (it.kind == Kinds.WATCH) 0 else 1 }.then(byOnlineThenName)
        return buildList {
            for (d in topSorted) {
                add(d)
                byParent[d.id]?.sortedWith(childOrder)?.let { addAll(it) }
            }
        }
    }

    /**
     * (nested, top) of [devices]: a device nests only under a parent in the list that is itself top-level. Parent
     * loops (two accessories naming each other) and chains show the would-be children top-level instead of losing them.
     */
    fun splitNested(devices: List<Device>): Pair<List<Device>, List<Device>> {
        val ids = devices.mapTo(HashSet()) { it.id }
        val wantsParent = { d: Device -> d.parentId != null && d.parentId in ids && d.parentId != d.id }
        val rootIds = devices.filterNot(wantsParent).mapTo(HashSet()) { it.id }
        return devices.partition { wantsParent(it) && it.parentId in rootIds }
    }

    private val byOnlineThenName: Comparator<Device> =
        compareBy<Device>({ !it.online }, { it.name.lowercase() }, { it.id })

    private fun group(d: Device, selfId: String?): Int = when {
        if (selfId != null) d.id == selfId else d.isSelf -> 0
        d.agent -> 1
        d.isAccessory -> if (d.kind == Kinds.WATCH) 3 else 4
        d.kind == Kinds.PHONE || d.kind == Kinds.TABLET -> 2
        d.kind == Kinds.WATCH -> 3
        d.kind == Kinds.SERVER -> 5
        else -> 6
    }

    /**
     * Merges device lists by id: the newest [Device.updatedAt] wins; for accessories a connected one beats a
     * disconnected one first (same accessory paired to several hosts).
     */
    fun mergeNewest(lists: List<List<Device>>): List<Device> {
        val out = LinkedHashMap<String, Device>()
        for (d in lists.flatten()) {
            val cur = out[d.id]
            if (cur == null || newer(d, cur)) out[d.id] = d
        }
        return out.values.toList()
    }

    private fun newer(a: Device, b: Device): Boolean {
        if (a.isAccessory && b.isAccessory && (a.connected == true) != (b.connected == true)) return a.connected == true
        return (a.updatedAtInstant ?: Instant.MIN) > (b.updatedAtInstant ?: Instant.MIN)
    }

    /** One successful `GET /api/devices` reply; [latencyMs] = phone → that agent round trip (observer latency). */
    data class AgentReply(val selfId: String, val devices: List<Device>, val latencyMs: Int? = null)

    /**
     * The phone's merged list (PROTOCOL 8): agent replies merged by newest updatedAt; the own phone [self] and
     * its [ownAccessories] always live (a remote copy of an accessory wins only when it is connected and ours is
     * not); agents' "self" rows become "agent"; phone-measured latency for agents it reached; [knownAgents]
     * placeholders (offline, optional note) for configured agents nobody listed — reusing their [previous] row;
     * with agents configured but no reply at all, every [previous] non-own device is kept as offline. [extras] are the user's own
     * "other devices". [hiddenIds] are phone-local hides. Result is sorted with [sorted].
     */
    fun mergeForPhone(
        self: Device,
        ownAccessories: List<Device>,
        replies: List<AgentReply>,
        knownAgents: List<Device> = emptyList(),
        extras: List<Device> = emptyList(),
        previous: List<Device> = emptyList(),
        hiddenIds: Set<String> = emptySet(),
    ): List<Device> {
        val phoneId = self.id
        val ownIp = self.network?.tailscaleIp ?: self.host
        val remote = mergeNewest(replies.map { it.devices })
        val agentView = remote.firstOrNull { it.id == phoneId }
        val latency = replies.mapNotNull { r -> r.latencyMs?.let { r.selfId to it } }.toMap()
        var merged = remote
            .filterNot { it.id == phoneId || it.parentId == phoneId || (ownIp != null && !it.agent && !it.isAccessory && it.host == ownIp) }
            .map { d ->
                val src = if (d.source == "self") asPeer(d) else d
                latency[d.id]?.let { ms -> src.copy(network = src.network?.copy(latencyMs = ms)) } ?: src
            }
        val remoteById = merged.associateBy { it.id }
        val own = ownAccessories.filter { o -> o.connected == true || remoteById[o.id]?.connected != true }
        val ownIds = own.mapTo(HashSet()) { it.id }
        merged = merged.filterNot { it.id in ownIds }

        val present = merged.mapTo(HashSet()) { it.id }
        val prevById = previous.associateBy { it.id }
        val knownIds = knownAgents.mapTo(HashSet()) { it.id }
        val carried = buildList {
            if (replies.isEmpty() && knownAgents.isNotEmpty()) previous.filter {
                it.id != phoneId && it.parentId != phoneId && it.id !in knownIds && it.id !in ownIds &&
                    !it.id.startsWith("x:")
            }.forEach { add(offline(it)) }
            for (k in knownAgents) if (k.id !in present) add(prevById[k.id]?.let { offline(it).copy(note = k.note) } ?: k)
        }
        val all = listOf(self.copy(dns = self.dns ?: agentView?.dns)) + own + merged + carried +
            extras.filterNot { it.id in present }
        return sorted(all.map { if (it.id in hiddenIds && !it.hidden) it.copy(hidden = true) else it }, phoneId)
    }

    /**
     * An agent's own ("self") row as the phone sees it: a peer agent. The agent leaves peer-only caps off its own row
     * (no "send to yourself", no viewing your own screen), so without this the phone's Send / Screen for that PC
     * came and went depending on whether its own row or another PC's row for it was newest.
     */
    fun asPeer(d: Device): Device {
        val add = buildList {
            add("send")
            if (Actions.SCREEN in d.actions) add("screen")
        }.filterNot { it in d.caps }
        return d.copy(source = "agent", caps = if (d.caps.isEmpty() || add.isEmpty()) d.caps else d.caps + add)
    }

    fun offline(d: Device): Device = d.copy(online = false, network = d.network?.copy(latencyMs = null), media = null)

    /**
     * Phone Home sections. [charging]: everything charging right now (below 100 %), accessories included (they also
     * stay under their host), lowest level first. [online]: the rest that is online — computers, phones, tablets,
     * others; agents before non-agents of the same kind; this phone ([selfId], else source "self") last.
     * [offline]: most recently seen first. Tailnet-only peers go to [others]; [children] are the accessories nested
     * under each host (watch first, connected first, then name). Ties break on name, then id, so the order is
     * stable between refreshes.
     */
    data class HomeSections(
        val charging: List<Device>,
        val online: List<Device>,
        val offline: List<Device>,
        val others: List<Device>,
        val children: Map<String, List<Device>>,
    ) {
        val isEmpty: Boolean get() = charging.isEmpty() && online.isEmpty() && offline.isEmpty()

        private val nestedIds: Set<String> by lazy { children.values.flatten().mapTo(HashSet()) { it.id } }

        /**
         * List key of [d]'s row in [charging] / [online] / [offline]: the same in every section (plugging in,
         * unplugging, going offline moves the row instead of rebuilding it); only a nested accessory's extra
         * Charging row (it also stays under its host) gets its own.
         */
        fun key(d: Device): String = if (d.id in nestedIds) "charging-acc:${d.id}" else "device:${d.id}"
    }

    fun homeSections(visible: List<Device>, selfId: String? = null): HomeSections {
        val (nested, top) = splitNested(visible)
        val (others, main) = top.partition { it.source == "tailscale" && !it.agent }
        val isSelf = { d: Device -> if (selfId != null) d.id == selfId else d.isSelf }
        val charging = (main + nested).filter(::chargingNow)
            .sortedWith(compareBy<Device>({ it.battery?.level ?: 0 }, { it.name.lowercase() }, { it.id }))
        val chargingIds = charging.mapTo(HashSet()) { it.id }
        val rest = main.filter { it.id !in chargingIds }
        val online = rest.filter { it.online }
            .sortedWith(compareBy<Device>({ isSelf(it) }, { kindRank(it) }, { !it.agent }, { it.name.lowercase() }, { it.id }))
        val offline = rest.filter { !it.online }
            .sortedWith(compareByDescending<Device> { seenAt(it)?.toEpochMilli() ?: Long.MIN_VALUE }.thenBy { it.name.lowercase() }.thenBy { it.id })
        val childOrder = compareBy<Device>({ it.kind != Kinds.WATCH }, { !it.online }, { it.name.lowercase() }, { it.id })
        val children = nested.groupBy { it.parentId!! }.mapValues { (_, l) -> l.sortedWith(childOrder) }
        return HomeSections(charging, online, offline, others.sortedWith(byOnlineThenName), children)
    }

    /** Online (accessories: also connected) and charging below 100 % — a full battery on the charger is not "charging". */
    fun chargingNow(d: Device): Boolean {
        val b = d.battery ?: return false
        return b.charging && b.level < 100 && d.online && (!d.isAccessory || d.connected != false)
    }

    private fun kindRank(d: Device): Int = when (d.kind) {
        Kinds.PC, Kinds.LAPTOP, Kinds.SERVER -> 0
        Kinds.PHONE -> 1
        Kinds.TABLET -> 2
        else -> 3
    }

    /** When it was last seen: lastSeen, else lastConnected (accessories), else updatedAt. */
    private fun seenAt(d: Device): Instant? = d.lastSeenAt ?: Times.parse(d.lastConnected) ?: d.updatedAtInstant

    /** Accessories attached to [parentId]. */
    fun childrenOf(devices: List<Device>, parentId: String): List<Device> = devices.filter { it.parentId == parentId }

    /** Non-hidden, non-accessory devices: the "N of M online" population. */
    fun countable(devices: List<Device>): List<Device> = devices.filter { !it.hidden && !it.isAccessory }
}
