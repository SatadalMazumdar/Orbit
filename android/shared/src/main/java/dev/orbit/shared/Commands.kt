// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.text.Normalizer
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

/** Case-, accent- and punctuation-insensitive fuzzy matching for the command palette (0 = no match, 100 = exact). */
object Fuzzy {
    private val marks = Regex("\\p{M}+")
    private val nonWord = Regex("[^\\p{L}\\p{N}]+")

    fun normalize(s: String): String =
        Normalizer.normalize(s, Normalizer.Form.NFD).replace(marks, "").lowercase().replace(nonWord, " ").trim()

    fun score(query: String, text: String): Int {
        val q = normalize(query)
        val t = normalize(text)
        if (q.isEmpty() || t.isEmpty()) return 0
        if (t == q) return 100
        if (t.startsWith(q)) return 90
        val words = t.split(' ')
        if (words.any { it.startsWith(q) }) return 82
        val qWords = q.split(' ')
        if (qWords.size > 1 && qWords.all { qw -> words.any { it.startsWith(qw) } }) return 78
        if (t.contains(q)) return 70
        val ct = t.replace(" ", "")
        val cq = q.replace(" ", "")
        if (ct.startsWith(cq)) return 68
        val initials = words.joinToString("") { it.take(1) }
        if (cq.length >= 2 && initials.startsWith(cq)) return 62
        if (qWords.all { qw -> words.any { w -> w.startsWith(qw) || (qw.length >= 4 && close(qw, w)) } }) return 50
        if (cq.length >= 3) subsequenceGaps(cq, ct)?.let { gaps -> return (45 - gaps * 4).coerceAtLeast(20) }
        return 0
    }

    /** Typo tolerance: Damerau-Levenshtein ≤ 1 (≤ 2 from 8 letters) against [w] or its prefix of the same length. */
    fun close(q: String, w: String): Boolean {
        val limit = if (q.length >= 8) 2 else 1
        if (distance(q, w) <= limit) return true
        return w.length > q.length && distance(q, w.take(q.length)) <= limit
    }

    fun distance(a: String, b: String): Int {
        if (a == b) return 0
        if (a.isEmpty()) return b.length
        if (b.isEmpty()) return a.length
        val d = Array(a.length + 1) { IntArray(b.length + 1) }
        for (i in 0..a.length) d[i][0] = i
        for (j in 0..b.length) d[0][j] = j
        for (i in 1..a.length) for (j in 1..b.length) {
            val cost = if (a[i - 1] == b[j - 1]) 0 else 1
            d[i][j] = min(min(d[i - 1][j] + 1, d[i][j - 1] + 1), d[i - 1][j - 1] + cost)
            if (i > 1 && j > 1 && a[i - 1] == b[j - 2] && a[i - 2] == b[j - 1]) d[i][j] = min(d[i][j], d[i - 2][j - 2] + 1)
        }
        return d[a.length][b.length]
    }

    /** Number of breaks when [q] is read in order inside [t], or null when it isn't a subsequence. */
    private fun subsequenceGaps(q: String, t: String): Int? {
        var i = 0
        var gaps = 0
        var last = -2
        for ((j, ch) in t.withIndex()) {
            if (i < q.length && ch == q[i]) {
                if (last >= 0 && j != last + 1) gaps++
                last = j
                i++
            }
        }
        return if (i == q.length) gaps else null
    }
}

/** What a palette entry does. */
sealed interface Command {
    /** Run a quick action; [delaySec] for timers ("shutdown pc in 30"). */
    data class Run(val action: QuickAction, val delaySec: Int = 0) : Command
    /** Open the device sheet. */
    data class Open(val deviceId: String) : Command
    data class Call(val name: String, val number: String) : Command
    data class Text(val name: String, val number: String) : Command
    /** Go to a settings section (or a settings-like screen such as "pair"). */
    data class Setting(val id: String) : Command
}

data class Suggestion(
    val command: Command,
    val title: String,
    val subtitle: String,
    val iconRes: Int,
    val score: Int,
    /** Run commands: hold-to-confirm / undo semantics of the action. */
    val hold: Boolean = false,
    val undoable: Boolean = false,
)

