// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.net.InetAddress
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class KeysTest {
    @Test fun pairCode() {
        assertEquals("ABCD1234", PairCode.normalize(" abcd-1234 "))
        assertEquals("11000000", PairCode.normalize("IlO00000"))
        assertTrue(PairCode.isValid("abcd-efgh"))
        assertFalse(PairCode.isValid("ABCDEFGU")) // U not in Crockford base32
        assertFalse(PairCode.isValid("ABC"))
    }

    @Test fun pairUriV2() {
        val p = PairUri.parse("orbit://pair?v=2&id=a1b2c3d4e5f60718&name=Desk%20PC&host=100.64.100.16&port=47800&code=ABCD-EFGH")
        assertEquals(PairInfo("a1b2c3d4e5f60718", "Desk PC", "100.64.100.16", 47800, "ABCDEFGH"), p)
        // MagicDNS name accepted at parse time (checked on every connect), default port
        assertEquals(DEFAULT_PORT, PairUri.parse("ORBIT://pair?v=2&id=x&host=desk.tail1.ts.net.&code=abcdefgh")?.port)
        // v1 links with the shared key are gone
        assertNull(PairUri.parse("orbit://pair?v=1&id=x&host=100.64.100.16&key=ABCDEFGHJKLMNPQRSTUV"))
        assertNull(PairUri.parse("orbit://pair?id=x&host=100.64.100.16&code=ABCDEFGH"))
        // hosts outside the tailnet are refused
        assertNull(PairUri.parse("orbit://pair?v=2&id=x&host=192.168.1.2&code=ABCDEFGH"))
        assertNull(PairUri.parse("orbit://pair?v=2&id=x&host=127.0.0.1&code=ABCDEFGH"))
        assertNull(PairUri.parse("orbit://pair?v=2&id=x&host=evil.com/x&code=ABCDEFGH"))
        assertNull(PairUri.parse("orbit://pair?v=2&id=x&host=100.64.100.16&code=short"))
        assertNull(PairUri.parse("orbit://pair?v=2&host=100.64.100.16&code=ABCDEFGH"))
        assertNull(PairUri.parse("https://example.com/?v=2&id=x&host=100.64.100.16&code=ABCDEFGH"))
    }

    @Test fun tailnet() {
        assertTrue(Tailnet.isTailscaleIpv4("100.64.100.16"))
        assertTrue(Tailnet.isTailscaleIpv4("100.64.0.1"))
        assertTrue(Tailnet.isTailscaleIpv4("100.127.255.255"))
        assertFalse(Tailnet.isTailscaleIpv4("100.128.0.1"))
        assertFalse(Tailnet.isTailscaleIpv4("100.63.255.255"))
        assertFalse(Tailnet.isTailscaleIpv4("192.168.1.2"))
        assertTrue(Tailnet.isTailscaleIpv6("fd7a:115c:a1e0::1"))
        assertFalse(Tailnet.isTailscaleIpv6("fd7a:115c:a1e1::1"))
        assertTrue(Tailnet.isTailnet(InetAddress.getByName("100.64.104.2")))
        assertFalse(Tailnet.isTailnet(InetAddress.getByName("10.0.0.1")))
        assertTrue(Tailnet.isAcceptableHost("desk-pc.tail1.ts.net"))
        assertFalse(Tailnet.isAcceptableHost("8.8.8.8"))
        assertEquals(1, Tailnet.resolve("100.64.100.16")?.size)
        assertNull(Tailnet.resolve("127.0.0.1"))
        assertNull(Tailnet.resolve("localhost"))
    }

    @Test fun phoneNumbers() {
        assertEquals("+4930123456", PhoneNumbers.sanitize("+49 (30) 123-456"))
        assertEquals("0151234", PhoneNumbers.sanitize("0151 234"))
        assertNull(PhoneNumbers.sanitize("*#06#"))
        assertNull(PhoneNumbers.sanitize("+49*123"))
        assertNull(PhoneNumbers.sanitize("123#"))
        assertNull(PhoneNumbers.sanitize("1+2"))
        assertNull(PhoneNumbers.sanitize("123,456"))
        assertNull(PhoneNumbers.sanitize(""))
    }

    @Test fun otp() {
        assertEquals("Your verification code is ••••••", Otp.redact("Your verification code is 482913"))
        assertEquals("G-•••••• is your Google verification code", Otp.redact("G-482913 is your Google verification code"))
        assertTrue(Otp.looksLikeOtp("OTP: 1234 valid 5 min"))
        assertEquals("See you at 7, bring 2 cakes", Otp.redact("See you at 7, bring 2 cakes"))
        // A notification's title and text together: the keyword in one line, the code in the other.
        assertEquals("Your verification code" to "••••••", Otp.redact("Your verification code", "482913"))
        assertEquals("Code ••••••" to "Use it to sign in", Otp.redact("Code 482913", "Use it to sign in"))
        assertEquals("Anna" to "See you at 7, bring 2 cakes", Otp.redact("Anna", "See you at 7, bring 2 cakes"))
    }

    @Test fun telephonyConsentUnlock() {
        assertTrue(Msgs.unlockToAllow(Msgs.SMS_SEND, null))
        assertTrue(Msgs.unlockToAllow(Msgs.CALL_ACTION, Msgs.CALL_DIAL), "dialing from a locked phone")
        assertFalse(Msgs.unlockToAllow(Msgs.CALL_ACTION, Msgs.CALL_ANSWER), "answering a ringing call works locked")
    }

    @Test fun sensitiveClips() {
        assertTrue(Otp.sensitiveClip("482913", null), "a lone code")
        assertTrue(Otp.sensitiveClip(" 482 913\n", null))
        assertTrue(Otp.sensitiveClip("Your verification code is 482913", null))
        assertTrue(Otp.sensitiveClip("hunter2 is long enough to be anything", true), "flagged by the sender")
        assertFalse(Otp.sensitiveClip("See you at 7, bring 2 cakes", null))
        assertFalse(Otp.sensitiveClip("https://example.com/a?b=c", false))
        assertTrue(decodeJsonOrNull<ClipboardBody>("""{"text":"x","sensitive":true}""")!!.sensitive == true)
    }

    @Test fun links() {
        assertTrue(Msgs.isWebUrl("https://example.com/a?b=c"))
        assertTrue(Msgs.isWebUrl("HTTP://example.com"))
        assertFalse(Msgs.isWebUrl("intent://scan/#Intent;scheme=zxing;end"))
        assertFalse(Msgs.isWebUrl("javascript:alert(1)"))
        assertFalse(Msgs.isWebUrl("file:///sdcard/x"))
        assertFalse(Msgs.isWebUrl("content://dev.orbit.files/x"))
        assertFalse(Msgs.isWebUrl("https://"))
        assertEquals("example.com", Msgs.webHost("https://user@Example.com:8443/p"))
    }

    @Test fun msgCaps() {
        val ok = Msgs.create(Msgs.RING, "a1", "Desk\u0007 PC", "android-1", RingBody())
        val bad = ok.copy(id = "x".repeat(65))
        val out = Msgs.withinCaps(listOf(ok, bad))
        assertEquals(listOf(ok.id), out.map { it.id })
        assertEquals("Desk PC", out.single().fromName)
        assertFalse(out.single().isLocalOrigin)
        assertTrue(ok.copy(origin = Msgs.ORIGIN_LOCAL).isLocalOrigin)
    }
}
