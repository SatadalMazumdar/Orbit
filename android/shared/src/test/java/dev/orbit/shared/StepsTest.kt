// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** PROTOCOL 20.4: how long the Tailscale step may take, its second try, and the failure that is shown. */
class StepsTest {
    @Test
    fun tailscaleGetsTheFullTimeoutWhenNothingElseCanAnswer() {
        // Mobile data, away from the PC: the home network and Bluetooth are set up but can't answer now.
        assertNull(Steps.tailscaleMs(lanNow = false, btNow = false))
        assertEquals(Steps.STEP_MS, Steps.tailscaleMs(lanNow = true, btNow = false))
        assertEquals(Steps.STEP_MS, Steps.tailscaleMs(lanNow = false, btNow = true))
    }

    @Test
    fun secondChanceOnlyForACutShortTailscaleAndOnceAMinute() {
        assertFalse(Steps.secondChance(tailscaleCutShort = false, lastAt = null, now = 1_000))
        assertTrue(Steps.secondChance(tailscaleCutShort = true, lastAt = null, now = 1_000))
        assertFalse(Steps.secondChance(true, lastAt = 1_000, now = 1_000 + Steps.SECOND_CHANCE_EVERY_MS - 1))
        assertTrue(Steps.secondChance(true, lastAt = 1_000, now = 1_000 + Steps.SECOND_CHANCE_EVERY_MS))
    }

    @Test
    fun theTailscaleFailureIsShownNotTheLastFallbacks() {
        val lan = ApiResult.Err(0, "PC not found on this network", true)
        // Tailscale on, no answer: say so (the home-network text means nothing away from home).
        assertEquals(Steps.NO_ANSWER, Steps.shown(ApiResult.Err(0, OrbitApi.TIMED_OUT, true), lan).message)
        assertEquals("Orbit not running", Steps.shown(ApiResult.Err(0, "Orbit not running", true), lan).message)
        // Tailscale off or not used: the fallback's own reason stays.
        assertEquals(lan, Steps.shown(ApiResult.Err(0, Steps.TAILSCALE_OFF, true), lan))
        assertEquals(lan, Steps.shown(null, lan))
        assertTrue(Steps.shown(ApiResult.Err(0, OrbitApi.TIMED_OUT, true), lan).unreachable)
    }

    @Test
    fun aTimeoutIsNamedByTheConstantTheStepsCompareWith() {
        assertEquals(OrbitApi.TIMED_OUT, OrbitApi.networkMessage(java.net.SocketTimeoutException("failed to connect")))
    }
}
