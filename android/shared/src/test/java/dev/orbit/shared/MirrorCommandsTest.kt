// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import dev.orbit.shared.MirrorCommands.Bad
import dev.orbit.shared.MirrorCommands.Key
import dev.orbit.shared.MirrorCommands.Scroll
import dev.orbit.shared.MirrorCommands.Text
import dev.orbit.shared.MirrorCommands.Touch
import dev.orbit.shared.MirrorCommands.TouchAction
import dev.orbit.shared.MirrorCommands.parse
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MirrorCommandsTest {
    @Test fun touch() {
        assertEquals(Touch(TouchAction.DOWN, 0.25f, 0.5f), parse("down 0.25 0.5"))
        assertEquals(Touch(TouchAction.MOVE, 1f, 0f), parse("  move 1 0  "))
        assertEquals(Touch(TouchAction.UP, 0f, 1f), parse("up -0.1 1.2")) // dragged past the edge: clamped
        assertEquals(Touch(TouchAction.DOWN, 0.5f, 0.5f), parse("down\t0.5   0.5\r"))
    }

    @Test fun scroll() {
        assertEquals(Scroll(0.5f, 0.5f, 0f, 1f), parse("scroll 0.5 0.5 0 1"))
        assertEquals(Scroll(0.1f, 0.9f, -2.5f, -1f), parse("scroll 0.1 0.9 -2.5 -1"))
        assertEquals(Scroll(0f, 0f, 50f, -50f), parse("scroll 0 0 1e9 -1e9")) // capped
    }

    @Test fun keys() {
        val expected = mapOf(
            "back" to 4, "home" to 3, "recents" to 187, "power" to 26, "volume_up" to 24, "volume_down" to 25,
            "enter" to 66, "del" to 67, "tab" to 61, "esc" to 111, "left" to 21, "right" to 22, "up" to 19, "down" to 20,
            "menu" to 82, "notifications" to 83,
        )
        assertEquals(expected, MirrorCommands.KEYS)
        expected.forEach { (name, code) -> assertEquals(Key(name, code), parse("key $name")) }
        assertEquals(Key("home", 3), parse("key HOME"))
        assertIs<Bad>(parse("key"))
        assertIs<Bad>(parse("key back home"))
        assertEquals(Bad("unknown key: launch_missiles"), parse("key launch_missiles"))
    }

    @Test fun simple() {
        assertEquals(MirrorCommands.Ping, parse("ping"))
        assertEquals(MirrorCommands.Rotate, parse("rotate"))
        assertEquals(MirrorCommands.Size, parse("size"))
        assertEquals(MirrorCommands.Blank, parse(""))
        assertEquals(MirrorCommands.Blank, parse("   "))
        assertIs<Bad>(parse("ping now"))
    }

    @Test fun text() {
        assertEquals(Text("hello world"), parse("text \"hello world\""))
        assertEquals(Text(""), parse("text \"\""))
        assertEquals(Text("a\"b\\c/d\n\t\r\b\u000C"), parse("""text "a\"b\\c\/d\n\t\r\b\f""""))
        assertEquals(Text("é😀"), parse("""text "\u00e9\uD83D\uDE00""""))
        assertEquals(Text("é😀 ok"), parse("text \"é😀 ok\""))
        assertEquals(Text("  spaced  "), parse("text \"  spaced  \""))
        assertIs<Bad>(parse("text hello"))
        assertIs<Bad>(parse("text"))
        assertIs<Bad>(parse("text \"unterminated"))
        assertIs<Bad>(parse("text \"a\" trailing"))
        assertIs<Bad>(parse("text \"bad \\x escape\""))
        assertIs<Bad>(parse("text \"\\u12\""))
        assertIs<Bad>(parse("text \"\\u12zz\""))
        assertIs<Bad>(parse("text \"ends with backslash\\\""))
        assertIs<Bad>(parse("text \"raw\u0001control\""))
        assertEquals(Bad("text too long"), parse("text \"" + "a".repeat(MirrorCommands.MAX_TEXT + 1) + "\""))
        assertIs<Text>(parse("text \"" + "a".repeat(MirrorCommands.MAX_TEXT) + "\""))
    }

    @Test fun malformed() {
        assertEquals(Bad("unknown command: shell"), parse("shell reboot"))
        assertIs<Bad>(parse("down"))
        assertIs<Bad>(parse("down 0.5"))
        assertIs<Bad>(parse("down 0.5 0.5 0.5"))
        assertIs<Bad>(parse("down x 0.5"))
        assertIs<Bad>(parse("down NaN 0.5"))
        assertIs<Bad>(parse("move 0.5 Infinity"))
        assertIs<Bad>(parse("up 2 0.5")) // far outside the screen: a bug on the other side, not a drag
        assertIs<Bad>(parse("scroll 0.5 0.5 1"))
        assertIs<Bad>(parse("scroll 0.5 0.5 NaN 1"))
        assertIs<Bad>(parse("DOWN 0.5 0.5")) // verbs are lower case
        assertEquals(Bad("line too long"), parse("x".repeat(MirrorCommands.MAX_LINE + 1)))
        val long = parse("k".repeat(100))
        assertIs<Bad>(long)
        assertTrue(long.message.length < 80)
    }

    @Test fun scale() {
        assertEquals(0f, MirrorCommands.scale(0f, 1080))
        assertEquals(540f, MirrorCommands.scale(0.5f, 1080))
        assertEquals(1079f, MirrorCommands.scale(1f, 1080)) // stays on the screen
        assertEquals(1199f, MirrorCommands.scale(0.5f, 2400) - 1f)
        assertEquals(0f, MirrorCommands.scale(-1f, 1080))
        assertEquals(0f, MirrorCommands.scale(0.5f, 0))
    }

    @Test fun output() {
        assertEquals("size 1080 2400 0", MirrorCommands.size(1080, 2400, 0))
        assertEquals("error bad thing happened", MirrorCommands.error("bad\nthing\r\nhappened"))
        assertEquals("error unknown", MirrorCommands.error(" \n"))
        assertNull(MirrorCommands.cannotType(emptyList()))
        assertEquals("error cannot type: 😀 é U+200B", MirrorCommands.cannotType(listOf("😀", "é", "😀", "\u200B")))
        assertEquals("error cannot type: U+D83D", MirrorCommands.cannotType(listOf("\uD83D")))
        assertEquals(listOf("a", "😀", "b"), MirrorCommands.codePoints("a😀b"))
        assertEquals(listOf("\uD83D", "x"), MirrorCommands.codePoints("\uD83Dx"))
    }

    @Test fun appsAndFiles() {
        assertEquals(MirrorCommands.Apps, parse("apps"))
        assertIs<Bad>(parse("apps now"))
        assertEquals(MirrorCommands.Launch("com.android.chrome"), parse("launch com.android.chrome"))
        assertEquals(MirrorCommands.Icon("org.x_y.App2"), parse("icon org.x_y.App2"))
        for (bad in listOf("launch", "launch chrome", "launch com.x;reboot", "launch com..x", "launch com.1x", "launch a.b c.d", "icon com.x/y", "launch .com.x")) {
            assertIs<Bad>(parse(bad), bad)
        }
        assertEquals(MirrorCommands.Exists("/sdcard/Download/photo (2).jpg"), parse("exists \"/sdcard/Download/photo (2).jpg\""))
        assertEquals(MirrorCommands.Scan("/sdcard/Download/Résumé 'x'.pdf"), parse("scan \"/sdcard/Download/R\\u00e9sum\\u00e9 'x'.pdf\""))
        for (bad in listOf(
            "/sdcard/Download/", "/sdcard/Download/../x", "/sdcard/Download/a/b", "/sdcard/DCIM/x.jpg", "/data/x", "/sdcard/Download/.hidden",
            "/sdcard/Download/-x", "/sdcard/Download/x.", "/sdcard/Download/x ", "/sdcard/Download/a\nb", "/sdcard/Download/a:b", "/sdcard/Download/a‮b",
            "/sdcard/Download/" + "x".repeat(201), "/sdcard/Download/a\uD800b",
        )) {
            assertIs<Bad>(parse("exists " + MirrorCommands.encodeJsonString(bad)), bad)
            assertTrue(!MirrorCommands.validDownloadPath(bad), bad)
        }
        assertIs<Bad>(parse("exists /sdcard/Download/x")) // not JSON
        assertTrue(MirrorCommands.validDownloadPath("/sdcard/Download/" + "é".repeat(100))) // 200 bytes
        assertTrue(!MirrorCommands.validDownloadPath("/sdcard/Download/" + "é".repeat(101)))
    }

    @Test fun appsOutput() {
        assertEquals("app com.x.y \"Mail \\\"2\\\"\"", MirrorCommands.app("com.x.y", " Mail \"2\" "))
        assertEquals("app com.x.y \"com.x.y\"", MirrorCommands.app("com.x.y", null))
        assertEquals("app com.x.y \"com.x.y\"", MirrorCommands.app("com.x.y", "  "))
        assertEquals("app com.x.y \"a\\nb\\u0007\"", MirrorCommands.app("com.x.y", "a\nb\u0007"))
        assertEquals("apps end", MirrorCommands.APPS_END)
        assertEquals("launched com.x.y", MirrorCommands.launched("com.x.y"))
        assertEquals("launch-failed com.x.y \"no launcher activity\"", MirrorCommands.launchFailed("com.x.y", "no launcher activity"))
        assertEquals("icon com.x.y -", MirrorCommands.icon("com.x.y", null))
        assertEquals("icon com.x.y iVBO", MirrorCommands.icon("com.x.y", "iVBO"))
        assertEquals("exists yes \"/sdcard/Download/a b.jpg\"", MirrorCommands.exists("/sdcard/Download/a b.jpg", true))
        assertEquals("scanned \"/sdcard/Download/a\\\\b\"", MirrorCommands.scanned("/sdcard/Download/a\\b"))
        // what it writes, it reads back
        for (s in listOf("plain", "é😀 \"q\" \\ \n\t ", "")) {
            assertEquals(s, MirrorCommands.decodeJsonString(MirrorCommands.encodeJsonString(s)))
        }
    }
}
