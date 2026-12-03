// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

/**
 * Settings search (same rules as the desktop's agent/web/ui/src/lib/settings.ts): every typed word must start a word of
 * the setting's name, its keywords or its category, so "dark" finds Theme and "pin" finds App lock. Results come
 * grouped by category, in the categories' order; a category also matches by its own name and keywords.
 */
object SettingsSearch {
    /** A settings category; [words] = extra keywords. */
    data class Cat(val id: String, val label: String, val words: String = "")

    /** A setting the search finds. [anchor] = the title of the row to scroll to and tint (default: [label]). */
    data class Item(val cat: String, val label: String, val words: String = "", val anchor: String? = null) {
        val target: String get() = anchor ?: label
    }

    data class Hit(val cat: Cat, val items: List<Item>)

    fun words(s: String): List<String> =
        s.lowercase().replace(Regex("[’']"), "").split(Regex("[^a-z0-9]+")).filter { it.isNotEmpty() }

    private fun hits(q: List<String>, hay: String): Boolean {
        val w = words(hay)
        return q.all { x -> w.any { it.startsWith(x) } }
    }

    fun search(query: String, cats: List<Cat>, items: List<Item>): List<Hit> {
        val q = words(query)
        if (q.isEmpty()) return emptyList()
        return cats.mapNotNull { cat ->
            val found = items.filter { it.cat == cat.id && hits(q, "${it.label} ${it.words} ${cat.label}") }
            if (found.isNotEmpty() || hits(q, "${cat.label} ${cat.words}")) Hit(cat, found) else null
        }
    }
}
