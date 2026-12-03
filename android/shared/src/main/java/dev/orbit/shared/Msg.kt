// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.jsonObject
import java.net.URLDecoder
import java.security.SecureRandom
import kotlin.math.asin
import kotlin.math.cos
import kotlin.math.pow
import kotlin.math.sin
import kotlin.math.sqrt

// Messages (PROTOCOL 10). The body stays a raw JsonObject on the envelope so unknown types pass through agents
// untouched; read it with [Msg.bodyAs] and build one with [Msgs.create].

/**
 * Envelope. [to] is a device id or [Msgs.ALL]. [from] / [fromName] are set by the agents (PROTOCOL 19.3);
 * [origin] = "local" only when the user created it at a PC's own dashboard, else "remote" (null from older agents).
 * [relayedBy] = the paired PC that relayed another device's message, set by the receiving agent (PROTOCOL 19.3):
 * such a message never gets the trust of the PC named in [from].
 */
@Serializable
data class Msg(
    val id: String,
    val type: String,
    val from: String,
    val fromName: String = "",
    val to: String = Msgs.ALL,
    val time: String = Times.now(),
    val body: JsonObject = JsonObject(emptyMap()),
    val origin: String? = null,
    val relayedBy: String? = null,
) {
    val isLocalOrigin: Boolean get() = origin == Msgs.ORIGIN_LOCAL

    /** Relayed by a PC other than the sender: [from] is unverified, so PC trust for [from] never applies. */
    val isRelayed: Boolean get() = !relayedBy.isNullOrEmpty() && relayedBy != from
}

inline fun <reified T> Msg.bodyAs(): T? = runCatching { OrbitJson.decodeFromJsonElement<T>(body) }.getOrNull()

/** `notification` (phone listener → everyone). [key] is the StatusBarNotification key on the sending phone. */
@Serializable
data class NotificationBody(
    val key: String,
    val pkg: String = "",
    val app: String = "",
    val title: String = "",
    val text: String = "",
    val category: String? = null,
    /** PROTOCOL 38: an ongoing order-tracking notification (a delivery app's), with its bar when it shows one. */
    val live: Boolean = false,
    val progress: Int = 0,
    val progressMax: Int = 0,
    /** PROTOCOL 47: the buttons a paired PC may press ([NotifActions]); empty when the phone keeps them to itself. */
    val actions: List<NotifActionInfo> = emptyList(),
)

/**
 * One button of a notification (PROTOCOL 47). [index] = its place in the notification's actions on the phone; [reply] =
 * it takes typed text; [hint] = the app's meaning ([NotifActions.hint]), when it says.
 */
@Serializable
data class NotifActionInfo(val index: Int, val title: String, val reply: Boolean = false, val hint: String? = null)

/** `notification_action` (paired PC → the phone that owns [key]): press [index] (labelled [title]), with [text] for a reply. */
@Serializable
data class NotificationActionBody(val requestId: String = "", val key: String, val index: Int, val title: String = "", val text: String? = null)

/** `notification_action_result` (phone → the PC that asked). [error]: short, user-facing. */
@Serializable
data class NotificationActionResultBody(val requestId: String, val key: String = "", val ok: Boolean, val error: String? = null)

/** `notification_removed` / `notification_dismiss`. */
@Serializable
data class NotificationKeyBody(val key: String)

/** `ring` / `ring_stop`: [target] = accessory device id (`acc:bt:…`); null = the receiver itself. */
@Serializable
data class RingBody(val target: String? = null)

/**
 * `clipboard`, at most [Msgs.MAX_CLIPBOARD] bytes. v1.3 (PROTOCOL 15): [auto] = automatic sync (set silently),
 * [hash] = [sha256Hex] of [text] for echo suppression. [sensitive]: the sender flagged it as a code / secret.
 */
@Serializable
data class ClipboardBody(
    val text: String, val auto: Boolean? = null, val hash: String? = null, val sensitive: Boolean? = null,
    /** PROTOCOL 41: an image clip ([text] ""; [hash] = its [ClipImages.pixelKey]). */
    val image: ClipImageRef? = null,
)

