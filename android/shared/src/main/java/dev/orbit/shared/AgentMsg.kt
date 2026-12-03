// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable
import java.time.Duration
import java.time.Instant

// Agent messages (docs/NOTES.md 6): what AI agents on a PC tell and ask the user — alerts, questions (the agent waits
// for the answer), completion reports, and "call me" (urgent: the phones ring). Read with `GET /api/agent/messages`
// from each paired PC (needs "notify" allowed for this phone); answered on the PC that owns the message.

@Serializable
data class AgentMsg(
    val id: String,
    val kind: String = ALERT, // alert | question | report
    val agent: String = "",
    val title: String = "",
    /** Markdown. */
    val body: String = "",
    val level: String = "", // info | success | warn | error
    val options: List<String> = emptyList(),
    val allowText: Boolean = false,
    val urgent: Boolean = false,
    val state: String = DONE, // open | answered | dismissed | expired (questions); done (others)
    val answer: String = "",
    val answeredBy: String = "",
    val answeredAt: String? = null,
    val expires: String? = null,
    /** Reports: the vault note that holds it. */
    val note: String = "",
    /** The PC the agent runs on, as it names itself. */
    val device: String = "",
    val created: String = "",
    val read: Boolean = false,
) {
    val isQuestion: Boolean get() = kind == QUESTION
    val createdAt: Instant? get() = Times.parse(created)
    val expiresAt: Instant? get() = Times.parse(expires)

    companion object {
        const val ALERT = "alert"
        const val QUESTION = "question"
        const val REPORT = "report"
        const val OPEN = "open"
        const val ANSWERED = "answered"
        const val DISMISSED = "dismissed"
        const val EXPIRED = "expired"
        const val DONE = "done"
    }
}

@Serializable data class AgentMsgList(val messages: List<AgentMsg> = emptyList(), val unread: Int = 0)

@Serializable internal data class AgentAnswerRequest(val answer: String)
@Serializable internal data class AgentReadRequest(val ids: List<String> = emptyList())

/** A message with the paired PC it came from (ids are only unique per PC). */
data class AgentItem(val pcId: String, val pcName: String, val msg: AgentMsg) {
    val key: String get() = "$pcId/${msg.id}"
}

enum class AgentFilter(val label: String) { All("All"), Questions("Questions"), Reports("Reports"), Alerts("Alerts") }

object AgentMsgs {
    /** A message key (`pcId/msgId`) taken apart; null when it isn't one. */
    fun parseKey(key: String): Pair<String, String>? {
        val i = key.lastIndexOf('/')
        return if (i <= 0 || i == key.length - 1) null else key.substring(0, i) to key.substring(i + 1)
    }

    /**
     * Every PC's messages as one inbox: newest first (a message without a readable time last), each tagged with
     * its PC. The same PC listed twice counts once.
     */
    fun merge(perPc: Map<String, Pair<String, List<AgentMsg>>>): List<AgentItem> =
        perPc.flatMap { (id, v) -> v.second.distinctBy { it.id }.map { AgentItem(id, v.first, it) } }
            .sortedWith(compareByDescending<AgentItem> { it.msg.createdAt ?: Instant.EPOCH }.thenBy { it.pcId }.thenBy { it.msg.id })

    fun filter(items: List<AgentItem>, f: AgentFilter): List<AgentItem> = when (f) {
        AgentFilter.All -> items
        AgentFilter.Questions -> items.filter { it.msg.kind == AgentMsg.QUESTION }
        AgentFilter.Reports -> items.filter { it.msg.kind == AgentMsg.REPORT }
        AgentFilter.Alerts -> items.filter { it.msg.kind == AgentMsg.ALERT }
    }

    fun unread(items: List<AgentItem>): Int = items.count { !it.msg.read }

    /** A question that still takes an answer (the PC marks it expired a little later than its time). */
    fun isOpen(m: AgentMsg, now: Instant = Instant.now()): Boolean =
        m.isQuestion && m.state == AgentMsg.OPEN && (m.expiresAt?.isAfter(now) ?: true)

    /** The questions waiting for an answer, the one that runs out first on top. */
    fun waiting(items: List<AgentItem>, now: Instant = Instant.now()): List<AgentItem> =
        items.filter { isOpen(it.msg, now) }.sortedBy { it.msg.expiresAt ?: Instant.MAX }