/** A settings entry the palette can jump to. */
data class SettingEntry(val id: String, val title: String, val keywords: List<String> = emptyList())

/**
 * The phone's command palette (DESIGN v2): fuzzy search over devices, actions ("lock laptop", "shutdown pc in 30",
 * "lock all"), scenes, contacts ("call mom", "text mom") and settings. Pure; the app supplies [Context].
 */
object Commands {
    data class Context(
        val devices: List<Device>,
        val scenes: List<Scene> = emptyList(),
        val contacts: List<Contact> = emptyList(),
        val settings: List<SettingEntry> = emptyList(),
        val usage: Map<String, UsageStat> = emptyMap(),
        val now: Long = 0,
        val selfId: String = "",
    )

    private enum class Verb { ACTION, CALL, TEXT, CLIP, RUN, OPEN }

    private data class VerbMatch(val verb: Verb, val action: String?, val from: Int, val to: Int, val score: Int)

    /** Phrase → action id. Phrases are normalized (lowercase, single spaces). */
    private val ACTIONS: Map<String, String> = buildMap {
        fun put(action: String, vararg phrases: String) { for (p in phrases) this[p] = action }
        put(Actions.SHUTDOWN, "shutdown", "shut down", "power off", "poweroff", "turn off", "switch off")
        put(Actions.RESTART, "restart", "reboot")
        put(Actions.SLEEP, "sleep", "suspend")
        put(Actions.HIBERNATE, "hibernate")
        put(Actions.LOCK, "lock")
        put(Actions.LOGOFF, "sign out", "signout", "log out", "logout", "log off", "logoff")
        put(Actions.SCREEN_OFF, "screen off", "screens off", "display off", "monitor off")
        put(Actions.WAKE, "wake", "wake up", "turn on", "power on", "boot")
        put(Actions.RING, "ring", "find", "beep", "locate")
        put(Actions.MUTE, "mute")
        put(Actions.PLAY_PAUSE, "play", "pause", "play pause")
        put(Actions.NEXT, "next", "skip")
        put(Actions.PREVIOUS, "previous", "prev")
        put(Actions.VOLUME_UP, "volume up", "louder")
        put(Actions.VOLUME_DOWN, "volume down", "quieter")
        put(Actions.CANCEL, "cancel", "abort", "cancel shutdown", "stop shutdown")
        put(Actions.SCREEN, "screen", "view screen", "show screen", "remote", "control")
        put(Actions.TOUCHPAD, "touchpad", "trackpad", "mouse")
        put(Actions.POWER_SAVER, "power saver", "battery saver", "saver", "eco mode")
        put(Actions.KEEP_AWAKE_ON, "keep awake", "stay awake", "caffeine")
    }
    private val OTHER_VERBS: Map<String, Verb> = mapOf(
        "call" to Verb.CALL, "dial" to Verb.CALL, "phone" to Verb.CALL,
        "text" to Verb.TEXT, "sms" to Verb.TEXT, "message" to Verb.TEXT, "msg" to Verb.TEXT,
        "send clipboard" to Verb.CLIP, "clipboard" to Verb.CLIP, "send clip" to Verb.CLIP, "paste to pc" to Verb.CLIP,
        "run" to Verb.RUN, "scene" to Verb.RUN, "open" to Verb.OPEN, "show" to Verb.OPEN, "go to" to Verb.OPEN,
    )
    private val ALL_WORDS = setOf("all", "everything", "every", "pcs", "computers", "everywhere")
    private val FILLER = setOf("the", "my", "on", "a", "please", "now", "to", "from")
    /** Actions that honour `delaySec` (PROTOCOL 16 notes). */
    val DELAYABLE = setOf(Actions.SHUTDOWN, Actions.RESTART, Actions.SLEEP, Actions.LOCK, Actions.HIBERNATE, Actions.LOGOFF)
    const val MAX_DELAY_SEC = 3600

