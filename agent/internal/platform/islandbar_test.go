// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"testing"
	"time"

	"orbit/internal/model"
)

// The rules here come from docs/wayfinder/island-smoothness/SPEC.md 3.5.

var barNow = time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)

// barItem is a 200 s track read at posS seconds, 0 s ago.
func barItem(posS float64, playing bool) *MediaIslandItem {
	return &MediaIslandItem{DeviceID: "pc", Title: "Song", DurationMs: 200_000, PositionMs: int64(posS * 1000),
		Playing: playing, At: barNow}
}

func keysEq(t *testing.T, got []mxBarKey, want ...mxBarKey) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("keys %+v, want %+v", got, want)
	}
	for i := range got {
		if got[i].T != want[i].T || !nearf(got[i].F, want[i].F, 1e-9) {
			t.Fatalf("keys %+v, want %+v", got, want)
		}
	}
}

func TestMxBarRunsLinearlyToTheTracksEnd(t *testing.T) {
	// a new bar (nothing shown yet) starts at the reading and runs to the end over the remaining play time
	run := mxBarRun(-1, barItem(50, true), false, barNow)
	keysEq(t, run.Keys, mxBarKey{0, 0.25}, mxBarKey{150 * time.Second, 1})
	if run.Glide {
		t.Fatal("a new bar jumps")
	}
	// the reading's age counts: read at 50 s, 2 s ago
	it := barItem(50, true)
	it.At = barNow.Add(-2 * time.Second)
	keysEq(t, mxBarRun(-1, it, false, barNow).Keys, mxBarKey{0, 0.26}, mxBarKey{148 * time.Second, 1})
}

func TestMxBarGlidesUnderASecondOff(t *testing.T) {
	// shown 0.8 s ahead of the reading: it glides back to the new spot, then runs on to the end
	run := mxBarRun(50.8/200, barItem(50, true), false, barNow)
	if !run.Glide {
		t.Fatal("0.8 s off should glide")
	}
	keysEq(t, run.Keys, mxBarKey{0, 50.8 / 200}, mxBarKey{mxBarGlide, (50 + mxBarGlide.Seconds()) / 200},
		mxBarKey{150 * time.Second, 1})
	// behind by 0.5 s: glides forward
	run = mxBarRun(49.5/200, barItem(50, true), false, barNow)
	keysEq(t, run.Keys, mxBarKey{0, 49.5 / 200}, mxBarKey{mxBarGlide, (50 + mxBarGlide.Seconds()) / 200},
		mxBarKey{150 * time.Second, 1})
	// less time left than a glide takes: straight to the end
	run = mxBarRun(199.8/200, barItem(199.9, true), false, barNow)
	keysEq(t, run.Keys, mxBarKey{0, 199.8 / 200}, mxBarKey{100 * time.Millisecond, 1})
}

func TestMxBarJumpsASecondOffOrMore(t *testing.T) {
	for _, shown := range []float64{51.0 / 200, 48.0 / 200, 0, 1} {
		run := mxBarRun(shown, barItem(50, true), false, barNow)
		if run.Glide {
			t.Fatalf("shown %v: %.1f s off should jump", shown, (shown*200)-50)
		}
		keysEq(t, run.Keys, mxBarKey{0, 0.25}, mxBarKey{150 * time.Second, 1})
	}
}

func TestMxBarFreezesOnPause(t *testing.T) {
	// a pause where the bar is: it holds there
	keysEq(t, mxBarRun(0.25, barItem(50, false), false, barNow).Keys, mxBarKey{0, 0.25})
	// a paused reading a little off glides to it and holds
	run := mxBarRun(50.4/200, barItem(50, false), false, barNow)
	if !run.Glide {
		t.Fatal("0.4 s off should glide")
	}
	keysEq(t, run.Keys, mxBarKey{0, 50.4 / 200}, mxBarKey{mxBarGlide, 0.25})
	// far off: jumps and holds
	keysEq(t, mxBarRun(0.5, barItem(50, false), false, barNow).Keys, mxBarKey{0, 0.25})
	// playing without a time to count from: held too
	it := barItem(50, true)
	it.At = time.Time{}
	keysEq(t, mxBarRun(-1, it, false, barNow).Keys, mxBarKey{0, 0.25})
	// a play resumes from the frozen spot
	keysEq(t, mxBarRun(0.25, barItem(50, true), false, barNow).Keys, mxBarKey{0, 0.25}, mxBarKey{150 * time.Second, 1})
}

func TestMxBarPendingPresses(t *testing.T) {
	// a pending ⏮ or ⏭ holds it at 0, whatever was shown
	keysEq(t, mxBarRun(0.6, barItem(120, true), true, barNow).Keys, mxBarKey{0, 0})
	keysEq(t, mxBarRun(-1, barItem(120, true), true, barNow).Keys, mxBarKey{0, 0})
	// the next track confirms it 0.3 s in: it glides from 0
	run := mxBarRun(0, barItem(0.3, true), false, barNow)
	if !run.Glide || run.Keys[0].F != 0 {
		t.Fatalf("from the held 0 to 0.3 s should glide: %+v", run)
	}
	// a pending ⏯ pause (show: PositionMs at the click, not playing) freezes it where it is
	var m pressModel
	m.feed(barNow, barItem(50, true))
	m.press(barNow.Add(2*time.Second), model.MediaPlayPause)
	shown, skipping := m.show(barNow.Add(2 * time.Second))
	keysEq(t, mxBarRun(0.26, shown, skipping, barNow.Add(2*time.Second)).Keys, mxBarKey{0, 0.26})
}

func TestMxBarWithoutADuration(t *testing.T) {
	it := barItem(50, true)
	it.DurationMs = 0
	if run := mxBarRun(0.3, it, false, barNow); run.Keys != nil {
		t.Fatalf("no duration, no bar: %+v", run)
	}
	if run := mxBarRun(0.3, nil, false, barNow); run.Keys != nil {
		t.Fatalf("no reading, no bar: %+v", run)
	}
	// past the end: full, held
	keysEq(t, mxBarRun(-1, barItem(201, true), false, barNow).Keys, mxBarKey{0, 1})
}

func TestMxBarWidthKeepsTheRoundEnds(t *testing.T) {
	// a 200-point track, 3 points tall: 0 is the round dot, 1 the whole track, linear between
	for _, c := range []struct{ f, w float64 }{{0, 3}, {1, 200}, {0.5, 101.5}} {
		if w := mxBarWidth(c.f, 200, 3); !nearf(w, c.w, 1e-9) {
			t.Fatalf("width at %v: %v, want %v", c.f, w, c.w)
		}
		if f := mxBarPart(c.w, 200, 3); !nearf(f, c.f, 1e-9) {
			t.Fatalf("part at %v: %v, want %v", c.w, f, c.f)
		}
	}
	if f := mxBarPart(1, 200, 3); f != 0 {
		t.Fatalf("narrower than the dot: %v", f)
	}
}
