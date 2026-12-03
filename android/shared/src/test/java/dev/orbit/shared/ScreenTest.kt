// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.io.ByteArrayInputStream
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ScreenTest {
    private fun part(bytes: ByteArray, length: Boolean) =
        "--frame\r\nContent-Type: image/jpeg\r\n".encodeToByteArray() +
            (if (length) "Content-Length: ${bytes.size}\r\n" else "").encodeToByteArray() +
            "\r\n".encodeToByteArray() + bytes + "\r\n".encodeToByteArray()

    @Test fun readsPartsWithContentLength() {
        val a = byteArrayOf(-1, -40, 13, 10, 45, 45, 1, 2, -1, -39) // contains CRLF and dashes
        val b = byteArrayOf(-1, -40, 7, -1, -39)
        val r = MjpegReader(ByteArrayInputStream(part(a, true) + part(b, true)), "frame")
        assertContentEquals(a, r.next())
        assertContentEquals(b, r.next())
        assertNull(r.next())
    }

    @Test fun readsPartsWithoutContentLength() {
        val a = byteArrayOf(-1, -40, 13, 10, 45, 1, -1, -39)
        val b = byteArrayOf(-1, -40, 13, 13, 10, 9, -1, -39)
        val body = part(a, false) + part(b, false) + "--frame--\r\n".encodeToByteArray()
        val r = MjpegReader(ByteArrayInputStream(body), "frame")
        assertContentEquals(a, r.next())
        assertContentEquals(b, r.next())
        assertNull(r.next())
    }

    @Test fun boundaryFromContentType() {
        assertEquals("frame", Screen.boundary("multipart/x-mixed-replace; boundary=frame"))
        assertEquals("frame", Screen.boundary("multipart/x-mixed-replace;boundary=\"--frame\""))
        assertNull(Screen.boundary("image/jpeg"))
    }

    @Test fun coalesceMergesMovesRelsAndScrolls() {
        val out = Screen.coalesce(listOf(
            Screen.move(0.1f, 0.1f), Screen.move(0.2f, 0.3f), Screen.click(),
            Screen.rel(3, 1), Screen.rel(-1, 2), Screen.scroll(1), Screen.scroll(-1), Screen.text("hé"),
        ))
        assertEquals(listOf(Screen.move(0.2f, 0.3f), Screen.click(), Screen.rel(2, 3), Screen.text("hé")), out)
    }

    @Test fun inputJsonOmitsNulls() {
        val json = encodeJson(ScreenInput(0, listOf(Screen.click(Screen.RIGHT), Screen.key("ctrl+c"))))
        assertEquals("""{"monitor":0,"events":[{"t":"click","b":"right","n":1},{"t":"key","k":"ctrl+c"}]}""", json)
    }

    @Test fun headerSafeAndHash() {
        assertEquals("Alex%E2%80%99s%20Pixel%20%E2%9C%93", Screen.headerSafe("Alex’s Pixel ✓"))
        assertEquals("2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", sha256Hex("hello"))
    }

    @Test fun clipboardBodyAutoFields() {
        val m = Msgs.create(Msgs.CLIPBOARD, "a", "", "*", ClipboardBody("x", auto = true, hash = sha256Hex("x")))
        val b = m.bodyAs<ClipboardBody>()!!
        assertTrue(b.auto == true)
        assertEquals(sha256Hex("x"), b.hash)
        assertNull(OrbitJson.decodeFromString<Msg>("""{"id":"1","type":"clipboard","from":"a","body":{"text":"y"}}""").bodyAs<ClipboardBody>()!!.auto)
    }

    @Test fun touchpadOfferedWithScreen() {
        val d = Device("a", online = true, agent = true, actions = listOf(Actions.LOCK, Actions.SCREEN))
        assertEquals(listOf(Actions.LOCK, Actions.SCREEN, Actions.TOUCHPAD), Actions.forDevice(d).map { it.id })
        assertTrue(Actions.needsAuth(Actions.TOUCHPAD) && Actions.needsAuth(Actions.SHUTDOWN) && !Actions.needsAuth(Actions.LOCK))
    }

    @Test fun stickyModifierCombos() {
        assertEquals("p", Screen.comboKey('P'))
        assertEquals("backquote", Screen.comboKey('`'))
        assertEquals("slash", Screen.comboKey('/'))
        assertNull(Screen.comboKey('é'))
        assertEquals("ctrl+shift+p", Screen.combo(listOf("ctrl"), "p", upper = true))
        assertEquals("ctrl+alt+delete", Screen.combo(listOf("alt", "ctrl"), "delete"))
        assertEquals("ctrl+shift+c", Screen.combo(listOf("shift"), "ctrl+c"))
        assertEquals("ctrl+slash", Screen.combo(emptyList(), "ctrl+slash"))
    }

    @Test fun pasteAndHeldKeysSurviveCoalescing() {
        val evs = listOf(Screen.keyDown("ctrl"), Screen.move(0.1f, 0.1f), Screen.move(0.2f, 0.2f), Screen.paste("a\nb"), Screen.keyUp("ctrl"))
        assertEquals(listOf("keydown", "move", "paste", "keyup"), Screen.coalesce(evs).map { it.t })
    }
}