/** `share`. kind url | text | file; files: [fileId] on agent [via] (`GET /api/files/{fileId}`). */
@Serializable
data class ShareBody(
    val kind: String,
    val url: String? = null,
    val text: String? = null,
    val name: String? = null,
    val size: Long? = null,
    val fileId: String? = null,
    val via: String? = null,
    /** PROTOCOL 43: the file's SHA-256 (hex) when the sender knows it. */
    val sha256: String? = null,
    /** PROTOCOL 43.3, one file of a folder send: the folder's name, the file's '/' path inside it, the send's id, its file count. */
    val folder: String? = null,
    val rel: String? = null,
    val batch: String? = null,
    val count: Int? = null,
    /** A folder send's bytes in all. */
    val total: Long? = null,
)

/**
 * `alert` (left-behind, low battery…). [kind] [Msgs.ALERT_APP]: a notification like an app's (a PC extension's, a
 * job's), named [app], which "In Orbit only" keeps in Orbit (PROTOCOL 33); null = one of Orbit's own notices.
 */
@Serializable
data class AlertBody(val title: String, val text: String = "", val deviceId: String? = null, val kind: String? = null, val app: String? = null)

// --- v1.2 SMS & calls (PROTOCOL 14) ---

/** `sms`: one received/sent SMS. [time] RFC3339. */
@Serializable
data class SmsBody(
    val threadId: String,
    val address: String,
    val name: String? = null,
    val body: String,
    val time: String,
    val inbound: Boolean,
)

@Serializable
data class SmsMessage(val body: String, val time: String, val inbound: Boolean)

@Serializable
data class SmsThread(val threadId: String, val address: String, val name: String? = null, val messages: List<SmsMessage> = emptyList())

/** `sms_sync`: ≤ [Msgs.SMS_THREADS] threads × last [Msgs.SMS_PER_THREAD] messages, newest first. */
@Serializable
data class SmsSyncBody(val threads: List<SmsThread> = emptyList())

/** `sms_send`. */
@Serializable
data class SmsSendBody(val requestId: String = "", val address: String, val body: String)

/** `call`: state ringing | offhook | idle; [callId] stays the same from the first non-idle state to idle. */
@Serializable
data class CallBody(
    val callId: String,
    val state: String,
    val number: String? = null,
    val name: String? = null,
    val incoming: Boolean = false,
    val time: String = Times.now(),
    // --- calendar/timers/focus (PROTOCOL 25.3) ---
    /** True when the caller is a starred contact (focus lets starred callers through); omitted otherwise. */
    val starred: Boolean? = null,
)

/** `call_action`: answer | decline | hangup | dial ([number] for dial). */
@Serializable
data class CallActionBody(val callId: String? = null, val action: String, val number: String? = null)

// --- v1.5 contacts & recent calls (PROTOCOL 17) ---

/** One number of a contact; [label] = localized type ("Mobile", "Work", custom label…). */
@Serializable
data class ContactNumber(val number: String, val label: String = "")

@Serializable
data class Contact(val id: String, val name: String, val starred: Boolean = false, val numbers: List<ContactNumber> = emptyList())

/** A call-log entry: [type] in | out | missed, [time] RFC3339. */
@Serializable
data class RecentCall(val number: String, val name: String? = null, val type: String, val time: String, val durationSec: Long = 0)

/** `contacts_sync`: contacts with a number (≤ [Contacts.MAX_CONTACTS]), newest recents (≤ [Contacts.MAX_RECENTS]). */
@Serializable
data class ContactsSyncBody(val contacts: List<Contact> = emptyList(), val recents: List<RecentCall> = emptyList())

/** Pure helpers for building `contacts_sync` on the phone. */
object Contacts {
    const val MAX_CONTACTS = 3000
    const val MAX_RECENTS = 50
    /** Push after a call ends at most this often. */
    const val PUSH_INTERVAL_MS = 60_000L
    /** Wait after a call ends so the system has written the call-log row. */
    const val CALL_LOG_SETTLE_MS = 3_000L

    /** One row of ContactsContract's phone table (a contact appears once per number). */
    data class Row(val id: String, val name: String, val starred: Boolean, val number: String, val label: String)

    fun digits(number: String): String = number.filter { it.isDigit() }

