// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"testing"
	"time"
)

// The ways the island used to get stuck: a Sticky card that kept it open for hours, a card that came over a
// full-screen app and never showed, times that stood still while the PC slept, and (Windows) a mouse that left
// without a leave message or animation frames that stopped coming.

// A Sticky card (an agent's question, an alarm) peeks for a bounded time, then waits tucked away: still there, still
// opened by the mouse, never open for good.
func TestStickyCardPeekIsBounded(t *testing.T) {
	t0 := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	ask := []IslandCard{{ID: "ask:1", Kind: "info", Title: "Deploy now?", Sticky: true, Until: at(24 * time.Hour)}}

	for _, mac := range []bool{false, true} {
		m := mediaMachine{mac: mac}
		tucked := phaseBar // Windows tints its bar; the Mac shows the card's wings
		if mac {
			tucked = phaseWaiting
		}
		want := func(d time.Duration, p islandPhase) {
			t.Helper()
			if got := m.phase(at(d)); got != p {
				t.Fatalf("mac %v, at %v: phase %d, want %d", mac, d, got, p)
			}
		}
		m.setPrefs(DefaultIslandPrefs) // hideAfter 10 s
		m.feedCards(at(0), ask)
		want(15*time.Second, phaseExpanded) // past hideAfter: it matters more than a song
		want(islandStickyPeek-time.Millisecond, phaseExpanded)
		if n := m.next(at(0)); n != islandStickyPeek {
			t.Fatalf("mac %v: next %v, want the end of the peek (%v)", mac, n, islandStickyPeek)
		}
		want(islandStickyPeek, tucked)
		want(10*time.Hour, tucked)
		if !m.card || !m.wantWindow(at(10*time.Hour)) {
			t.Fatalf("mac %v: the tucked card is gone", mac)
		}
		m.feedCards(at(10*time.Hour), ask) // the same card again (every refresh feeds it): no second peek
		want(10*time.Hour, tucked)

		// the mouse opens it; leaving closes it after the usual moment, not never
		m.pointer(at(11*time.Hour), true)
		want(11*time.Hour+time.Minute, phaseExpanded)
		m.pointer(at(11*time.Hour+time.Minute), false)
		want(11*time.Hour+time.Minute+m.leaveFor()-time.Millisecond, phaseExpanded)
		want(11*time.Hour+time.Minute+m.leaveFor(), tucked)

		// another Sticky card peeks again; hovered during its peek and left, it goes like any other card
		next := []IslandCard{{ID: "ask:2", Kind: "info", Title: "Run the migration?", Sticky: true}}
		m.feedCards(at(12*time.Hour), next)
		want(12*time.Hour+time.Second, phaseExpanded)
		m.pointer(at(12*time.Hour+2*time.Second), true)
		m.pointer(at(12*time.Hour+3*time.Second), false)
		want(12*time.Hour+3*time.Second+m.leaveFor(), tucked)
		if n := m.next(at(12*time.Hour + 4*time.Second)); n != 0 {
			t.Fatalf("mac %v: a tucked card wakes the island: %v", mac, n)
		}

		// × or a swipe ends a peek at once
		m.feedCards(at(13*time.Hour), ask)
		want(13*time.Hour, phaseExpanded)
		m.dismiss()
		want(13*time.Hour+time.Second, tucked)
	}

	// never shorter than the island's own hide time
	var m mediaMachine
	p := DefaultIslandPrefs
	p.HideAfter = 60 * time.Second
	m.setPrefs(p)
	m.feedCards(at(0), ask)
	if m.phase(at(59*time.Second)) != phaseExpanded || m.phase(at(60*time.Second)) != phaseBar {
		t.Fatal("a Sticky card with hideAfter 60 s doesn't peek for 60 s")
	}
}