    fun suggest(query: String, ctx: Context, limit: Int = 8): List<Suggestion> {
        val q = Fuzzy.normalize(query)
        if (q.isEmpty()) return emptyList()
        val (words, delay) = parseDelay(q.split(' '))
        val out = ArrayList<Suggestion>()
        // "clipboard sync" is a setting, not "send clipboard": the clipboard verb must be the whole query.
        val verb = findVerb(words)?.takeIf { it.verb != Verb.CLIP || words.size == it.to - it.from + 1 }
        if (verb != null) {
            val rest = words.filterIndexed { i, _ -> i !in verb.from..verb.to }
            when (verb.verb) {
                Verb.ACTION -> out += actionSuggestions(verb.action!!, rest, delay, ctx, verb.score)
                Verb.CALL, Verb.TEXT -> {
                    // Numbers keep their leading + (normalize drops it): use the raw text after a leading verb.
                    val raw = if (verb.from == 0) query.trim().substringAfter(' ', "") else rest.joinToString(" ")
                    out += contactSuggestions(rest.joinToString(" "), raw, ctx, verb.verb == Verb.TEXT, verb.score)
                }
                Verb.CLIP -> out += clip(95)
                Verb.RUN -> out += generic(rest.joinToString(" "), ctx, scenesOnly = true)
                Verb.OPEN -> out += generic(rest.joinToString(" "), ctx)
            }
        }
        if (verb == null || verb.verb == Verb.ACTION || verb.score < 100) out += generic(q, ctx).map { it.copy(score = it.score - if (verb != null) 10 else 0) }
        return out.filter { it.score > 0 }
            .sortedByDescending { it.score }
            .distinctBy { it.command }
            .take(limit)
    }

    /** Trailing "in 30", "in 30 min", "30m", "1h", "in 90 s" → seconds (clamped to the protocol's 3600). */
    fun parseDelay(words: List<String>): Pair<List<String>, Int?> {
        if (words.isEmpty()) return words to null
        fun unit(u: String?): Int? = when (u) {
            null -> 60
            "s", "sec", "secs", "second", "seconds" -> 1
            "m", "min", "mins", "minute", "minutes" -> 60
            "h", "hr", "hrs", "hour", "hours" -> 3600
            else -> null
        }
        val joined = Regex("^(\\d{1,4})([a-z]+)$")
        val n = words.size
        // [..., in, 30, min] / [..., 30, min] / [..., in, 30] / [..., in, 30min] / [..., 30min]
        val candidates = listOf(3, 2, 1)
        for (take in candidates) {
            if (n < take) continue
            val tail = words.subList(n - take, n)
            val hasIn = tail.first() == "in"
            val body = if (hasIn) tail.drop(1) else tail
            val parsed: Int? = when (body.size) {
                2 -> body[0].toIntOrNull()?.let { v -> unit(body[1])?.let { v * it } }
                1 -> {
                    val m = joined.matchEntire(body[0])
                    when {
                        m != null -> unit(m.groupValues[2])?.let { m.groupValues[1].toInt() * it }
                        hasIn -> body[0].toIntOrNull()?.let { it * 60 }
                        else -> null
                    }
                }
                else -> null
            }
            // Without "in", a bare "<n> <unit>" needs a unit word; never eat a lone number ("Desk PC 2").
            if (parsed != null && (hasIn || body.size == 2 || joined.matches(body[0]))) {
                return words.subList(0, n - take) to parsed.coerceIn(0, MAX_DELAY_SEC)
            }
        }
        return words to null
    }

    private fun findVerb(words: List<String>): VerbMatch? {
        var best: VerbMatch? = null
        fun consider(m: VerbMatch) {
            val b = best
            if (b == null || m.score > b.score || (m.score == b.score && (m.to - m.from) > (b.to - b.from))) best = m
        }
        for (len in 3 downTo 1) for (i in 0..words.size - len) {
            val phrase = words.subList(i, i + len).joinToString(" ")
            val pos = if (i == 0) 2 else 0
            ACTIONS[phrase]?.let { consider(VerbMatch(Verb.ACTION, it, i, i + len - 1, 100 + pos)) }
            OTHER_VERBS[phrase]?.let { consider(VerbMatch(it, null, i, i + len - 1, 100 + pos)) }
        }
        if (best != null) return best
        // Partial last word while typing ("shutd") or a typo of a one-word verb ("rebot").
        words.forEachIndexed { i, w ->
            if (w.length < 2) return@forEachIndexed
            val last = i == words.lastIndex
            for ((phrase, action) in ACTIONS) {
                if (' ' in phrase) continue
                val score = when {
                    last && w.length >= 3 && phrase.startsWith(w) -> 70
                    w.length >= 4 && Fuzzy.close(w, phrase) && Fuzzy.distance(w, phrase) <= 1 -> 60
                    else -> 0
                }
                if (score > 0) consider(VerbMatch(Verb.ACTION, action, i, i, score + if (i == 0) 2 else 0))
            }
            for ((phrase, v) in OTHER_VERBS) {
                if (' ' in phrase || v == Verb.OPEN || v == Verb.RUN) continue
                if (last && w.length >= 3 && phrase.startsWith(w)) consider(VerbMatch(v, null, i, i, 70 + if (i == 0) 2 else 0))
            }
        }
        return best
    }

