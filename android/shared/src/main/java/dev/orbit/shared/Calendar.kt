// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable

// Calendar on the PCs' island (PROTOCOL 25.1): the phone's next 24 h of events as `calendar_sync`, and the pure rules
// for building that body (limits, filtering, order) and for finding an event's meeting link.

/** One event instance of `calendar_sync` (PROTOCOL 25.1); [start] / [end] RFC3339 UTC. */
@Serializable
data class CalendarEvent(
    val id: String,
    val title: String,
    val start: String,
    val end: String,
    val location: String? = null,
    val url: String? = null,
    val busy: Boolean = false,
)

/** `calendar_sync` (phone → its PCs, to `*`): the phone's whole list, replacing the last one; empty = forget them. */
@Serializable
data class CalendarSyncBody(val events: List<CalendarEvent> = emptyList(), val at: String = "")

/** PROTOCOL 25.1: builds `calendar_sync` from the rows of `CalendarContract.Instances`. */
object CalendarSync {
    const val MAX_EVENTS = 100
    const val MAX_ID = 64
    const val MAX_TITLE = 200
    const val MAX_LOCATION = 200
    /** How far ahead the phone reads. */
    const val WINDOW_MS = 24 * 60 * 60_000L
    /** While the switch is on, the list is sent this often (and on every change, [MIN_GAP_MS] apart). */
    const val PERIOD_MS = 15 * 60_000L
    const val MIN_GAP_MS = 10_000L

    /** One instance as read from the provider (times epoch ms). */
    data class Row(
        val eventId: Long,
        val begin: Long,
        val end: Long,
        val title: String?,
        val location: String?,
        val description: String?,
        val allDay: Boolean,
        val busy: Boolean,
        val cancelled: Boolean,
        val declined: Boolean,
    )

    /** Event id + begin: stable for one occurrence (a recurring event's instances differ by begin). */
    fun idOf(r: Row): String = "${r.eventId}:${r.begin}".take(MAX_ID)

    /**
     * The body for [rows]: all-day, cancelled, declined, zero-length and already-ended ones dropped, earliest first,
     * at most [MAX_EVENTS]; titles ≤ [MAX_TITLE] (empty → "Busy"), locations ≤ [MAX_LOCATION], meeting link per
     * [MeetingLinks.find]. Duplicate ids (the same instance twice) are kept once.
     */
    fun build(rows: Sequence<Row>, nowMs: Long): CalendarSyncBody {
        val seen = HashSet<String>()
        val events = rows.filter { !it.allDay && !it.cancelled && !it.declined && it.end > it.begin && it.end > nowMs }
            .sortedWith(compareBy({ it.begin }, { it.end }, { it.eventId }))
            .filter { seen.add(idOf(it)) }
            .take(MAX_EVENTS)
            .map { r ->
                CalendarEvent(
                    id = idOf(r),
                    title = clean(r.title, MAX_TITLE) ?: "Busy",
                    start = Times.formatMillis(r.begin),
                    end = Times.formatMillis(r.end),
                    location = clean(r.location, MAX_LOCATION),
                    url = MeetingLinks.find(r.location, r.description),
                    busy = r.busy,
                )
            }.toList()
        return CalendarSyncBody(events, SyncMsgs.stamp(nowMs))
    }

    /** One line, no control characters, cut to [max]; null when nothing is left. */
    private fun clean(s: String?, max: Int): String? =
        s?.map { if (it.isISOControl()) ' ' else it }?.joinToString("")?.trim()?.take(max)?.trim()?.takeIf { it.isNotEmpty() }
}

/** PROTOCOL 25.1: an event's meeting link (Meet, Zoom, Teams, Webex; else any https link). */
object MeetingLinks {
    const val MAX_URL = 500
    private val HTTPS = Regex("https://[^\\s<>\"'`{}|\\\\^\\[\\]]+", RegexOption.IGNORE_CASE)
    private const val TRIM = ".,;:)>]\"'"

    /**
     * The first known meeting service link in [location], then in [description]; else the first other `https://` link
     * (location first). Trailing `.,;:)>]"'` trimmed; `http://` links and links over [MAX_URL] chars are never used.
     */
    fun find(location: String?, description: String?): String? {
        val links = links(location) + links(description)
        return links.firstOrNull { isMeeting(it) } ?: links.firstOrNull()
    }

    /** "Google Meet", "Zoom", "Microsoft Teams", "Webex"; null for other links. */
    fun service(url: String): String? {
        val host = Msgs.webHost(url) ?: return null
        return when {
            host == "meet.google.com" -> "Google Meet"
            host == "zoom.us" || host.endsWith(".zoom.us") -> "Zoom"
            host == "teams.microsoft.com" || host == "teams.live.com" -> "Microsoft Teams"
            host.endsWith(".webex.com") -> "Webex"
            else -> null
        }
    }

    private fun isMeeting(url: String) = service(url) != null

    private fun links(text: String?): List<String> {
        if (text.isNullOrBlank()) return emptyList()
        return HTTPS.findAll(text).map { it.value.trimEnd { c -> c in TRIM } }
            .filter { it.length <= MAX_URL && it.startsWith("https://", ignoreCase = true) && Msgs.isWebUrl(it) }
            .toList()
    }
}
