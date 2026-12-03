// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

/**
 * v2 UX quick actions (DESIGN "v2 UX"): what a Quick button, Quick widget pin, app shortcut, QS tile or palette entry
 * runs. Encoded as short strings ([id]) so they persist and travel in intents:
 *  - `dev:<action>:<deviceId>` one action on one device (action first: device ids contain ':', e.g. `acc:bt:…`)
 *  - `all:<action>`            the action on every online PC that offers it ("Lock all PCs")
 *  - `scene:<sceneId>`         run a scene (same prefix as [Scenes.ACTION_PREFIX])
 *  - `clip`                    send this phone's clipboard to every device
 * [Actions.POWER_SAVER] is a client-side toggle: it becomes `power_saver_on` / `power_saver_off` per target.
 */
sealed interface QuickAction {
    val id: String

    data class OnDevice(val deviceId: String, val action: String) : QuickAction {
        override val id: String get() = "${Quick.DEV}$action:$deviceId"
    }

    data class AllPcs(val action: String) : QuickAction {
        override val id: String get() = Quick.ALL + action
    }

    data class RunScene(val sceneId: String) : QuickAction {
        override val id: String get() = Scenes.ACTION_PREFIX + sceneId
    }

    data object SendClipboard : QuickAction {
        override val id: String get() = Quick.CLIP
    }
}

/**
 * What the UI shows for a [QuickAction]: [title] ("Ring", "Lock all PCs", "Goodnight") and [subtitle] (device name,
 * "All PCs", "Scene", power-saver state). [hold] = needs hold-to-confirm (can't be undone); [undoable] = sent with
 * [Actions.UNDO_DELAY_SEC] and an Undo; [available] = can run now.
 */
data class QuickInfo(
    val action: QuickAction,
    val title: String,
    val subtitle: String,
    val iconRes: Int,
    val destructive: Boolean,
    val hold: Boolean,
    val undoable: Boolean,
    val available: Boolean,
    /** Opens a screen (viewer / clipboard reader) instead of running in the background. */
    val needsUi: Boolean = false,
) {
    /** "Ring Desk PC", "Lock all PCs", "Goodnight". */
    val name: String get() = when (action) {
        is QuickAction.OnDevice -> if (action.action == Actions.POWER_SAVER) "Power saver · $subtitle" else "$title $subtitle"
        else -> title
    }
}

object Quick {
    const val DEV = "dev:"
    const val ALL = "all:"
    const val CLIP = "clip"
    /** The Quick widget shows this many pins. */
    const val WIDGET_PINS = 4
    const val MAX_PINS = 9

    /** Actions offered for "all PCs" (non-destructive, idempotent). */
    val ALL_ACTIONS = listOf(Actions.LOCK, Actions.SLEEP, Actions.SCREEN_OFF, Actions.MUTE, Actions.POWER_SAVER)

    /** App-shortcut / QS-tile aliases, resolved against the current devices (see [alias]). */
    const val ALIAS_LOCK_PC = "@lock_pc"
    const val ALIAS_RING_PC = "@ring_pc"
    const val ALIAS_GOODNIGHT = "@goodnight"
    const val ALIAS_FAVOURITE_SCENE = "@scene"
    const val ALIAS_CLIP = "@clip"

    fun parse(id: String?): QuickAction? {
        if (id.isNullOrBlank() || id.length > 300) return null
        return when {
            id == CLIP -> QuickAction.SendClipboard
            id.startsWith(ALL) -> id.removePrefix(ALL).takeIf { it.isNotBlank() && ':' !in it }?.let { QuickAction.AllPcs(it) }
            id.startsWith(Scenes.ACTION_PREFIX) -> Scenes.idOf(id).takeIf { it.isNotBlank() }?.let { QuickAction.RunScene(it) }
            id.startsWith(DEV) -> {
                val rest = id.removePrefix(DEV)
                // custom actions are "custom:<id>": the action may itself contain one ':'.
                val (action, device) = if (rest.startsWith(Actions.CUSTOM_PREFIX)) {
                    val after = rest.removePrefix(Actions.CUSTOM_PREFIX)
                    val i = after.indexOf(':')
                    if (i <= 0) return null
                    Actions.CUSTOM_PREFIX + after.substring(0, i) to after.substring(i + 1)
                } else {
                    val i = rest.indexOf(':')
                    if (i <= 0) return null
                    rest.substring(0, i) to rest.substring(i + 1)
                }
                if (device.isBlank()) null else QuickAction.OnDevice(device, action)
            }
            else -> null
        }
    }

