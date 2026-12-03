// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

/** The pairing QR encoder: Reed-Solomon, format / version bits, and whole symbols against an independent encoder. */
class QrCodeTest {
    @Test
    fun reedSolomonMatchesTheStandardExample() {
        // ISO 18004 / Thonky "HELLO WORLD" 1-M: 16 data codewords → 10 EC codewords.
        val data = intArrayOf(32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17).map { it.toByte() }.toByteArray()
        val ecc = QrCode.rsRemainder(data, QrCode.rsDivisor(10)).map { it.toInt() and 0xFF }
        assertEquals(listOf(196, 35, 39, 119, 235, 215, 231, 226, 93, 23), ecc)
    }

    @Test
    fun formatAndVersionBits() {
        // Table C.1 of the standard: M + mask 0 = 101010000010010; L + mask 4 = 110011000101111.
        assertEquals(0b101010000010010, QrCode.formatBits(QrCode.Ecc.MEDIUM, 0))
        assertEquals(0b110011000101111, QrCode.formatBits(QrCode.Ecc.LOW, 4))
        // Table D.1: version 7 = 000111110010010100.
        assertEquals(0b000111110010010100, QrCode.versionBits(7))
    }

    @Test
    fun capacities() {
        assertEquals(16, QrCode.numDataCodewords(1, QrCode.Ecc.MEDIUM))
        assertEquals(19, QrCode.numDataCodewords(1, QrCode.Ecc.LOW))
        assertEquals(62, QrCode.numDataCodewords(5, QrCode.Ecc.QUARTILE))
        assertEquals(2956, QrCode.numDataCodewords(40, QrCode.Ecc.LOW))
    }

    /** skip2/go-qrcode (the agent's QR library) output for the same text; one of our 8 masks must give the same symbol. */
    @Test
    fun sameSymbolsAsAnIndependentEncoder() {
        val lines = javaClass.classLoader!!.getResource("qr-skip2.txt")!!.readText().lines().filter { it.isNotBlank() }
        assertEquals(3, lines.size)
        for (line in lines) {
            val (lvl, text, ver, rows) = line.split('|')
            val ecc = if (lvl == "L") QrCode.Ecc.LOW else QrCode.Ecc.MEDIUM
            val want = rows.split(',')
            val matches = (0..7).filter { mask ->
                val q = QrCode.encodeText(text, ecc, mask)
                assertEquals(ver.toInt(), q.version, text)
                q.size == want.size && (0 until q.size).all { y -> (0 until q.size).all { x -> q[x, y] == (want[y][x] == '1') } }
            }
            assertEquals(1, matches.size, "exactly one mask reproduces \"$text\"")
        }
    }

    @Test
    fun pairingCodeFitsAndPicksAMask() {
        val uri = PhonePairUri.build(PhonePairInfo("android-0123456789abcdef", "Pixel 8 Pro", "100.101.102.103", listOf("192.168.1.42"),
            PHONE_PORT, "A".repeat(43), "ABCDEFGH"))
        val q = QrCode.encodeText(uri)
        assertTrue(q.version in 6..10, "version ${q.version}")
        assertTrue(q.mask in 0..7)
        assertEquals(q.version * 4 + 17, q.size)
        assertFailsWith<IllegalArgumentException> { QrCode.encodeBytes(ByteArray(3000)) }
    }
}
