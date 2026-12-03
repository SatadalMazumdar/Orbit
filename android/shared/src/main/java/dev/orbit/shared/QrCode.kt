// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

/**
 * A small QR Code encoder (ISO/IEC 18004, byte mode only) for the phone pairing code (PHONE-LINK 2), so the app needs
 * no barcode library to show one. Follows the structure of Project Nayuki's reference encoder (MIT): smallest version
 * that fits at the requested error-correction level, all eight masks tried, lowest penalty wins.
 */
class QrCode private constructor(val version: Int, val ecc: Ecc, val mask: Int, private val modules: Array<BooleanArray>) {
    val size: Int get() = modules.size

    /** Dark module at column [x], row [y]. */
    operator fun get(x: Int, y: Int): Boolean = modules[y][x]

    enum class Ecc(val formatBits: Int) { LOW(1), MEDIUM(0), QUARTILE(3), HIGH(2) }

    companion object {
        fun encodeText(text: String, ecc: Ecc = Ecc.MEDIUM, mask: Int = -1): QrCode = encodeBytes(text.encodeToByteArray(), ecc, mask)

        /** [mask] -1 = pick the best; 0..7 forces one (tests). Throws IllegalArgumentException when [data] is too long. */
        fun encodeBytes(data: ByteArray, ecc: Ecc = Ecc.MEDIUM, mask: Int = -1): QrCode {
            require(mask in -1..7)
            var version = 1
            while (true) {
                val cap = numDataCodewords(version, ecc) * 8
                val used = 4 + (if (version <= 9) 8 else 16) + data.size * 8
                if (used <= cap) break
                require(version < 40) { "Data too long for a QR code" }
                version++
            }
            val bits = BitBuf()
            bits.append(0b0100, 4)
            bits.append(data.size, if (version <= 9) 8 else 16)
            for (b in data) bits.append(b.toInt() and 0xFF, 8)
            val cap = numDataCodewords(version, ecc) * 8
            bits.append(0, minOf(4, cap - bits.size))
            bits.append(0, (8 - bits.size % 8) % 8)
            var pad = 0xEC
            while (bits.size < cap) { bits.append(pad, 8); pad = pad xor (0xEC xor 0x11) }
            val codewords = ByteArray(bits.size / 8) { i -> bits.byteAt(i) }
            return Builder(version, ecc).build(addEcc(codewords, version, ecc), mask)
        }

        // --- tables (index = version; [0] unused) ---

        private val ECC_PER_BLOCK = arrayOf(
            intArrayOf(-1, 7, 10, 15, 20, 26, 18, 20, 24, 30, 18, 20, 24, 26, 30, 22, 24, 28, 30, 28, 28, 28, 28, 30, 30, 26, 28, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30),
            intArrayOf(-1, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28),
            intArrayOf(-1, 13, 22, 18, 26, 18, 24, 18, 22, 20, 24, 28, 26, 24, 20, 30, 24, 28, 28, 26, 30, 28, 30, 30, 30, 30, 28, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30),
            intArrayOf(-1, 17, 28, 22, 16, 22, 28, 26, 26, 24, 28, 24, 28, 22, 24, 24, 30, 28, 28, 26, 28, 30, 24, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30),
        )
        private val NUM_BLOCKS = arrayOf(
            intArrayOf(-1, 1, 1, 1, 1, 1, 2, 2, 2, 2, 4, 4, 4, 4, 4, 6, 6, 6, 6, 7, 8, 8, 9, 9, 10, 12, 12, 12, 13, 14, 15, 16, 17, 18, 19, 19, 20, 21, 22, 24, 25),
            intArrayOf(-1, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49),
            intArrayOf(-1, 1, 1, 2, 2, 4, 4, 6, 6, 8, 8, 8, 10, 12, 16, 12, 17, 16, 18, 21, 20, 23, 23, 25, 27, 29, 34, 34, 35, 38, 40, 43, 45, 48, 51, 53, 56, 59, 62, 65, 68),
            intArrayOf(-1, 1, 1, 2, 4, 4, 4, 5, 6, 8, 8, 11, 11, 16, 16, 18, 16, 19, 21, 25, 25, 25, 34, 30, 32, 35, 37, 40, 42, 45, 48, 51, 54, 57, 60, 63, 66, 70, 74, 77, 81),
        )

        private fun row(ecc: Ecc) = when (ecc) { Ecc.LOW -> 0; Ecc.MEDIUM -> 1; Ecc.QUARTILE -> 2; Ecc.HIGH -> 3 }

        /** Data + EC modules (everything but function patterns, format and version info). */
        internal fun numRawDataModules(ver: Int): Int {
            var result = (16 * ver + 128) * ver + 64
            if (ver >= 2) {
                val numAlign = ver / 7 + 2
                result -= (25 * numAlign - 10) * numAlign - 55
                if (ver >= 7) result -= 36
            }
            return result
        }

        internal fun numDataCodewords(ver: Int, ecc: Ecc): Int =
            numRawDataModules(ver) / 8 - ECC_PER_BLOCK[row(ecc)][ver] * NUM_BLOCKS[row(ecc)][ver]

        /** Splits [data] into blocks, appends each block's Reed-Solomon codewords, interleaves. */
        internal fun addEcc(data: ByteArray, ver: Int, ecc: Ecc): ByteArray {
            val numBlocks = NUM_BLOCKS[row(ecc)][ver]
            val eccLen = ECC_PER_BLOCK[row(ecc)][ver]
            val raw = numRawDataModules(ver) / 8
            val numShort = numBlocks - raw % numBlocks
            val shortLen = raw / numBlocks
            val divisor = rsDivisor(eccLen)
            val blocks = ArrayList<ByteArray>()
            var k = 0
            for (i in 0 until numBlocks) {
                val datLen = shortLen - eccLen + if (i < numShort) 0 else 1
                val dat = data.copyOfRange(k, k + datLen)
                k += datLen
                val block = dat.copyOf(shortLen + 1)
                rsRemainder(dat, divisor).copyInto(block, block.size - eccLen)
                blocks += block
            }
            val out = ByteArray(raw)
            var n = 0
            for (i in blocks[0].indices) for ((j, b) in blocks.withIndex()) {
                if (i != shortLen - eccLen || j >= numShort) out[n++] = b[i]
            }
            return out
        }

        internal fun rsDivisor(degree: Int): ByteArray {
            val result = ByteArray(degree)
            result[degree - 1] = 1
            var root = 1
            for (i in 0 until degree) {
                for (j in result.indices) {
                    result[j] = gfMul(result[j].toInt() and 0xFF, root).toByte()
                    if (j + 1 < result.size) result[j] = (result[j].toInt() xor result[j + 1].toInt()).toByte()
                }
                root = gfMul(root, 0x02)
            }
            return result
        }

        internal fun rsRemainder(data: ByteArray, divisor: ByteArray): ByteArray {
            val result = ByteArray(divisor.size)
            for (b in data) {
                val factor = (b.toInt() xor result[0].toInt()) and 0xFF
                System.arraycopy(result, 1, result, 0, result.size - 1)
                result[result.size - 1] = 0
                for (i in result.indices) result[i] = (result[i].toInt() xor gfMul(divisor[i].toInt() and 0xFF, factor)).toByte()
            }
            return result
        }

        private fun gfMul(x: Int, y: Int): Int {
            var z = 0
            for (i in 7 downTo 0) {
                z = (z shl 1) xor ((z ushr 7) * 0x11D)
                z = z xor ((y ushr i) and 1) * x
            }
            return z and 0xFF
        }

        /** The 15 format bits (EC level + mask, BCH, XOR mask) — exposed for tests. */
        internal fun formatBits(ecc: Ecc, mask: Int): Int {
            val data = ecc.formatBits shl 3 or mask
            var rem = data
            repeat(10) { rem = (rem shl 1) xor ((rem ushr 9) * 0x537) }
            return (data shl 10 or rem) xor 0x5412
        }

        /** The 18 version bits (version ≥ 7). */
        internal fun versionBits(ver: Int): Int {
            var rem = ver
            repeat(12) { rem = (rem shl 1) xor ((rem ushr 11) * 0x1F25) }
            return ver shl 12 or rem
        }
    }

