// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

/** Hash helpers (screenshot transfers check their SHA-256). */
object Hashes {
    /** Lowercase hex of [b]. */
    fun hex(b: ByteArray): String = b.joinToString("") { "%02x".format(it) }
}
