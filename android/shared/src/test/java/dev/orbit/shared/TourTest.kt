// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class TourTest {
    private val sample = """{"scenes":[
        {"id":"s5","icon":"sparkles","h":"One tap","p":"Or press {mod} K and type.","extra":1},
        {"id":"x","icon":"bell","h":"","p":"dropped: no headline"},
        {"id":"wall","icon":"sparkles","h":"And everything else","p":"More."}],
      "features":[{"icon":"search","label":"Run anything","kbd":true},{"icon":"upload","label":"Drag & drop files"}]}"""

    @Test fun parsesAndReplacesMod() {
        val t = Tour.parse(sample)
        assertEquals(listOf("s5", "wall"), t.scenes.map { it.id })
        assertEquals("Or press Ctrl K and type.", t.scenes[0].p)
        assertEquals(2, t.features.size)
        assertTrue(t.features[0].kbd)
        assertFalse(t.features[1].kbd)
        assertEquals("Or press ⌘ K and type.", Tour.parse(sample, mod = "⌘").scenes[0].p)
    }

    @Test fun badJsonIsEmpty() {
        assertTrue(Tour.parse("not json").scenes.isEmpty())
        assertTrue(Tour.parse("{}").features.isEmpty())
    }

    @Test fun bundledTourParses() {
        // The real file the app bundles as an asset (app/build.gradle.kts); text may change, the shape may not.
        val f = File("../../agent/web/ui/src/lib/shared/tour.json")
        if (!f.exists()) return
        val t = Tour.parse(f.readText())
        assertTrue(t.scenes.size > 1)
        assertEquals(Tour.WALL, t.scenes.last().id)
        assertTrue(t.features.isNotEmpty())
        assertTrue(t.scenes.none { "{mod}" in it.h || "{mod}" in it.p })
        assertEquals(t.scenes.size, t.scenes.map { it.id }.toSet().size)
    }

    @Test fun stepClamps() {
        assertEquals(0, Tour.step(0, -1, 5))
        assertEquals(4, Tour.step(4, 1, 5))
        assertEquals(3, Tour.step(2, 1, 5))
        assertEquals(0, Tour.step(3, 1, 0))
        assertEquals("1 / 27", Tour.counter(-3, 27))
        assertEquals("27 / 27", Tour.counter(99, 27))
    }

    @Test fun tickAdvancesAndStopsOnLast() {
        val half = Tour.tick(0, 0.49f, 45, 3, stepMs = 4500)
        assertEquals(0, half.index)
        assertEquals(0.5f, half.progress, 1e-5f)
        assertEquals(Tour.Clock(1, 0f), Tour.tick(0, 0.99f, 50, 3, stepMs = 4500))
        assertEquals(Tour.Clock(2, 1f), Tour.tick(2, 0.999f, 50, 3, stepMs = 4500))
        assertEquals(Tour.Clock(0, 0f), Tour.tick(0, 0f, 10, 0))
        // a 10 s frame gap counts as MAX_FRAME_MS, never skipping a scene
        val c = Tour.tick(0, 0f, 10_000, 3, stepMs = 4500)
        assertEquals(0, c.index)
        assertEquals(Tour.MAX_FRAME_MS / 4500f, c.progress, 1e-6f)
        assertEquals(Tour.Clock(1, 0.25f), Tour.tick(1, 0.25f, -20, 3))
    }

    @Test fun autoAdvanceAndGestures() {
        assertTrue(Tour.autoAdvance(reduced = false, paused = false))
        assertFalse(Tour.autoAdvance(reduced = true, paused = false))
        assertFalse(Tour.autoAdvance(reduced = false, paused = true))
        assertEquals(1, Tour.swipeDir(-80f, 10f, 40f))
        assertEquals(-1, Tour.swipeDir(80f, 10f, 40f))
        assertEquals(0, Tour.swipeDir(30f, 0f, 40f))
        assertEquals(0, Tour.swipeDir(60f, 70f, 40f))
        assertEquals(-1, Tour.tapDir(50f, 300f))
        assertEquals(1, Tour.tapDir(200f, 300f))
    }
}
