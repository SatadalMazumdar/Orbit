// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** PHONE-LINK 2–4: pairing QR, trust, action validation, tokens, relay signatures, left-behind rules. */
class PhoneLinkTest {
    private val pin = "jbrGZFtW7EwObdlxMWM1SSoSXWd3CUNaR8meiCrjL-Q"
    private val info = PhonePairInfo("android-0123456789abcdef", "Pixel 8 & co", "100.101.102.103", listOf("192.168.1.42"), PHONE_PORT, pin, "ABCDEFGH")

    @Test
    fun pairUriRoundTrip() {
        val uri = PhonePairUri.build(info)
        assertTrue(uri.startsWith("orbit://phone?v=1&"))
        assertEquals(info, PhonePairUri.parse(uri))
        assertTrue(PhonePairUri.isPhone(uri))
        assertFalse(PhonePairUri.isPhone("orbit://pair?v=3"))
        // LAN only (no Tailscale) is fine; neither is not.
        val lanOnly = info.copy(tsIp = "")
        assertEquals(lanOnly, PhonePairUri.parse(PhonePairUri.build(lanOnly)))
        assertNull(PhonePairUri.parse(PhonePairUri.build(info.copy(tsIp = "", lanIps = emptyList()))))
    }

    @Test
    fun pairUriRefusesWhatItCantTrust() {
        val ok = PhonePairUri.build(info)
        assertNull(PhonePairUri.parse(ok.replace("tsIp=100.101.102.103", "tsIp=8.8.8.8")))
        assertNull(PhonePairUri.parse(ok.replace("pin=$pin", "pin=short")))
        assertNull(PhonePairUri.parse(ok.replace("code=ABCDEFGH", "code=ABC")))
        assertNull(PhonePairUri.parse(ok.replace("v=1", "v=2")))
        assertNull(PhonePairUri.parse(ok.replace("id=android-0123456789abcdef", "id=")))
        // Public "LAN" addresses are dropped (and with no Tailscale address the code is refused).
        val pub = PhonePairUri.parse(ok.replace("lanIp=192.168.1.42", "lanIp=8.8.4.4"))
        assertEquals(emptyList(), pub!!.lanIps)
        assertNull(PhonePairUri.parse(PhonePairUri.build(info.copy(tsIp = "")).replace("192.168.1.42", "8.8.4.4")))
        assertNull(PhonePairUri.parse("orbit://phone?" + "x".repeat(3000)))
        assertEquals("Pixel 8 & co", PhonePairUri.parse(ok)!!.name)
    }

    @Test
    fun trustMatrix() {
        val all = PhonePerm.entries
        assertTrue(all.all { PhoneTrust.decide("full", it, true) == Decision.ALLOW })
        assertEquals(Decision.DENY, PhoneTrust.decide("control", PhonePerm.LOCATION, true))
        assertEquals(Decision.DENY, PhoneTrust.decide("control", PhonePerm.SHARE, true))
        assertEquals(Decision.ALLOW, PhoneTrust.decide("control", PhonePerm.SETTINGS, true))
        assertTrue(all.all { PhoneTrust.decide("ask", it, true) == Decision.ASK })
        // Switch off: only ring and sharing remain.
        assertEquals(Decision.ALLOW, PhoneTrust.decide("full", PhonePerm.RING, false))
        assertEquals(Decision.ALLOW, PhoneTrust.decide("full", PhonePerm.SHARE, false))
        assertEquals(Decision.DENY, PhoneTrust.decide("full", PhonePerm.MEDIA, false))
        assertEquals(Decision.DENY, PhoneTrust.decide("ask", PhonePerm.SETTINGS, false))
        assertEquals("full", PhoneTrust.clean("weird"))
        assertNull(PhoneTrust.msgPerm(Msgs.RING)) // no phone rings another (PhoneScope)
        assertNull(PhoneTrust.msgPerm(Msgs.RING_STOP))
        assertNull(PhoneTrust.msgPerm(Msgs.SMS_SEND))
        assertEquals(PhonePerm.SHARE, PhoneTrust.msgPerm(Msgs.CLIPBOARD))
    }

