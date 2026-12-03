// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

// Settings → Permissions "Grant all" (pure logic; the app's ui/Permissions.kt builds the items from the system and
// runs the steps). Android's rules: runtime permissions can be asked together in one request, but background location
// only on its own and only once foreground location is granted; special-access pages (notification access, battery,
// full-screen alerts, …) are separate system screens, so they go one at a time, after every runtime request.

object PermPlan {
    enum class Kind { RUNTIME, SPECIAL }

    /**
     * One row. [perms]: the runtime permissions it asks for (empty for [Kind.SPECIAL]). [after]: the id of an item that
     * must be granted first (background location → location); [alone]: asked in a request of its own.
     */
    data class Item(
        val id: String,
        val kind: Kind,
        val granted: Boolean,
        val perms: List<String> = emptyList(),
        val after: String? = null,
        val alone: Boolean = false,
    )

    sealed interface Step {
        /** One system permission dialog for [ids], asking for [perms]. */
        data class Runtime(val ids: List<String>, val perms: List<String>) : Step
        /** Open the system page of special access [id]. */
        data class Special(val id: String) : Step
    }

    /** Items still missing whose prerequisite (if any) is granted. */
    fun ready(items: List<Item>): List<Item> {
        val ok = items.filter { it.granted }.map { it.id }.toSet()
        return items.filter { !it.granted && (it.after == null || it.after in ok) }
    }

    /**
     * The next step of Grant all, skipping [tried] (asked during this walk already: a refusal is not asked again, and
     * a prerequisite that was refused leaves its dependants out). Null when nothing is left.
     */
    fun next(items: List<Item>, tried: Set<String>): Step? {
        val todo = ready(items).filter { it.id !in tried }
        val runtime = todo.filter { it.kind == Kind.RUNTIME && it.perms.isNotEmpty() }
        val batch = runtime.filter { !it.alone }
        if (batch.isNotEmpty()) return Step.Runtime(batch.map { it.id }, batch.flatMap { it.perms }.distinct())
        runtime.firstOrNull()?.let { return Step.Runtime(listOf(it.id), it.perms.distinct()) }
        return todo.firstOrNull { it.kind == Kind.SPECIAL }?.let { Step.Special(it.id) }
    }

    /** Missing items of [items] ("3 to allow"). */
    fun missing(items: List<Item>): Int = items.count { !it.granted }

    /** How many steps Grant all has left from here (an estimate for "Step 2 of 5": runtime batches + pages). */
    fun remaining(items: List<Item>, tried: Set<String>): Int {
        var n = 0
        val t = tried.toMutableSet()
        // Walk as if every request were granted: dependants become ready once their prerequisite is.
        var list = items
        while (true) {
            val s = next(list, t) ?: break
            n++
            val ids = when (s) { is Step.Runtime -> s.ids; is Step.Special -> listOf(s.id) }
            t += ids
            list = list.map { if (it.id in ids) it.copy(granted = true) else it }
            if (n > items.size) break
        }
        return n
    }

    /** A per-PC permission value (PROTOCOL 19.5: allow | ask | deny) in words. */
    fun pcPermLabel(value: String?): String = when (value) {
        "allow" -> "Allowed"
        "ask" -> "Asks first"
        "deny" -> "Not allowed"
        else -> "Unknown"
    }
}