    private fun actionSuggestions(action: String, rest: List<String>, delay: Int?, ctx: Context, verbScore: Int): List<Suggestion> {
        val all = rest.any { it in ALL_WORDS }
        val target = rest.filter { it !in ALL_WORDS && it !in FILLER }.joinToString(" ")
        val d = delay?.takeIf { action in DELAYABLE }
        val boost = (verbScore - 100).coerceAtMost(0) / 2 // partial verbs rank a bit lower
        val out = ArrayList<Suggestion>()
        val supporting = ctx.devices.filter { !it.hidden && it.id != ctx.selfId && action in Quick.deviceActions(it) }
        if (action in Quick.ALL_ACTIONS && (all || (target.isEmpty() && supporting.count { it.agent } > 1))) {
            out += run(QuickAction.AllPcs(action), 0, ctx, if (all) 97 else 72)
        }
        if (all && target.isEmpty()) return out
        for (dev in supporting) {
            val match = if (target.isEmpty()) 0 else max(Fuzzy.score(target, dev.name), Fuzzy.score(target, Kinds.label(dev.kind)) - 6)
            if (target.isNotEmpty() && match == 0) continue
            val usage = (Usage.score(ctx.usage[Usage.key(dev.id, action)], ctx.now) * 2).roundToInt().coerceAtMost(8)
            val score = if (target.isEmpty()) 70 + usage + (if (dev.online) 4 else 0)
            else 60 + (match * 0.36).roundToInt() + usage / 2 + (if (dev.online) 2 else 0)
            out += run(QuickAction.OnDevice(dev.id, action), d ?: 0, ctx, score + boost)
        }
        if (out.isEmpty() && target.isNotEmpty()) {
            // Named a device that can't do it right now: offer to open it instead.
            ctx.devices.filter { !it.hidden }.map { it to Fuzzy.score(target, it.name) }.filter { it.second >= 60 }
                .maxByOrNull { it.second }?.let { (dev, m) ->
                    out += Suggestion(Command.Open(dev.id), dev.name, "Can't ${Actions.info(action).label.lowercase()} it right now",
                        Kinds.icon(dev.kind), 40 + m / 4)
                }
        }
        return out
    }

    private fun run(q: QuickAction, delaySec: Int, ctx: Context, score: Int): Suggestion {
        val info = Quick.describe(q, ctx.devices, ctx.scenes)
        val when_ = if (delaySec > 0) " in ${formatDelay(delaySec)}" else ""
        val (title, sub) = when (q) {
            is QuickAction.OnDevice -> "${info.title} ${info.subtitle}$when_" to (if (info.available) "Run now" else "Not available right now")
            else -> info.title to info.subtitle
        }
        return Suggestion(Command.Run(q, delaySec), title, sub, info.iconRes, score, info.hold, info.undoable)
    }

    fun formatDelay(sec: Int): String = when {
        sec % 3600 == 0 -> "${sec / 3600} h"
        sec % 60 == 0 -> "${sec / 60} min"
        else -> "$sec s"
    }