    /**
     * Groups [rows] by contact id (first-seen order), drops blank numbers and duplicates of the same digits
     * (e.g. "+1 555-0100" and "+15550100"), drops contacts left without a number, caps at [MAX_CONTACTS].
     */
    fun merge(rows: Sequence<Row>): List<Contact> {
        val out = LinkedHashMap<String, Pair<Row, MutableList<ContactNumber>>>()
        val seen = HashMap<String, MutableSet<String>>()
        for (r in rows) {
            val n = r.number.trim()
            val d = digits(n)
            if (d.isEmpty()) continue
            val e = out[r.id] ?: if (out.size < MAX_CONTACTS) (r to mutableListOf<ContactNumber>()).also { out[r.id] = it } else continue
            if (seen.getOrPut(r.id) { HashSet() }.add(d)) e.second += ContactNumber(n, r.label)
        }
        return out.values.map { (r, nums) -> Contact(r.id, r.name.ifBlank { nums.first().number }, r.starred, nums) }
    }

    /** Delay before the next post-call push so pushes are ≥ [PUSH_INTERVAL_MS] apart (and ≥ the settle time). */
    fun pushDelayMs(lastPushMs: Long, nowMs: Long): Long =
        maxOf(CALL_LOG_SETTLE_MS, lastPushMs + PUSH_INTERVAL_MS - nowMs)
}

/**
 * `media_control` (PROTOCOL 22.2, agent → phone): [action] one of [MediaControl] TRANSPORT, `volume` ([value] 0..100)
 * or `output_picker`; [positionMs] for `seek`. Phones accept it only from paired PCs.
 */
@Serializable
data class MediaControlBody(val action: String, val positionMs: Long? = null, val value: Int? = null)

/** `GET /api/inbox` reply. */
@Serializable
data class InboxResponse(val msgs: List<Msg> = emptyList())

/** `POST /api/files` reply. */
@Serializable
data class FileUpload(val fileId: String, val name: String = "", val size: Long = 0, val sha256: String? = null)

@Serializable
data class UploadCreate(val name: String, val size: Long, val to: String? = null)

@Serializable
data class UploadDone(val sha256: String? = null)

@Serializable
data class ShaBody(val sha256: String? = null)

/** PROTOCOL 43.1: a resumable upload on an agent; [fileId] once it is done. */
@Serializable
data class UploadSession(val uploadId: String, val offset: Long = 0, val size: Long = 0, val fileId: String? = null)

object Msgs {
    const val ALL = "*"

    const val NOTIFICATION = "notification"
    const val NOTIFICATION_REMOVED = "notification_removed"
    const val NOTIFICATION_DISMISS = "notification_dismiss"
    /** PROTOCOL 47: [NotificationActionBody], paired PC → phone; answered with [NOTIFICATION_ACTION_RESULT]. */
    const val NOTIFICATION_ACTION = "notification_action"
    const val NOTIFICATION_ACTION_RESULT = "notification_action_result"
    const val RING = "ring"
    const val RING_STOP = "ring_stop"
    const val CLIPBOARD = "clipboard"
    const val SHARE = "share"
    const val ALERT = "alert"
    /** [AlertBody.kind] of an app-like alert (PROTOCOL 33). */
    const val ALERT_APP = "app"
    const val SMS = "sms"
    const val SMS_SYNC = "sms_sync"
    const val SMS_REQUEST = "sms_request"
    const val SMS_SEND = "sms_send"
    const val CALL = "call"
    const val CALL_ACTION = "call_action"
    const val CONTACTS_REQUEST = "contacts_request"
    const val CONTACTS_SYNC = "contacts_sync"
    const val MEDIA_CONTROL = "media_control"
    /** PROTOCOL 29.4, paired PC → phone: [MediaLinkBody]; expires from the inbox after 2 min. */
    const val MEDIA_LINK = "media_link"
    /** PROTOCOL 31.1, paired PC → phone: [PcShotBody] announcing a screenshot whose bytes follow as a `share` file. */
    const val PC_SHOT = "pc_shot"
    /** PROTOCOL 31.4: a linked phone's screenshot announcement (same body as [PC_SHOT]); its bytes follow as a `share` file. */
    const val PHONE_SHOT = "phone_shot"
    /** PROTOCOL 45, paired PC → phone: [PhotosReqBody] (a page of photos, one photo, or a delete); expires after 2 min. */
    const val PHOTOS_REQ = "photos_req"
    // --- calendar/timers/focus (PROTOCOL 25) ---
    /** Phone → its PCs, to "*": [CalendarSyncBody] (never accepted from phones). */
    const val CALENDAR_SYNC = "calendar_sync"
    /** To "*": a [Timer], or a [TimerStop]. */
    const val TIMER = "timer"
    /** To "*": [FocusBody]. */
    const val FOCUS = "focus"
    // --- end calendar/timers/focus ---
    // ---- Smart triggers (PROTOCOL 26) ----
    /** Phone → "*": [HomeStateBody]. */
    const val HOME_STATE = "home_state"
    /** Phone → "*": [AccessoryStateBody]. */
    const val ACCESSORY_STATE = "accessory_state"
    /** Paired PC → phone: [LeftBehindAlertsBody]. */
    const val LEFT_BEHIND_ALERTS = "left_behind_alerts"
    // ---- end Smart triggers ----

