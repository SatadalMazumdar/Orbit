// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlinx.serialization.encodeToString
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class NotifActionsTest {

    @Test
    fun choosesPressableButtons() {
        val got = NotifActions.choose(listOf(
            NotifActions.Candidate("Reply", freeForm = true, semantic = 1),
            NotifActions.Candidate("Mark as read", semantic = 2),
            NotifActions.Candidate("Open", opensActivity = true),
            NotifActions.Candidate("Smart", contextual = true),
            NotifActions.Candidate("Approve", authRequired = true),
            NotifActions.Candidate("Yes / No", otherInput = true),
            NotifActions.Candidate("Dead", hasIntent = false),
            NotifActions.Candidate("  ‮ "),
            NotifActions.Candidate("Answer\u0000 me", freeForm = true, otherInput = true),
        ))
        assertEquals(listOf(
            NotifActionInfo(0, "Reply", reply = true, hint = "reply"),
            NotifActionInfo(1, "Mark as read", hint = "mark_read"),
            NotifActionInfo(8, "Answer me", reply = true, hint = "reply"),
        ), got)
    }

    @Test
    fun beforeAndroid12OnlyRepliesAndMeaningfulButtons() {
        val got = NotifActions.choose(listOf(
            NotifActions.Candidate("Reply", freeForm = true, activityKnown = false),
            NotifActions.Candidate("Mark as read", semantic = 2, activityKnown = false),
            NotifActions.Candidate("Open chat", activityKnown = false), // might open a screen: not offered
        ))
        assertEquals(listOf(0, 1), got.map { it.index })
    }

    @Test
    fun labelsWithCodesHideButtons() {
        assertTrue(NotifActions.labelsLeakCode("Bank", "Sign in", listOf("Copy 482913")))
        assertTrue(NotifActions.labelsLeakCode("", "482913", listOf("Copy code")))
        assertFalse(NotifActions.labelsLeakCode("Ann", "dinner at 7?", listOf("Reply", "Mark as read")))
        assertFalse(NotifActions.labelsLeakCode("Ann", "dinner", emptyList()))
    }

    @Test
    fun protectedApps() {
        for (p in listOf("com.phonepe.app", "com.google.android.apps.nbu.paisa.user", "net.one97.paytm", "com.chase.sig.android",
            "com.revolut.revolut", "co.uk.getmondo", "com.americanexpress.android.acctsvcs.us", "com.paypal.android.p2pmobile",
            "com.google.android.apps.authenticator2", "com.azure.authenticator", "com.chase.newapp", "com.example.mybank"))
            assertTrue(ProtectedApps.byName(p), p)
        assertTrue(ProtectedApps.byName("com.example.app", "Acme Wallet"))
        assertFalse(ProtectedApps.byName("com.whatsapp", "WhatsApp"))
        assertFalse(ProtectedApps.byName("org.telegram.messenger", "Telegram"))
    }

    @Test
    fun capsCountAndLabels() {
        val many = (0 until 10).map { NotifActions.Candidate("B$it") }
        assertEquals((0 until NotifActions.MAX).toList(), NotifActions.choose(many).map { it.index })
        assertEquals(NotifActions.MAX_TITLE, NotifActions.choose(listOf(NotifActions.Candidate("x".repeat(100))))[0].title.length)
        assertNull(NotifActions.hint(0))
        assertEquals("call", NotifActions.hint(10))
    }

    @Test
    fun offeredOnlyWhenSafe() {
        assertTrue(NotifActions.offered(enabled = true, protectedApp = false, codeHidden = false))
        assertFalse(NotifActions.offered(enabled = false, protectedApp = false, codeHidden = false))
        assertFalse(NotifActions.offered(enabled = true, protectedApp = true, codeHidden = false))
        assertFalse(NotifActions.offered(enabled = true, protectedApp = false, codeHidden = true))
    }

    @Test
    fun checksRequests() {
        val offered = listOf(NotifActionInfo(0, "Reply", reply = true, hint = "reply"), NotifActionInfo(2, "Mark as read"))
        fun req(i: Int, title: String = "", text: String? = null) = NotificationActionBody("r", "k", i, title, text)
        assertEquals(NotifActions.ERR_GONE, NotifActions.check(null, req(0, text = "hi")))
        assertEquals(NotifActions.ERR_BUTTON, NotifActions.check(offered, req(1)))
        assertEquals(NotifActions.ERR_CHANGED, NotifActions.check(offered, req(0, "Antworten", "hi")))
        assertEquals(NotifActions.ERR_EMPTY, NotifActions.check(offered, req(0, "Reply", "  ")))
        assertEquals(NotifActions.ERR_EMPTY, NotifActions.check(offered, req(0)))
        assertEquals(NotifActions.ERR_LONG, NotifActions.check(offered, req(0, text = "x".repeat(NotifActions.MAX_REPLY + 1))))
        assertNull(NotifActions.check(offered, req(0, "Reply", "on my way")))
        assertNull(NotifActions.check(offered, req(2, "Mark as read")))
        assertNull(NotifActions.check(offered, req(2, text = "text on a plain button is ignored")))
    }

    @Test
    fun decidesLikeSmsSend() {
        assertEquals(Decision.ALLOW, NotifActions.decide(pairedPc = true, localOrigin = true, relayed = false))
        assertEquals(Decision.ASK, NotifActions.decide(pairedPc = true, localOrigin = false, relayed = false))
        assertEquals(Decision.DENY, NotifActions.decide(pairedPc = true, localOrigin = true, relayed = true))
        assertEquals(Decision.DENY, NotifActions.decide(pairedPc = false, localOrigin = true, relayed = false))
    }

    @Test
    fun oldRequestsExpire() {
        assertTrue(NotifActions.expired(null, 10_000_000)) // no readable time: never pressed
        assertFalse(NotifActions.expired(10_000_000 - NotifActions.MAX_AGE_MS, 10_000_000))
        assertTrue(NotifActions.expired(10_000_000 - NotifActions.MAX_AGE_MS - 1, 10_000_000))
    }

    @Test
    fun storeIsBoundedAndExpires() {
        val s = NotifActionStore<String>(max = 3, ttlMs = 1000)
        val a = listOf(NotifActionInfo(0, "Reply", reply = true), NotifActionInfo(1, "Read"))
        for (i in 1..4) s.put("k$i", "p", a, mapOf(0 to "h0", 1 to "h1", 5 to "extra"), now = i.toLong())
        assertEquals(3, s.size)
        assertNull(s.get("k1", 10)) // the oldest went first
        val e = s.get("k4", 10)!!
        assertEquals(mapOf(0 to "h0", 1 to "h1"), e.handles) // only offered buttons keep a handle
        s.put("k2", "p", a, emptyMap(), now = 20) // reposted: newest again
        s.put("k5", "p", a, emptyMap(), now = 21)
        assertNull(s.get("k3", 21))
        assertTrue(s.get("k2", 21) != null)
        assertNull(s.get("k4", 2000)) // expired
        s.put("k2", "p", emptyList(), emptyMap(), now = 22) // no buttons any more: forgotten
        assertNull(s.get("k2", 22))
        s.remove("k5")
        assertNull(s.get("k5", 22))
    }

    @Test
    fun wireFormat() {
        val b = NotificationBody("k", "org.chat", "Chat", "Ann", "hi", actions = listOf(NotifActionInfo(0, "Reply", true, "reply")))
        val json = OrbitJson.encodeToString(b)
        assertTrue(""""actions":[{"index":0,"title":"Reply","reply":true,"hint":"reply"}]""" in json, json)
        assertEquals(emptyList(), OrbitJson.decodeFromString<NotificationBody>("""{"key":"k"}""").actions)
        val r = OrbitJson.decodeFromString<NotificationActionBody>("""{"requestId":"r1","key":"k","index":2,"title":"Read","extra":1}""")
        assertEquals(NotificationActionBody("r1", "k", 2, "Read", null), r)
        assertTrue(Msgs.unlockToAllow(Msgs.NOTIFICATION_ACTION, null))
    }
}
