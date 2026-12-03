// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.PagerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch

/** Home's two pages: the classic grid on the left, the glance home (what Orbit opens on) on the right. */
object HomePages {
    const val CLASSIC = 0
    const val GLANCE = 1
    const val COUNT = 2
}

/**
 * Home = a two-page pager: [GlanceScreen] first (in the user's Home style), swipe right (finger left → right) for the
 * classic [HomeScreen], unchanged. [pager] lives in the caller so a trip to a device screen comes back to the same page; a new start always
 * opens on the glance page (nothing is stored).
 */
@Composable
fun HomePager(data: HomeData, cb: HomeCallbacks, radial: RadialState, banner: (@Composable () -> Unit)?, pager: PagerState) {
    val c = Orbit.colors
    val reduced = Orbit.reducedMotion
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    // Settings → Appearance → Home style; the classic page is one swipe right in every style.
    val style by remember { UiPrefs.get(context) }.homeStyle.collectAsStateWithLifecycle()
    val go: (Int) -> Unit = { p -> scope.launch { if (reduced) pager.scrollToPage(p) else pager.animateScrollToPage(p) } }
    // Back on the classic page returns to the glance page first. Registered before the pages, so their own handlers
    // (radial menu, expanded player) win while shown.
    BackHandler(enabled = pager.currentPage == HomePages.CLASSIC && !radial.open) { go(HomePages.GLANCE) }

    Box(Modifier.fillMaxSize().background(c.bg)) {
        // No paging while the radial menu is open: its drag (long-press, then slide to an action) must not turn the page.
        HorizontalPager(pager, Modifier.fillMaxSize(), userScrollEnabled = !radial.open, key = { it }) { page ->
            when (page) {
                HomePages.CLASSIC -> HomeScreen(data, cb, radial, banner)
                else -> GlanceScreen(data, cb, radial, banner, onClassic = { go(HomePages.CLASSIC) }, style = style)
            }
        }
        PageDots(pager.currentPage, go, Modifier.align(Alignment.TopCenter).statusBarsPadding().padding(top = 6.dp))
    }
}

/** Two small dots under the status bar; TalkBack gets the page and an action to switch instead of tiny targets. */
@Composable
private fun PageDots(current: Int, go: (Int) -> Unit, modifier: Modifier = Modifier) {
    val c = Orbit.colors
    val glance = current == HomePages.GLANCE
    Row(
        modifier.clearAndSetSemantics {
            contentDescription = if (glance) "Home, page 2 of 2. Swipe right for the classic view" else "Classic home, page 1 of 2. Swipe left for home"
            customActions = listOf(
                if (glance) CustomAccessibilityAction("Classic view") { go(HomePages.CLASSIC); true }
                else CustomAccessibilityAction("Home") { go(HomePages.GLANCE); true },
            )
        },
        horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        repeat(HomePages.COUNT) { i ->
            val on = i == current
            val w by animateDpAsState(if (on) 16.dp else 6.dp, tween(180), label = "dot")
            Box(Modifier.width(w).height(6.dp).clip(PillShape).background(if (on) c.text else c.faint))
        }
    }
}