    const val RECENT_IN = "in"
    const val RECENT_OUT = "out"
    const val RECENT_MISSED = "missed"

    const val CALL_RINGING = "ringing"
    const val CALL_OFFHOOK = "offhook"
    const val CALL_IDLE = "idle"
    const val CALL_ANSWER = "answer"
    const val CALL_DECLINE = "decline"
    const val CALL_HANGUP = "hangup"
    const val CALL_DIAL = "dial"

    /**
     * PROTOCOL 19.6 confirm over the lock screen: Allow of [type] (`sms_send` / `notification_action` / `call_action` with [callAction]) needs
     * an unlock first — nobody at a locked phone texts or dials on a PC's behalf. Answering a ringing call doesn't.
     */
    fun unlockToAllow(type: String, callAction: String?): Boolean =
        type == SMS_SEND || type == NOTIFICATION_ACTION || (type == CALL_ACTION && callAction == CALL_DIAL)
    const val SMS_THREADS = 40
    const val SMS_PER_THREAD = 30

    const val SHARE_URL = "url"
    const val SHARE_TEXT = "text"
    const val SHARE_FILE = "file"

    const val ORIGIN_LOCAL = "local"
    const val ORIGIN_REMOTE = "remote"

    const val MAX_CLIPBOARD = 1_000_000
    /** Inbox sanity caps (PROTOCOL 19): msgs per reply, serialized body size, field lengths. */
    const val MAX_INBOX_MSGS = 500
    const val MAX_BODY_CHARS = 1_200_000
    const val MAX_SMS_SYNC_CHARS = 8_000_000
    const val MAX_URL = 8192
    /** Received files: never more than this, and never more than announced (PROTOCOL 43: 8 GB). */
    const val MAX_FILE = 8L shl 30
    /** Bigger files are only saved after the user taps "Save". */
    const val ASK_FILE = 25L shl 20
    /** Long-poll wait the agent honours (max 25 s). */
    const val INBOX_WAIT_SEC = 25

    private val random = SecureRandom()

    /** 16 random hex chars. */
    fun newId(): String = ByteArray(8).also { random.nextBytes(it) }.joinToString("") { "%02x".format(it) }

    inline fun <reified T> create(type: String, from: String, fromName: String, to: String, body: T): Msg =
        Msg(newId(), type, from, fromName, to, Times.now(), OrbitJson.encodeToJsonElement(body).jsonObject)

    /** Text kept under [MAX_CLIPBOARD] UTF-8 bytes (cut on a char boundary). */
    fun clip(text: String): String {
        if (text.length * 3 <= MAX_CLIPBOARD) return text
        val bytes = text.encodeToByteArray()
        return if (bytes.size <= MAX_CLIPBOARD) text else bytes.copyOf(MAX_CLIPBOARD).decodeToString().trimEnd('�')
    }

    /**
     * Drops envelopes with oversized or malformed parts (ids, names, bodies) and keeps at most
     * [MAX_INBOX_MSGS]; [fromName] is cut to 64 chars without control characters.
     */
    fun withinCaps(msgs: List<Msg>): List<Msg> = msgs.asSequence().take(MAX_INBOX_MSGS).filter { m ->
        m.id.length in 1..64 && m.type.length in 1..40 && m.from.length in 1..128 && m.to.length <= 128 &&
            m.body.toString().length <= (if (m.type == SMS_SYNC || m.type == CONTACTS_SYNC) MAX_SMS_SYNC_CHARS else MAX_BODY_CHARS)
    }.map { m ->
        val name = m.fromName.filterNot { it.isISOControl() }.take(64)
        if (name == m.fromName) m else m.copy(fromName = name)
    }.toList()