    private class BitBuf {
        private val bits = ArrayList<Boolean>()
        val size: Int get() = bits.size
        fun append(value: Int, len: Int) { for (i in len - 1 downTo 0) bits += (value ushr i) and 1 != 0 }
        fun byteAt(i: Int): Byte { var v = 0; for (j in 0 until 8) v = v shl 1 or if (bits[i * 8 + j]) 1 else 0; return v.toByte() }
    }

    private class Builder(val version: Int, val ecc: Ecc) {
        val size = version * 4 + 17
        val m = Array(size) { BooleanArray(size) }
        val fn = Array(size) { BooleanArray(size) }

        fun build(codewords: ByteArray, forcedMask: Int): QrCode {
            drawFunctionPatterns()
            drawCodewords(codewords)
            var best = forcedMask
            if (best < 0) {
                var minPenalty = Int.MAX_VALUE
                for (i in 0 until 8) {
                    applyMask(i); drawFormat(i)
                    val p = penalty()
                    if (p < minPenalty) { best = i; minPenalty = p }
                    applyMask(i) // XOR undoes it
                }
            }
            applyMask(best)
            drawFormat(best)
            return QrCode(version, ecc, best, m)
        }

        private fun set(x: Int, y: Int, dark: Boolean) { m[y][x] = dark; fn[y][x] = true }

        private fun drawFunctionPatterns() {
            for (i in 0 until size) { set(6, i, i % 2 == 0); set(i, 6, i % 2 == 0) }
            finder(3, 3); finder(size - 4, 3); finder(3, size - 4)
            val pos = alignmentPositions()
            val n = pos.size
            for (i in 0 until n) for (j in 0 until n) {
                if (i == 0 && j == 0 || i == 0 && j == n - 1 || i == n - 1 && j == 0) continue
                alignment(pos[i], pos[j])
            }
            drawFormat(0)
            if (version >= 7) {
                val bits = versionBits(version)
                for (i in 0 until 18) {
                    val bit = (bits ushr i) and 1 != 0
                    val a = size - 11 + i % 3
                    val b = i / 3
                    set(a, b, bit); set(b, a, bit)
                }
            }
        }