    @Test
    fun actionValidation() {
        assertNull(PhoneActions.problem(ActionRequest("sound_mode", mode = "vibrate")))
        assertNotNull(PhoneActions.problem(ActionRequest("sound_mode", mode = "loud")))
        assertNotNull(PhoneActions.problem(ActionRequest("volume_set", value = -1)))
        assertNull(PhoneActions.problem(ActionRequest("volume_set", value = 0)))
        assertNotNull(PhoneActions.problem(ActionRequest("media_seek")))
        assertNull(PhoneActions.problem(ActionRequest("locate", actionId = "a-b_C9")))
        assertNotNull(PhoneActions.problem(ActionRequest("locate", actionId = "x".repeat(65))))
        assertNotNull(PhoneActions.problem(ActionRequest("shutdown")))
        assertEquals("turn on the flashlight", PhoneActions.describe(ActionRequest("torch", on = true)))
        assertEquals(PhonePerm.SETTINGS, PhoneActions.perm("dnd"))
        assertNull(PhoneActions.perm("lock"))
    }

    @Test
    fun tokensAndRelaySignatures() {
        val t = Tokens.newToken()
        assertEquals(43, t.length)
        assertTrue(Tokens.plausible(t))
        assertFalse(Tokens.plausible("a b"))
        val h = Tokens.hash(t)
        assertEquals(64, h.length)
        assertTrue(Tokens.sameHash(h, Tokens.hash(t)))
        // Sender signs with hash(its token); the target verifies with the hash it stored. Any change breaks it.
        val req = encodeJson(ActionRequest("torch", on = true, actionId = "r1"))
        val sig = RelaySig.sign(h, "android-a", "android-b", "android-b", "2026-11-04T10:00:00Z", req)
        assertTrue(RelaySig.verify(h, sig, "android-a", "android-b", "android-b", "2026-11-04T10:00:00Z", req))
        assertFalse(RelaySig.verify(h, sig, "android-a", "android-b", "android-b", "2026-11-04T10:00:00Z", req.replace("true", "false")))
        assertFalse(RelaySig.verify(Tokens.hash(Tokens.newToken()), sig, "android-a", "android-b", "android-b", "2026-11-04T10:00:00Z", req))
        assertFalse(RelaySig.verify("nothex", sig, "x"))
        val now = Times.parse("2026-11-04T10:05:00Z")!!.toEpochMilli()
        assertTrue(RelaySig.fresh("2026-11-04T10:00:00Z", now))
        assertFalse(RelaySig.fresh("2026-11-04T09:50:00Z", now))
        assertFalse(RelaySig.fresh("garbage", now))
    }

    @Test
    fun askConsentFromLockScreen() {
        assertNull(PhoneTrust.consentAnswer(allow = true, locked = true), "Allow on a locked phone is ignored")
        assertEquals(true, PhoneTrust.consentAnswer(allow = true, locked = false))
        assertEquals(false, PhoneTrust.consentAnswer(allow = false, locked = true), "Deny still counts")
    }

    @Test
    fun relayedActionRunsOnce() {
        val h = Tokens.hash(Tokens.newToken())
        val time = "2026-11-04T10:00:00Z"
        val now = Times.parse("2026-11-04T10:01:00Z")!!.toEpochMilli()
        val req = encodeJson(ActionRequest("torch", on = true))
        val parts = arrayOf("android-a", "android-b", "android-b", time, req)
        val sig = RelaySig.sign(h, *parts)
        val guard = RelayGuard()
        assertTrue(guard.admit(h, sig, time, now, *parts))
        // The relaying PC re-sends the same signed control (new Msg id): refused.
        assertFalse(guard.admit(h, sig, time, now + 1000, *parts), "replay")
        // Still refused when tampered with or stale.
        val other = RelaySig.sign(h, "android-a", "android-b", "android-b", time, req.replace("true", "false"))
        assertFalse(guard.admit(h, sig, time, now, "android-a", "android-b", "android-b", time, req.replace("true", "false")))
        assertTrue(guard.admit(h, other, time, now, "android-a", "android-b", "android-b", time, req.replace("true", "false")))
        assertFalse(RelayGuard().admit(h, sig, time, now + RelaySig.MAX_AGE_MS + 60_000, *parts), "stale")
    }

    @Test
    fun pairCodes() {
        var now = 0L
        val book = PairCodeBook({ now })
        val c = book.issue()
        assertTrue(PairCode.isValid(c.code))
        assertEquals(9, c.display.length)
        assertFalse(book.redeem("00000000"))
        assertTrue(book.redeem(c.display.lowercase()))
        assertFalse(book.redeem(c.code), "single use")
        val c2 = book.issue()
        now += 5 * 60_000
        assertFalse(book.redeem(c2.code), "expired")
    }

