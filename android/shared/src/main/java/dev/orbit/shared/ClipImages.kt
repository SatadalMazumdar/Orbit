// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.security.MessageDigest
import kotlinx.serialization.Serializable

/**
 * Where an image clip's PNG waits (PROTOCOL 41): staged like a shared file in agent [via]'s uploads, fetched with
 * `GET /api/files/{fileId}` there. [sha256] = hex of the PNG bytes.
 */
@Serializable
data class ClipImageRef(
    val fileId: String, val via: String, val size: Long, val sha256: String = "", val width: Int = 0, val height: Int = 0,
)

/** Images in clipboard sync (PROTOCOL 41): limits, checks and the pixel key the PCs use for echo suppression. */
object ClipImages {
    /** Bytes of the PNG sent; bigger images are halved until they fit. */
    const val MAX_BYTES = 8L shl 20
    /** Decoded pixels (width × height) of an image clip. */
    const val MAX_PIXELS = 16L shl 20
    /** Times a too-big image is halved before it is given up. */
    const val HALVES = 3
    /** Bytes Orbit reads of a copied image before converting it (a camera photo as JPEG). */
    const val MAX_SOURCE = 40L shl 20
    const val NAME = "Clipboard.png"
    const val MIME = "image/png"

    private val PNG = byteArrayOf(0x89.toByte(), 'P'.code.toByte(), 'N'.code.toByte(), 'G'.code.toByte(), 0x0D, 0x0A, 0x1A, 0x0A)

    /** [ref] is worth fetching: a sane file id, an agent, a size within [MAX_BYTES], a hex SHA-256 if any. */
    fun valid(ref: ClipImageRef?): Boolean = ref != null &&
        ref.fileId.length in 1..128 && ref.fileId.all { it.isLetterOrDigit() || it == '-' || it == '_' } &&
        ref.via.isNotBlank() && ref.via.length <= 128 && ref.size in 1..MAX_BYTES &&
        (ref.sha256.isEmpty() || ref.sha256.length == 64 && ref.sha256.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' })

    /** The first bytes of [b] are a PNG signature. */
    fun isPng(b: ByteArray, len: Int = b.size): Boolean = len >= PNG.size && PNG.indices.all { b[it] == PNG[it] }

    /** A PNG with 16 bits a channel (IHDR bit depth): the PCs refuse those, so the phone re-encodes it as 8-bit. */
    fun png16(b: ByteArray, len: Int = b.size): Boolean = isPng(b, len) && len > 24 && b[24].toInt() == 16

    /** The decoded size is within [MAX_PIXELS]. */
    fun pixelsOk(width: Int, height: Int): Boolean = width > 0 && height > 0 && width.toLong() * height <= MAX_PIXELS

    /** The power-of-two decode sample size that brings [width] × [height] within [maxPixels]. */
    fun sampleFor(width: Int, height: Int, maxPixels: Long = MAX_PIXELS): Int {
        var s = 1
        while (width > 0 && height > 0 && (width.toLong() / s) * (height.toLong() / s) > maxPixels) s *= 2
        return s
    }

    /**
     * The "px:" key of an image: SHA-256 over its width and height (big-endian 32-bit) and every pixel's R, G, B row
     * by row (alpha left out) — the PCs' screenshot / clipboard dedupe key. [row] fills the ARGB ints of row y
     * (non-premultiplied, as Bitmap.getPixels gives them).
     */
    fun pixelKey(width: Int, height: Int, row: (y: Int, out: IntArray) -> Unit): String {
        val md = MessageDigest.getInstance("SHA-256")
        md.update(byteArrayOf((width ushr 24).toByte(), (width ushr 16).toByte(), (width ushr 8).toByte(), width.toByte(),
            (height ushr 24).toByte(), (height ushr 16).toByte(), (height ushr 8).toByte(), height.toByte()))
        val px = IntArray(width)
        val rgb = ByteArray(width * 3)
        for (y in 0 until height) {
            row(y, px)
            for (x in 0 until width) {
                val c = px[x]
                rgb[x * 3] = (c ushr 16).toByte()
                rgb[x * 3 + 1] = (c ushr 8).toByte()
                rgb[x * 3 + 2] = c.toByte()
            }
            md.update(rgb)
        }
        return "px:" + Hashes.hex(md.digest())
    }

    /** "Image · 1920 × 1080". */
    fun label(width: Int, height: Int): String = if (width > 0 && height > 0) "Image · $width × $height" else "Image"
}