        private fun finder(x: Int, y: Int) {
            for (dy in -4..4) for (dx in -4..4) {
                val d = maxOf(kotlin.math.abs(dx), kotlin.math.abs(dy))
                val xx = x + dx; val yy = y + dy
                if (xx in 0 until size && yy in 0 until size) set(xx, yy, d != 2 && d != 4)
            }
        }

        private fun alignment(x: Int, y: Int) {
            for (dy in -2..2) for (dx in -2..2) set(x + dx, y + dy, maxOf(kotlin.math.abs(dx), kotlin.math.abs(dy)) != 1)
        }

        private fun alignmentPositions(): IntArray {
            if (version == 1) return IntArray(0)
            val n = version / 7 + 2
            val step = (version * 8 + n * 3 + 5) / (n * 4 - 4) * 2
            val result = IntArray(n)
            result[0] = 6
            var p = size - 7
            for (i in n - 1 downTo 1) { result[i] = p; p -= step }
            return result
        }

        private fun drawFormat(mask: Int) {
            val bits = formatBits(ecc, mask)
            fun bit(i: Int) = (bits ushr i) and 1 != 0
            for (i in 0..5) set(8, i, bit(i))
            set(8, 7, bit(6)); set(8, 8, bit(7)); set(7, 8, bit(8))
            for (i in 9 until 15) set(14 - i, 8, bit(i))
            for (i in 0 until 8) set(size - 1 - i, 8, bit(i))
            for (i in 8 until 15) set(8, size - 15 + i, bit(i))
            set(8, size - 8, true)
        }

        private fun drawCodewords(data: ByteArray) {
            var i = 0
            var right = size - 1
            while (right >= 1) {
                if (right == 6) right = 5
                for (vert in 0 until size) for (j in 0..1) {
                    val x = right - j
                    val upward = (right + 1) and 2 == 0
                    val y = if (upward) size - 1 - vert else vert
                    if (!fn[y][x] && i < data.size * 8) {
                        m[y][x] = (data[i ushr 3].toInt() ushr (7 - (i and 7))) and 1 != 0
                        i++
                    }
                }
                right -= 2
            }
        }

        private fun applyMask(mask: Int) {
            for (y in 0 until size) for (x in 0 until size) {
                val invert = when (mask) {
                    0 -> (x + y) % 2 == 0
                    1 -> y % 2 == 0
                    2 -> x % 3 == 0
                    3 -> (x + y) % 3 == 0
                    4 -> (x / 3 + y / 2) % 2 == 0
                    5 -> x * y % 2 + x * y % 3 == 0
                    6 -> (x * y % 2 + x * y % 3) % 2 == 0
                    else -> ((x + y) % 2 + x * y % 3) % 2 == 0
                }
                if (invert && !fn[y][x]) m[y][x] = !m[y][x]
            }
        }

        private fun penalty(): Int {
            var result = 0
            for (pass in 0..1) for (a in 0 until size) {
                var color = false
                var run = 0
                val hist = IntArray(7)
                for (b in 0 until size) {
                    val c = if (pass == 0) m[a][b] else m[b][a]
                    if (c == color) {
                        run++
                        if (run == 5) result += 3 else if (run > 5) result++
                    } else {
                        addHistory(run, hist)
                        if (!color) result += countPatterns(hist) * 40
                        color = c
                        run = 1
                    }
                }
                result += terminate(color, run, hist) * 40
            }
            for (y in 0 until size - 1) for (x in 0 until size - 1) {
                val c = m[y][x]
                if (c == m[y][x + 1] && c == m[y + 1][x] && c == m[y + 1][x + 1]) result += 3
            }
            val dark = m.sumOf { r -> r.count { it } }
            val total = size * size
            val k = (kotlin.math.abs(dark * 20 - total * 10) + total - 1) / total - 1
            return result + k * 10
        }

        private fun countPatterns(h: IntArray): Int {
            val n = h[1]
            val core = n > 0 && h[2] == n && h[3] == n * 3 && h[4] == n && h[5] == n
            return (if (core && h[0] >= n * 4 && h[6] >= n) 1 else 0) + (if (core && h[6] >= n * 4 && h[0] >= n) 1 else 0)
        }

        private fun terminate(color: Boolean, run: Int, h: IntArray): Int {
            var r = run
            if (color) { addHistory(r, h); r = 0 }
            r += size
            addHistory(r, h)
            return countPatterns(h)
        }

        private fun addHistory(run: Int, h: IntArray) {
            var r = run
            if (h[0] == 0) r += size
            System.arraycopy(h, 0, h, 1, h.size - 1)
            h[0] = r
        }
    }
}