    @Test
    fun onePeerCannotBurnThePairCode() {
        val book = PairCodeBook({ 0L }, maxTries = 5)
        val c = book.issue()
        repeat(20) { assertFalse(book.redeem("00000000", "100.64.0.66")) }
        assertFalse(book.redeem(c.code, "100.64.0.66"), "a sender past its tries is refused even with the right code")
        assertTrue(book.redeem(c.code, "100.64.0.7"), "the code still works for the device the user is pairing")
        // Many senders guessing still end the code.
        val c2 = book.issue()
        for (i in 1..6) repeat(5) { book.redeem("00000000", "100.64.1.$i") }
        assertFalse(book.redeem(c2.code, "100.64.0.7"))
    }

    private fun at(lat: Double, lon: Double, acc: Int = 20) = Location(lat, lon, acc)

    @Test
    fun leftBehindBetweenPhones() {
        val home = at(12.9716, 77.5946)
        val near = at(12.9720, 77.5946) // ~45 m
        val far = at(12.9800, 77.5946)  // ~930 m
        assertTrue(PhoneApart.together(sameLan = true, mine = null, peer = null))
        assertTrue(PhoneApart.together(false, home, near))
        assertFalse(PhoneApart.together(false, home, far))
        assertFalse(PhoneApart.together(false, home, null))

        val t0 = 1_000_000L
        var m = PhoneApart.observe(PhoneApart.Memo(), t0, together = true, mine = home, peer = home)
        assertEquals(t0, m.togetherAt)
        // Still together → nothing; a fix not taken yet → WAIT (take one).
        assertEquals(PhoneApart.Verdict.NONE, PhoneApart.verdict(m, t0 + 60_000, reachable = true, together = true, mine = home))
        assertEquals(PhoneApart.Verdict.WAIT, PhoneApart.verdict(m, t0 + 60_000, reachable = true, together = false, mine = null))
        // I walked away; the other phone (still answering) stayed home → alert.
        assertEquals(PhoneApart.Verdict.ALERT, PhoneApart.verdict(m, t0 + 5 * 60_000, reachable = true, together = false, mine = far))
        // Unreachable while I moved > 200 m from where we were together → alert; within 200 m → wait.
        assertEquals(PhoneApart.Verdict.ALERT, PhoneApart.verdict(m, t0 + 5 * 60_000, reachable = false, together = false, mine = far))
        assertEquals(PhoneApart.Verdict.WAIT, PhoneApart.verdict(m, t0 + 5 * 60_000, reachable = false, together = false, mine = near))
        // Not together for > 30 min: no longer "left behind".
        assertEquals(PhoneApart.Verdict.NONE, PhoneApart.verdict(m, t0 + 31 * 60_000, reachable = false, together = false, mine = far))
        // Alerted once per separation; snoozed → quiet.
        m = m.copy(alertedAt = t0 + 5 * 60_000)
        assertEquals(PhoneApart.Verdict.NONE, PhoneApart.verdict(m, t0 + 6 * 60_000, reachable = false, together = false, mine = far))
        m = m.copy(alertedAt = null, snoozeUntil = t0 + PhoneApart.SNOOZE_MS)
        assertEquals(PhoneApart.Verdict.NONE, PhoneApart.verdict(m, t0 + 6 * 60_000, reachable = false, together = false, mine = far))
        // Never together → never alerts.
        assertEquals(PhoneApart.Verdict.NONE, PhoneApart.verdict(PhoneApart.Memo(), t0, reachable = false, together = false, mine = far))
    }

    // A PC-relayed file, text, link or clipboard from a linked phone gets this phone's own trust for it, like a phone-link one.
    @Test fun relayedShareUsesOwnTrust() {
        assertEquals(Decision.DENY, PhoneTrust.relayedShare(direct = false, fromPairedPc = false, linkedTrust = PhoneTrust.CONTROL))
        assertEquals(Decision.ASK, PhoneTrust.relayedShare(direct = false, fromPairedPc = false, linkedTrust = PhoneTrust.ASK))
        assertEquals(Decision.ALLOW, PhoneTrust.relayedShare(direct = false, fromPairedPc = false, linkedTrust = PhoneTrust.FULL))
        assertEquals(null, PhoneTrust.relayedShare(direct = true, fromPairedPc = false, linkedTrust = PhoneTrust.CONTROL)) // checked by PhoneApi
        assertEquals(null, PhoneTrust.relayedShare(direct = false, fromPairedPc = true, linkedTrust = PhoneTrust.CONTROL))
        assertEquals(null, PhoneTrust.relayedShare(direct = false, fromPairedPc = false, linkedTrust = null))
    }
}