    private fun contactSuggestions(target: String, raw: String, ctx: Context, text: Boolean, verbScore: Int): List<Suggestion> {
        val out = ArrayList<Suggestion>()
        val digits = PhoneNumbers.sanitize(raw)
        if (digits != null && digits.count { it.isDigit() } >= 3) {
            out += Suggestion(if (text) Command.Text(digits, digits) else Command.Call(digits, digits),
                (if (text) "Text " else "Call ") + digits, "Number", if (text) R.drawable.ic_send else R.drawable.ic_phone, 92)
        }
        val base = if (verbScore >= 100) 60 else 50
        if (target.isBlank()) {
            ctx.contacts.filter { it.starred && it.numbers.isNotEmpty() }.take(4).forEach { c ->
                out += contact(c, text, base + 10)
            }
            return out
        }
        ctx.contacts.asSequence().filter { it.numbers.isNotEmpty() }
            .map { it to Fuzzy.score(target, it.name) }.filter { it.second > 0 }
            .sortedByDescending { it.second + if (it.first.starred) 3 else 0 }.take(5)
            .forEach { (c, m) -> out += contact(c, text, base + (m * 0.36).roundToInt() + if (c.starred) 2 else 0) }
        return out
    }

    private fun contact(c: Contact, text: Boolean, score: Int): Suggestion {
        val n = c.numbers.first()
        val sub = listOf(n.label, n.number).filter { it.isNotBlank() }.joinToString(" · ")
        return Suggestion(if (text) Command.Text(c.name, n.number) else Command.Call(c.name, n.number),
            (if (text) "Text " else "Call ") + c.name, sub, if (text) R.drawable.ic_send else R.drawable.ic_phone, score)
    }

    private fun clip(score: Int) = Suggestion(Command.Run(QuickAction.SendClipboard), "Send clipboard", "To all devices", R.drawable.ic_clipboard, score)

    /** Devices (+ their top actions), scenes, settings and contacts matching [q] as a whole. */
    private fun generic(q: String, ctx: Context, scenesOnly: Boolean = false): List<Suggestion> {
        if (q.isBlank()) return if (scenesOnly) ctx.scenes.take(5).map { run(QuickAction.RunScene(it.id), 0, ctx, 60) } else emptyList()
        val out = ArrayList<Suggestion>()
        ctx.scenes.forEach { s ->
            val m = Fuzzy.score(q, s.label)
            if (m > 0) out += run(QuickAction.RunScene(s.id), 0, ctx, (m * 0.86).roundToInt() + if (scenesOnly) 10 else 0)
        }
        if (scenesOnly) return out
        val devs = ctx.devices.filter { !it.hidden }.map { it to max(Fuzzy.score(q, it.name), Fuzzy.score(q, Kinds.label(it.kind)) - 10) }
            .filter { it.second > 0 }.sortedByDescending { it.second }
        devs.take(4).forEach { (d, m) ->
            out += Suggestion(Command.Open(d.id), d.name, Format.metaLine(d).ifBlank { Kinds.label(d.kind) }, Kinds.icon(d.kind), (m * 0.8).roundToInt())
        }
        devs.firstOrNull()?.takeIf { it.second >= 60 && it.first.id != ctx.selfId }?.let { (d, m) ->
            val avail = Quick.deviceActions(d).filter { Quick.canRun(d, it) }
            Usage.topActions(d, avail, ctx.usage, emptyList(), ctx.now, 2).forEachIndexed { i, a ->
                out += run(QuickAction.OnDevice(d.id, a), 0, ctx, (m * 0.75).roundToInt() - i)
            }
        }
        ctx.settings.forEach { s ->
            val m = max(Fuzzy.score(q, s.title), s.keywords.maxOfOrNull { Fuzzy.score(q, it) - 4 } ?: 0)
            if (m > 0) out += Suggestion(Command.Setting(s.id), s.title, "Settings", R.drawable.ic_settings, (m * 0.7).roundToInt())
        }
        if (q.length >= 2) {
            ctx.contacts.asSequence().filter { it.numbers.isNotEmpty() }.map { it to Fuzzy.score(q, it.name) }
                .filter { it.second >= 50 }.sortedByDescending { it.second }.take(3)
                .forEach { (c, m) -> out += contact(c, false, (m * 0.6).roundToInt()) }
        }
        val clipMatch = max(Fuzzy.score(q, "send clipboard"), Fuzzy.score(q, "clipboard"))
        if (clipMatch >= 60) out += clip((clipMatch * 0.8).roundToInt())
        return out
    }
}