    /** Online agents (not accessories) that offer [action] ([Actions.POWER_SAVER]: the on action). */
    fun pcsFor(action: String, devices: List<Device>): List<Device> {
        val wire = if (action == Actions.POWER_SAVER) Actions.POWER_SAVER_ON else action
        return devices.filter { it.agent && it.online && !it.isAccessory && !it.hidden && wire in it.actions }
    }

    /** Power saver toggle: off when every target is known to be on, else on. */
    fun saverAction(targets: List<Device>): String =
        if (targets.isNotEmpty() && targets.all { it.powerSaver == true }) Actions.POWER_SAVER_OFF else Actions.POWER_SAVER_ON

    /** Whether [d] can run [action] now (wake: when offline with wake info; toggles: their on action). */
    fun canRun(d: Device, action: String): Boolean = when (action) {
        Actions.WAKE -> d.canWake && !d.online
        Actions.POWER_SAVER -> d.online && Actions.POWER_SAVER_ON in d.actions
        Actions.TOUCHPAD -> d.online && Actions.SCREEN in d.actions
        else -> d.online && action in d.actions
    }

    /** The (deviceId, wire action) pairs [q] sends right now (empty for scenes / clipboard or nothing to run). */
    fun targets(q: QuickAction, devices: List<Device>): List<Pair<String, String>> = when (q) {
        is QuickAction.OnDevice -> {
            val d = devices.firstOrNull { it.id == q.deviceId }
            when {
                d == null -> emptyList()
                q.action == Actions.POWER_SAVER -> listOf(d.id to saverAction(listOf(d)))
                else -> listOf(d.id to q.action)
            }
        }
        is QuickAction.AllPcs -> {
            val pcs = pcsFor(q.action, devices)
            val wire = if (q.action == Actions.POWER_SAVER) saverAction(pcs) else q.action
            pcs.map { it.id to wire }
        }
        else -> emptyList()
    }

    fun describe(q: QuickAction, devices: List<Device>, scenes: List<Scene>): QuickInfo = when (q) {
        is QuickAction.SendClipboard ->
            QuickInfo(q, "Send clipboard", "To all devices", R.drawable.ic_clipboard, destructive = false, hold = false,
                undoable = false, available = true, needsUi = true)
        is QuickAction.RunScene -> {
            val s = scenes.firstOrNull { it.id == q.sceneId }
            // Unknown (not loaded yet) scenes might be destructive: treat them so.
            QuickInfo(q, s?.label ?: "Scene", if (s == null) "Not found" else "Scene", Scenes.iconRes(s?.icon),
                destructive = s?.destructive != false, hold = s?.destructive != false, undoable = false, available = s != null)
        }
        is QuickAction.AllPcs -> {
            val pcs = pcsFor(q.action, devices)
            val info = Actions.info(q.action)
            val title = when (q.action) {
                Actions.POWER_SAVER -> "Power saver"
                Actions.SCREEN_OFF -> "Screens off"
                else -> "${info.label} all PCs"
            }
            val sub = when {
                pcs.isEmpty() -> "No PC online"
                q.action == Actions.POWER_SAVER -> if (saverAction(pcs) == Actions.POWER_SAVER_OFF) "On · tap for off" else "All PCs · off"
                else -> if (pcs.size == 1) pcs[0].name else "${pcs.size} PCs"
            }
            QuickInfo(q, title, sub, info.iconRes, destructive = Actions.isDestructive(q.action),
                hold = Actions.needsHold(q.action), undoable = Actions.isUndoable(q.action), available = pcs.isNotEmpty())
        }
        is QuickAction.OnDevice -> {
            val d = devices.firstOrNull { it.id == q.deviceId }
            val info = Actions.info(q.action, d?.customActions.orEmpty())
            val sub = when {
                d == null -> "Removed device"
                q.action == Actions.POWER_SAVER && d.powerSaver == true -> "${d.name} · on"
                else -> d.name
            }
            QuickInfo(q, info.label, sub, info.iconRes, destructive = info.destructive, hold = Actions.needsHold(q.action),
                undoable = Actions.isUndoable(q.action), available = d != null && canRun(d, q.action),
                needsUi = Actions.isScreen(q.action))
        }
    }

