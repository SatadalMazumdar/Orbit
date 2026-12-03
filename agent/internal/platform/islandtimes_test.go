// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"testing"
	"time"
)

// The timings that differ per system (docs/wayfinder/island-smoothness/SPEC.md 6): the Mac rests 100 ms and stays
// 550 ms; Windows keeps 200 ms and 700 ms. The settings card stays 1.5 s on both.
func TestIslandTimesPerSystem(t *testing.T) {
	t0 := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	ms := time.Millisecond
	stay := func(m *mediaMachine) (open, closed time.Duration) {
		m.setPrefs(DefaultIslandPrefs)
		m.pointer(at(0), true)
		m.pointer(at(time.Second), false)
		for d := time.Duration(0); d < 3*time.Second; d += ms {
			if m.phase(at(time.Second+d)) == phaseExpanded {
				open = d
			} else if closed == 0 {
				closed = d
			}
		}
		return open, closed
	}
	mac, win := mediaMachine{mac: true}, mediaMachine{}
	if _, c := stay(&mac); c != 550*ms {
		t.Fatalf("Mac: the card closed %v after the pointer left, want 550 ms", c)
	}
	if _, c := stay(&win); c != 700*ms {
		t.Fatalf("Windows: the card closed %v after the pointer left, want 700 ms", c)
	}
	for _, m := range []*mediaMachine{{mac: true}, {}} {
		m.setPrefs(DefaultIslandPrefs)
		m.pointer(at(0), true)
		m.openSettings(at(0), true)
		m.pointer(at(time.Second), false)
		if m.phase(at(2499*ms)) != phaseSettings || m.phase(at(2500*ms)) == phaseSettings {
			t.Fatalf("mac %v: the settings card doesn't stay 1.5 s", m.mac)
		}
	}
	if !win.wantWindow(at(10 * time.Second)) {
		t.Fatal("Windows: the bar needs its window")
	}
	m := mediaMachine{mac: true}
	m.setPrefs(IslandPrefs{On: true, Bar: true, HideAfter: 10 * time.Second})
	if p := m.phase(at(0)); p != phaseHidden {
		t.Fatalf("Mac: tucked away shows phase %d, want nothing (no bar on the Mac)", p)
	}
	if m.wantWindow(at(0)) {
		t.Fatal("Mac: the bar setting alone wants a window")
	}
	if mxRest != 100*ms || islandDwell != 200*ms {
		t.Fatalf("rest: Mac %v, Windows %v", mxRest, islandDwell)
	}
}

func TestMxFoldStaysTheMacStay(t *testing.T) {
	t0 := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	ring := []mxCard{{key: "c|p1", kind: mxRinging, IslandCall: IslandCall{State: "ringing"}}}
	var f mxFold
	f.see(t0, mxFoldSig(ring, []int{0}))
	f.pointer(t0.Add(time.Minute), true)
	f.pointer(t0.Add(2*time.Minute), false)
	left := t0.Add(2 * time.Minute)
	if f.folded(left.Add(549*time.Millisecond), time.Second, true) || !f.folded(left.Add(550*time.Millisecond), time.Second, true) {
		t.Fatal("the call island doesn't refold 550 ms after the pointer left")
	}
}

// Full screen counts per display on the Mac (SPEC 4): the refresh tells the machine whether the display a peek would
// use (the pointer's) is quiet, just before it asks for the phase. A song that starts while the machine still holds
// another display's full screen peeks once the pointer's display is known to be clear; with the pointer on a
// full-screen display there is no peek anywhere, and none later either. Windows keeps deciding when the song arrives.
func TestMxPeekFollowsThePointersDisplay(t *testing.T) {
	t0 := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	song := func(start int64) *MediaIslandItem {
		return &MediaIslandItem{Title: "Song", Playing: true, Start: start}
	}
	p := DefaultIslandPrefs
	p.HideAfter = 5 * time.Second

	m := mediaMachine{mac: true}
	m.setPrefs(p)
	m.setQuiet(true) // the pointer was on a full-screen display at the last refresh
	m.feed(at(0), song(1))
	m.setQuiet(false) // the refresh: the pointer is now on a clear display
	if ph := m.phase(at(time.Millisecond)); ph != phaseExpanded {
		t.Fatalf("Mac: phase %d, want the peek on the pointer's display", ph)
	}

	m = mediaMachine{mac: true}
	m.setPrefs(p)
	m.feed(at(0), song(1))
	m.setQuiet(true) // the refresh: the pointer is on a full-screen display
	if ph := m.phase(at(time.Millisecond)); ph != phaseHidden {
		t.Fatalf("Mac: phase %d over full screen, want no peek", ph)
	}
	m.setQuiet(false)
	if ph := m.phase(at(time.Second)); ph != phaseHidden {
		t.Fatalf("Mac: phase %d after full screen ended, want the lost peek to stay lost", ph)
	}

	w := mediaMachine{}
	w.setPrefs(p)
	w.setQuiet(true)
	w.feed(at(0), song(1))
	w.setQuiet(false)
	if ph := w.phase(at(time.Millisecond)); ph == phaseExpanded {
		t.Fatal("Windows: a song that started over full screen peeks afterwards")
	}
}