    /** The scheme of [url] is http or https (anything else — intent:, file:, content:, javascript: — is refused). */
    fun isWebUrl(url: String): Boolean {
        val t = url.trim()
        if (t.length > MAX_URL || t.any { it.isWhitespace() || it.isISOControl() }) return false
        val scheme = t.substringBefore(':', "").lowercase()
        return (scheme == "http" || scheme == "https") && t.substring(scheme.length).startsWith("://") && webHost(t) != null
    }

    /** Host part of an http(s) [url] for display ("example.com"); null when there is none. */
    fun webHost(url: String): String? = url.trim().substringAfter("://", "").substringBefore('/').substringBefore('?')
        .substringBefore('#').substringAfterLast('@').let { hp ->
            if (hp.startsWith("[")) hp.substringBefore(']') + "]" else hp.substringBefore(':')
        }.lowercase().takeIf { it.isNotBlank() }

    /** A shared text that is a single http(s) link → `url`, else `text`. */
    fun shareKindOf(text: String): String {
        val t = text.trim()
        val isUrl = (t.startsWith("http://", true) || t.startsWith("https://", true)) && t.none { it.isWhitespace() }
        return if (isUrl) SHARE_URL else SHARE_TEXT
    }

    /** File name from `Content-Disposition` (`filename*=UTF-8''…` preferred over `filename="…"`), path parts removed. */
    fun fileNameFromDisposition(header: String?): String? {
        if (header.isNullOrBlank()) return null
        val parts = header.split(';').map { it.trim() }
        val star = parts.firstOrNull { it.startsWith("filename*=", true) }?.substringAfter('=')?.let { v ->
            val enc = v.substringAfter("''", v)
            runCatching { URLDecoder.decode(enc.replace("+", "%2B"), "UTF-8") }.getOrNull()
        }
        val plain = parts.firstOrNull { it.startsWith("filename=", true) }?.substringAfter('=')?.trim()?.removeSurrounding("\"")
        return safeFileName(star ?: plain)
    }

    /** Last path segment, without control chars and characters Android/Windows reject; null when nothing is left. */
    fun safeFileName(name: String?): String? = name?.substringAfterLast('/')?.substringAfterLast('\\')
        ?.filterNot { it.isISOControl() || it in "<>:\"|?*" }?.trim()?.trimStart('.')?.take(180)?.takeIf { it.isNotBlank() }
}

/** Phone-number rules for SMS / calls run on behalf of another device (PROTOCOL 19.6). */
object PhoneNumbers {
    /**
     * Normalizes [raw] for an SMS / dial request: spaces, dashes, dots and parentheses are dropped; what remains must
     * be digits with an optional leading `+` (no `*`, `#`, `,`, `;` — no USSD / MMI codes, no pauses). Null = refuse.
     */
    fun sanitize(raw: String?): String? {
        val t = raw?.trim()?.filterNot { it == ' ' || it == '-' || it == '.' || it == '(' || it == ')' }.orEmpty()
        val digits = t.removePrefix("+")
        if (digits.isEmpty() || digits.length > 20 || !digits.all { it in '0'..'9' }) return null
        return t
    }
}

/** One-time-code redaction for forwarded SMS and notifications (PROTOCOL 19.6, "Forward one-time codes" off). */
object Otp {
    private val KEYWORDS = Regex(
        "(?i)\\b(otp|one[- ]?time|verification|verify|security code|passcode|pass code|login code|sign[- ]?in code|" +
            "auth(entication)? code|2fa|code|pin|kod|código|codice|einmal)\\b",
    )
    private val CODE = Regex("(?<![\\p{L}\\d])(?:\\d[ -]?){3,7}\\d(?![\\p{L}\\d])|(?<![\\p{L}\\d])(?=[A-Z0-9]*\\d)[A-Z0-9]{4,8}(?![\\p{L}\\d])")
    private const val MASK = "••••••"

    /** [text] mentions a one-time code (keyword + a 4–8 char code). */
    fun looksLikeOtp(text: String): Boolean = KEYWORDS.containsMatchIn(text) && CODE.containsMatchIn(text)

    /** Codes in [text] replaced by dots when it looks like a one-time-code message; else [text] unchanged. */
    fun redact(text: String): String = if (looksLikeOtp(text)) CODE.replace(text, MASK) else text