// A card that came over a full-screen app has its peek when that app is gone; one that already showed does not
// peek twice, and a song's lost peek stays lost (TestMxPeekFollowsThePointersDisplay).
func TestCardPeeksAfterFullScreen(t *testing.T) {
	t0 := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	otp := []IslandCard{{ID: "otp:1", Kind: "otp", Title: "Code from Bank"}}
	ask := []IslandCard{{ID: "ask:1", Kind: "info", Title: "Deploy now?", Sticky: true}}

	var m mediaMachine
	want := func(d time.Duration, p islandPhase) {
		t.Helper()
		if got := m.phase(at(d)); got != p {
			t.Fatalf("at %v: phase %d, want %d", d, got, p)
		}
	}
	// refresh is what the window does on every update: full screen first, then the cards
	refresh := func(d time.Duration, quiet bool, cards []IslandCard) {
		m.setQuiet(quiet)
		m.feedCards(at(d), cards)
	}
	m.setPrefs(DefaultIslandPrefs) // hideAfter 10 s
	refresh(0, true, otp)
	want(0, phaseHidden)
	refresh(time.Minute, true, otp)
	want(time.Minute, phaseHidden)
	if n := m.next(at(time.Minute)); n != 0 {
		t.Fatalf("a waiting peek wakes the island over full screen: %v", n)
	}
	refresh(2*time.Minute, false, otp) // the full-screen app is gone
	want(2*time.Minute, phaseExpanded)
	want(2*time.Minute+9*time.Second, phaseExpanded) // its whole peek, from now
	want(2*time.Minute+10*time.Second, phaseBar)
	refresh(3*time.Minute, true, otp)
	refresh(4*time.Minute, false, otp)
	want(4*time.Minute, phaseBar) // it had its peek

	// a Sticky one has its longer peek
	m = mediaMachine{}
	m.setPrefs(DefaultIslandPrefs)
	refresh(0, true, ask)
	refresh(time.Hour, false, ask)
	want(time.Hour+islandStickyPeek-time.Second, phaseExpanded)
	want(time.Hour+islandStickyPeek, phaseBar)

	// a peek that full screen cut short was seen: no second one
	m = mediaMachine{}
	m.setPrefs(DefaultIslandPrefs)
	refresh(0, false, otp)
	want(time.Second, phaseExpanded)
	refresh(2*time.Second, true, otp)
	want(2*time.Second, phaseHidden)
	refresh(3*time.Second, false, otp)
	want(3*time.Second, phaseBar)

	// gone or dismissed meanwhile, or seen under the mouse: nothing afterwards
	m = mediaMachine{}
	m.setPrefs(DefaultIslandPrefs)
	refresh(0, true, otp)
	refresh(time.Second, true, nil)
	refresh(2*time.Second, false, nil)
	want(2*time.Second, phaseBar)
	refresh(3*time.Second, true, otp)
	m.dismiss()
	m.pointer(at(4*time.Second), false)
	refresh(5*time.Second, false, otp)
	want(5*time.Second, phaseBar)
	refresh(6*time.Second, true, ask)
	m.pointer(at(7*time.Second), true)
	m.pointer(at(8*time.Second), false)
	refresh(10*time.Second, false, ask)
	want(10*time.Second, phaseBar)
	// pop up off is for songs only (4.9): the card still has its peek afterwards
	p := DefaultIslandPrefs
	p.PopUp = false
	m = mediaMachine{}
	m.setPrefs(p)
	refresh(0, true, otp)
	refresh(time.Second, false, otp)
	want(time.Second, phaseExpanded)

	// the Mac: the card comes while the pointer's display is full screen (the machine learns it at the next
	// refresh); it shows once that display is clear, then waits as wings
	m = mediaMachine{mac: true}
	m.setPrefs(DefaultIslandPrefs)
	m.feedCards(at(0), otp)
	refresh(0, true, otp)
	want(0, phaseHidden)
	if n := m.next(at(0)); n != 0 {
		t.Fatalf("Mac: a waiting peek wakes the island over full screen: %v", n)
	}
	refresh(time.Minute, false, otp)
	want(time.Minute+9*time.Second, phaseExpanded)
	want(time.Minute+10*time.Second, phaseWaiting)
	refresh(2*time.Minute, true, otp)
	refresh(3*time.Minute, false, otp)
	want(3*time.Minute, phaseWaiting)
}