    fun kindLabel(m: AgentMsg): String = when (m.kind) {
        AgentMsg.QUESTION -> "Question"
        AgentMsg.REPORT -> "Report"
        else -> if (m.urgent) "Urgent alert" else "Alert"
    }

    /** Where a message stands, in words: "Waiting for your answer · 4:59 left", "Answered “Yes” on Pixel", "Expired". */
    fun stateLabel(m: AgentMsg, now: Instant = Instant.now()): String = when {
        !m.isQuestion -> when (m.level) {
            "success" -> "Done"
            "warn" -> "Warning"
            "error" -> "Failed"
            else -> if (m.kind == AgentMsg.REPORT) "Report" else "Alert"
        }
        isOpen(m, now) -> "Waiting for your answer" + (countdown(m.expiresAt, now)?.let { " · $it" } ?: "")
        m.state == AgentMsg.ANSWERED -> "Answered “${m.answer.lineSequence().firstOrNull().orEmpty().take(60)}”" + if (m.answeredBy.isNotBlank()) " on ${m.answeredBy}" else ""
        m.state == AgentMsg.DISMISSED -> "Dismissed" + if (m.answeredBy.isNotBlank()) " on ${m.answeredBy}" else ""
        else -> "Expired without an answer"
    }

    /** Time left to answer: "4:59 left", "1 h 12 min left", "2 d left"; null = no limit known; "Expired" when over. */
    fun countdown(expires: Instant?, now: Instant = Instant.now()): String? {
        if (expires == null) return null
        val s = Duration.between(now, expires).seconds
        return when {
            s <= 0 -> "Expired"
            s < 3600 -> "%d:%02d left".format(s / 60, s % 60)
            s < 86_400 -> "${s / 3600} h ${s % 3600 / 60} min left"
            else -> "${s / 86_400} d left"
        }
    }

    /** The share of the answer time that is left, 0..1 (for a progress bar); null without both times. */
    fun remaining(m: AgentMsg, now: Instant = Instant.now()): Float? {
        val from = m.createdAt ?: return null
        val to = m.expiresAt ?: return null
        val all = Duration.between(from, to).toMillis()
        if (all <= 0) return null
        return (Duration.between(now, to).toMillis().toFloat() / all).coerceIn(0f, 1f)
    }

    /** The title of the `alert` a PC broadcasts for a message (server: xtAlertTitle(agent, verb + title)). */
    fun alertTitle(m: AgentMsg): String {
        val title = when (m.kind) {
            AgentMsg.QUESTION -> "asks: "
            AgentMsg.REPORT -> "report: "
            else -> ""
        } + m.title
        return if (m.agent.isEmpty() || title.startsWith(m.agent, ignoreCase = true)) title else "${m.agent}: $title"
    }

    /**
     * The message an `alert` from a PC is about: the newest one of that PC whose broadcast title is [alertTitle]
     * and that is at most [maxAge] old. Null = an ordinary alert (not from an agent, or already gone).
     */
    fun forAlert(msgs: List<AgentMsg>, alertTitle: String, now: Instant = Instant.now(), maxAge: Duration = Duration.ofMinutes(5)): AgentMsg? =
        msgs.filter { alertTitle(it) == alertTitle.trim() && recent(it, now, maxAge) }.maxByOrNull { it.createdAt ?: Instant.EPOCH }

    private fun recent(m: AgentMsg, now: Instant, maxAge: Duration): Boolean {
        val at = m.createdAt ?: return false
        return Duration.between(at, now) <= maxAge
    }

    /** What an answer may be: one of the options, or any text when the question allows it. Null = fine, else why not. */
    fun answerProblem(m: AgentMsg, answer: String, now: Instant = Instant.now()): String? = when {
        !isOpen(m, now) -> "This question is closed"
        answer.isBlank() -> "Write an answer first"
        !m.allowText && answer.trim() !in m.options -> "Choose one of the answers"
        else -> null
    }

    /** What to tell the user for an error answer from the agent-messages API. */
    fun errorText(code: Int, message: String, pcName: String): String = when {
        code == 0 -> "$pcName isn't in reach"
        code == 403 -> "$pcName doesn't share notifications with this phone. On $pcName: Orbit › Settings › Paired devices › this phone › allow Notifications."
        code == 404 && message.contains("no such message", ignoreCase = true) -> "That message is gone"
        code == 404 || code == 405 -> "$pcName needs a newer Orbit for agent messages."
        code == 409 -> message.replaceFirstChar { it.uppercase() }.ifBlank { "It was answered already" }
        else -> message
    }
}