    /**
     * A notification's [title] and [text] decided together: "Verification code" over "482913" is a code message even
     * though neither line is one alone. Codes are masked in both when the pair looks like one.
     */
    fun redact(title: String, text: String): Pair<String, String> =
        if (looksLikeOtp("$title\n$text")) CODE.replace(title, MASK) to CODE.replace(text, MASK) else title to text

    /**
     * Received clipboard text to treat as secret (Android 13+ EXTRA_IS_SENSITIVE, no preview): the sender [flagged] it,
     * it reads like a one-time-code message, or the whole clip is one 4–8 character code ("482913").
     */
    fun sensitiveClip(text: String, flagged: Boolean?): Boolean =
        flagged == true || looksLikeOtp(text) || CODE.matchEntire(text.trim()) != null
}

/** Great-circle distance (haversine), metres. */
object Geo {
    private const val EARTH_M = 6_371_000.0

    fun distanceM(a: Location, b: Location): Double {
        val dLat = Math.toRadians(b.lat - a.lat)
        val dLon = Math.toRadians(b.lon - a.lon)
        val h = sin(dLat / 2).pow(2) + cos(Math.toRadians(a.lat)) * cos(Math.toRadians(b.lat)) * sin(dLon / 2).pow(2)
        return 2 * EARTH_M * asin(sqrt(h.coerceIn(0.0, 1.0)))
    }
}

/** Phone alert rules (PROTOCOL 12). */
object Alerts {
    const val LOW_BATTERY = 15
    const val LEFT_BEHIND_M = 200.0
    /** How long after a disconnect walking away still alerts. Long because the geofence costs no extra fixes. */
    const val LEFT_BEHIND_WINDOW_MS = 2 * 60 * 60_000L
    /** Fallback polling step when no geofence can be registered (no background location / Play services). */
    const val LEFT_BEHIND_STEP_MS = 5 * 60_000L
    /** Fallback polling stops earlier than the geofence: each step costs a fix. */
    const val LEFT_BEHIND_POLL_MS = 30 * 60_000L

    private fun low(b: Battery?) = b != null && !b.charging && b.level <= LOW_BATTERY
    private fun full(b: Battery?) = b != null && b.plugged && b.level >= 100

    /** [cur] just crossed into ≤ 15 % without charging (once per crossing; unknown [prev] never alerts). */
    fun lowBatteryCrossed(prev: Battery?, cur: Battery?): Boolean = prev != null && low(cur) && !low(prev)

    /** [cur] just reached 100 % while plugged. */
    fun fullyCharged(prev: Battery?, cur: Battery?): Boolean = prev != null && full(cur) && !full(prev)

    /**
     * Left-behind: the phone is more than 200 m from the disconnect [spot]. The fix's accuracy (capped at 100 m) is
     * added so a coarse cell fix at home does not trigger it.
     */
    fun leftBehind(spot: Location, now: Location): Boolean =
        Geo.distanceM(spot, now) > LEFT_BEHIND_M + (now.accuracyM ?: 0).coerceAtMost(100)

    /** Geofence radius around a disconnect [spot]: 200 m plus the spot's own accuracy (capped at 100 m). */
    fun fenceRadiusM(spot: Location): Float = (LEFT_BEHIND_M + (spot.accuracyM ?: 0).coerceIn(0, 100)).toFloat()

    /**
     * The device that has [accessoryId] connected right now when that is not this phone ([selfId]): buds that moved
     * to a laptop, a watch now on the other phone. Such an accessory is not left behind. Null when none does.
     */
    fun heldElsewhere(devices: List<Device>, accessoryId: String, selfId: String): Device? {
        val acc = devices.firstOrNull { it.id == "acc:$accessoryId" && it.connected == true } ?: return null
        val parent = acc.parentId?.takeIf { it != selfId } ?: return null
        return devices.firstOrNull { it.id == parent } ?: Device(id = parent, name = parent)
    }

    /** Same Wi-Fi access point as at the disconnect: the phone has not really left (GPS drift indoors). */
    fun sameAccessPoint(anchor: String?, now: String?): Boolean = anchor != null && anchor.equals(now, ignoreCase = true)

    /** Accessory kinds whose left-behind alert is on by default. */
    val LEFT_BEHIND_KINDS = setOf(Kinds.WATCH, Kinds.EARBUDS, Kinds.HEADPHONES)
}