// Until and Ends are times of day. Go compares by the monotonic clock when both times carry its reading, and that
// clock stands still while the PC sleeps, so the cards are kept without it; a peek ends by whichever clock says so.
// (A sleep cannot be made in a test: every time Go hands out moves both clocks together.)
func TestCardTimesFollowTheWallClock(t *testing.T) {
	now := time.Now()
	until, ends := now.Add(time.Minute), now.Add(30*time.Second)
	if until == until.Round(0) {
		t.Skip("this clock has no monotonic reading")
	}
	SetIslandCards([]IslandCard{{ID: "a", Title: "A", Until: until, Ends: ends}})
	defer SetIslandCards(nil)
	got := currentIslandCards(now)
	if len(got) != 1 {
		t.Fatalf("cards: %d", len(got))
	}
	if got[0].Until != until.Round(0) || got[0].Ends != ends.Round(0) {
		t.Fatalf("Until %v / Ends %v keep a monotonic reading: a sleep stretches them", got[0].Until, got[0].Ends)
	}
	if len(currentIslandCards(until)) != 0 || len(currentIslandCards(until.Add(-time.Second))) != 1 {
		t.Fatal("a card is dropped at its Until")
	}
	SetIslandCards([]IslandCard{{ID: "a", Title: "A", Until: until, Ends: ends}}) // the same card: no change
	if c := currentIslandCards(now); len(c) != 1 || !cardsEqual(c, got) {
		t.Fatal("the same card again reads as another")
	}

	if !stillAhead(now, now.Add(time.Second)) || stillAhead(now, now) || stillAhead(now, now.Add(-time.Second)) {
		t.Fatal("stillAhead by both clocks")
	}
	wall := now.Round(0)
	if !stillAhead(wall, wall.Add(time.Second)) || stillAhead(wall.Add(time.Second), now.Add(time.Second)) ||
		stillAhead(now, time.Time{}) {
		t.Fatal("stillAhead by the wall clock")
	}
	// a peek whose time has passed on the wall clock is over, whatever its monotonic reading says
	var m mediaMachine
	m.setPrefs(DefaultIslandPrefs)
	m.feedCards(now, []IslandCard{{ID: "a", Title: "A"}})
	if m.phase(now) != phaseExpanded || m.phase(wall.Add(time.Hour)) != phaseBar {
		t.Fatal("a peek outlives its time")
	}
}

// Windows: how often the island looks at the mouse (islandPollEvery). The poll is what notices a mouse that left
// without a leave message, so it runs while the mouse is on the open card; with the mouse away and the card open it
// does not run at all, and tucked away it is no faster than it was.
func TestIslandPollEvery(t *testing.T) {
	for _, c := range []struct {
		name                             string
		reveal, tucked, zone, near, held bool
		want                             time.Duration
	}{
		{"tucked, reveal, mouse far", true, true, false, false, false, 3 * islandPollFast},
		{"tucked, reveal, mouse near", true, true, false, true, false, islandPollFast},
		{"tucked, reveal, mouse resting at the edge", true, true, true, true, false, islandPollFast},
		{"tucked, no reveal: full screen only", false, true, false, false, false, islandPollQuiet},
		{"open by a peek, mouse away", true, false, false, false, false, 0},
		{"open by a peek, mouse away, no reveal", false, false, false, false, false, 0},
		{"open by a peek, mouse near but not on it", true, false, false, true, false, 0},
		{"open under the mouse", true, false, false, true, true, islandPollQuiet},
		{"open under the mouse, no reveal", false, false, false, false, true, islandPollQuiet},
		{"open from the edge, mouse still there", true, false, true, true, true, islandPollFast},
		{"the reveal went off with the mouse at the edge", false, false, true, false, false, islandPollQuiet},
	} {
		if got := islandPollEvery(c.reveal, c.tucked, c.zone, c.near, c.held); got != c.want {
			t.Errorf("%s: every %v, want %v", c.name, got, c.want)
		}
	}
}

// Windows: the backstop timer draws a frame only when the display's frames stopped coming.
func TestFrameOverdue(t *testing.T) {
	t0 := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		since time.Duration
		want  bool
	}{{0, false}, {7 * time.Millisecond, false}, {17 * time.Millisecond, false}, {34 * time.Millisecond, false},
		{islandFrameLate, true}, {islandFrameBackstop, true}, {time.Second, true}} {
		if got := frameOverdue(t0.Add(c.since), t0); got != c.want {
			t.Errorf("%v after the last frame: overdue %v, want %v", c.since, got, c.want)
		}
	}
	if islandFrameLate >= islandFrameBackstop-10*time.Millisecond { // a timer comes up to ~10 ms early
		t.Error("the backstop timer would find its own last frame not overdue")
	}
}