    /** First scene called Goodnight / Good night / Night, if any. */
    fun goodnight(scenes: List<Scene>): Scene? =
        scenes.firstOrNull { Fuzzy.normalize(it.label).replace(" ", "") in setOf("goodnight", "night", "bedtime", "nighty") }

    /**
     * Default Quick row (DESIGN v2): Ring PC · Lock all PCs · Goodnight · Power saver · Send clipboard. On the phone
     * itself "Find my phone" makes no sense, so it rings the main PC instead. Missing pieces are left out.
     */
    fun defaults(scenes: List<Scene>, mainPc: String?): List<String> = listOfNotNull(
        mainPc?.let { QuickAction.OnDevice(it, Actions.RING).id },
        QuickAction.AllPcs(Actions.LOCK).id,
        goodnight(scenes)?.let { QuickAction.RunScene(it.id).id },
        QuickAction.AllPcs(Actions.POWER_SAVER).id,
        CLIP,
    )

    /** Effective pins: the user's list ([pinned] non-null) or the defaults, parsed, max [MAX_PINS]. */
    fun effective(pinned: List<String>?, scenes: List<Scene>, mainPc: String?): List<QuickAction> =
        (pinned ?: defaults(scenes, mainPc)).mapNotNull(::parse).distinctBy { it.id }.take(MAX_PINS)

    /** App shortcut / tile [alias] → a concrete action ([favouriteScene]: first pinned scene). */
    fun alias(alias: String, scenes: List<Scene>, mainPc: String?, pins: List<QuickAction> = emptyList()): QuickAction? = when (alias) {
        ALIAS_LOCK_PC -> mainPc?.let { QuickAction.OnDevice(it, Actions.LOCK) }
        ALIAS_RING_PC -> mainPc?.let { QuickAction.OnDevice(it, Actions.RING) }
        ALIAS_GOODNIGHT -> goodnight(scenes)?.let { QuickAction.RunScene(it.id) }
        ALIAS_FAVOURITE_SCENE -> favouriteScene(scenes, pins)?.let { QuickAction.RunScene(it.id) }
        ALIAS_CLIP -> QuickAction.SendClipboard
        else -> parse(alias)
    }

    fun favouriteScene(scenes: List<Scene>, pins: List<QuickAction>): Scene? =
        pins.filterIsInstance<QuickAction.RunScene>().firstNotNullOfOrNull { p -> scenes.firstOrNull { it.id == p.sceneId } }
            ?: goodnight(scenes) ?: scenes.firstOrNull()

    /** Everything that can be pinned, grouped for the editor: general, scenes, then per device. */
    fun candidates(devices: List<Device>, scenes: List<Scene>): List<Pair<String, List<QuickAction>>> {
        val pcs = devices.filter { it.agent && !it.isAccessory }
        val general = listOf<QuickAction>(QuickAction.SendClipboard) + ALL_ACTIONS.filter { a ->
            val wire = if (a == Actions.POWER_SAVER) Actions.POWER_SAVER_ON else a
            a == Actions.LOCK || pcs.any { wire in it.actions }
        }.map { QuickAction.AllPcs(it) }
        val out = mutableListOf("General" to general)
        if (scenes.isNotEmpty()) out += "Scenes" to scenes.map { QuickAction.RunScene(it.id) }
        devices.filter { !it.hidden && !it.isSelf }.forEach { d ->
            val ids = deviceActions(d)
            if (ids.isNotEmpty()) out += d.name to ids.map { QuickAction.OnDevice(d.id, it) }
        }
        return out
    }

    /** Pinnable / inline actions of [d] regardless of whether it is online (wake when it has wake info). */
    fun deviceActions(d: Device): List<String> {
        val ids = d.actions.toSet()
        val builtIn = Actions.all.map { it.id }.filter { a ->
            when (a) {
                Actions.WAKE -> d.canWake
                Actions.TOUCHPAD -> Actions.SCREEN in ids
                Actions.CANCEL, Actions.RING_STOP -> false
                else -> a in ids
            }
        }
        val saver = if (Actions.POWER_SAVER_ON in ids) listOf(Actions.POWER_SAVER) else emptyList()
        return builtIn + saver + d.actions.filter { Actions.isCustom(it) }
    }
}
