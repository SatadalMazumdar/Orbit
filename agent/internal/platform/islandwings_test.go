// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"testing"
	"time"
)

// The wings (docs/wayfinder/island-smoothness/SPEC.md 4, shapes): the compact pill, a waiting card and a folded call
// widen the notch sideways at its own height.

// On the Mac a card that waits after its peek shows as wings (Windows tints its bar instead, and shows nothing with
// the bar off). Over full screen there are none, and pointing at them opens the card.
func TestMxWaitingCardShowsAsWings(t *testing.T) {
	t0 := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	card := []IslandCard{{ID: "otp1", Kind: "otp", Title: "Sign-in code"}}
	prefs := IslandPrefs{On: true, PopUp: true, Reveal: true, HideAfter: 5 * time.Second}

	mac := mediaMachine{mac: true}
	mac.setPrefs(prefs)
	mac.feedCards(at(0), card)
	if p := mac.phase(at(time.Second)); p != phaseExpanded {
		t.Fatalf("a new card peeks: phase %d", p)
	}
	if p := mac.phase(at(6 * time.Second)); p != phaseWaiting {
		t.Fatalf("after its peek the card waits as wings: phase %d, want %d", p, phaseWaiting)
	}
	if !mac.wantWindow(at(6 * time.Second)) {
		t.Fatal("the wings need the window")
	}
	mac.pointer(at(7*time.Second), true)
	if p := mac.phase(at(7 * time.Second)); p != phaseExpanded {
		t.Fatalf("pointing at the wings opens the card: phase %d", p)
	}
	mac.pointer(at(8*time.Second), false)
	if p := mac.phase(at(9 * time.Second)); p != phaseWaiting {
		t.Fatalf("after the stay it folds back into wings: phase %d", p)
	}
	mac.setQuiet(true)
	if p := mac.phase(at(10 * time.Second)); p != phaseHidden {
		t.Fatalf("over full screen there are no wings: phase %d", p)
	}
	mac.setQuiet(false)
	if p := mac.phase(at(11 * time.Second)); p != phaseWaiting {
		t.Fatalf("the wings come back when full screen ends: phase %d", p)
	}
	mac.feedCards(at(12*time.Second), nil)
	if p := mac.phase(at(12 * time.Second)); p != phaseHidden {
		t.Fatalf("no card, no wings: phase %d", p)
	}

	// a waiting card goes before the compact pill (Hide after: Never, something plays)
	both := mediaMachine{mac: true}
	both.setPrefs(IslandPrefs{On: true, PopUp: true, Reveal: true})
	both.feed(at(0), &MediaIslandItem{Title: "Song", Playing: true, Start: 1})
	if p := both.phase(at(7 * time.Second)); p != phaseCompact {
		t.Fatalf("something plays with Hide after Never: phase %d, want the compact pill", p)
	}
	both.feedCards(at(8*time.Second), card)
	if p := both.phase(at(15 * time.Second)); p != phaseWaiting {
		t.Fatalf("a waiting card and the compact pill: phase %d, want the card's wings", p)
	}

	// Windows never waits as wings: its bar, or nothing
	for _, bar := range []bool{true, false} {
		win := mediaMachine{}
		p := prefs
		p.Bar = bar
		win.setPrefs(p)
		win.feedCards(at(0), card)
		want := phaseHidden
		if bar {
			want = phaseBar
		}
		if got := win.phase(at(6 * time.Second)); got != want {
			t.Fatalf("Windows with the bar %v: phase %d, want %d", bar, got, want)
		}
	}
}

// The notch widened sideways at its own height, flush with the top and centred on it: about 300 points for the
// compact pill, 250 for a folded call or a waiting card. A display without a notch gets a black pill the menu bar's
// height (a virtual notch with its wings). A wider real notch keeps 40 points of wing either side.
func TestMxWingsShape(t *testing.T) {
	m4 := mxTuck{Area: iRect{678, 0, 834, 28}}
	if r := mxWingsRect(m4, mxWingsCmpW); r != (iRect{606, 0, 906, 28}) {
		t.Fatalf("compact pill's wings %+v, want 300 × 28 around the notch", r)
	}
	if r := mxWingsRect(m4, mxWingsW); r != (iRect{631, 0, 881, 28}) {
		t.Fatalf("waiting card's wings %+v, want 250 × 28 around the notch", r)
	}
	wide := mxTuck{Area: iRect{600, 0, 840, 32}}
	if r := mxWingsRect(wide, mxWingsW); r != (iRect{560, 0, 880, 32}) {
		t.Fatalf("wings on a 240-point notch %+v, want 40 points either side", r)
	}
	pill := mxTuckOf(islandMonitor{Bounds: iRect{1512, 0, 3432, 1080}, Work: iRect{1512, 24, 3432, 1080}}, "")
	if r := mxWingsRect(pill, mxWingsCmpW); r != (iRect{2322, 0, 2622, 24}) {
		t.Fatalf("wings without a notch %+v, want a 300 × 24 pill at the top centre", r)
	}
	// while wings show they are the hover area; otherwise it is the notch (or the pill's area)
	if r := m4.hover(0); r != m4.Area {
		t.Fatalf("hover area without wings %+v", r)
	}
	if r := m4.hover(mxWingsCmpW); r != (iRect{606, 0, 906, 28}) {
		t.Fatalf("hover area with wings %+v, want the wings", r)
	}
}

// A waiting card's wings: its icon in its colour on the left, a short word for its kind on the right.
func TestMxWaitingCardWord(t *testing.T) {
	for kind, want := range map[string]string{"otp": "Code", "meeting": "Event", "timer": "Timer", "alert": "Alert",
		"job": "Job", "info": "Info", "": "Card"} {
		if got := cardWord(IslandCard{Kind: kind, Title: "Something long enough not to fit"}); got != want {
			t.Errorf("kind %q: %q, want %q", kind, got, want)
		}
	}
}

// A folded call is wings 250 points wide on the display it stays on (mxCallStay), with a pulsing green dot on the
// left and the call time on the right; a call still ringing just says "Call" (the wing has room for a short word).
// The wings are its hover area then; unfolded, the notch (or the pill's area) at the card's top is.
func TestMxFoldedCallWings(t *testing.T) {
	built := islandMonitor{Name: "Built-in", Bounds: iRect{0, 0, 1512, 982}, Work: iRect{0, 33, 1512, 982},
		Notch: iRect{678, 0, 834, 28}, DPI: 96, Primary: true}
	benq := islandMonitor{Name: "BenQ", Bounds: iRect{1512, 0, 3432, 1080}, Work: iRect{1512, 30, 3432, 1080}, DPI: 96}
	if w := mxWingsRect(mxTuckOf(built, ""), mxWingsW); w != (iRect{631, 0, 881, 28}) {
		t.Fatalf("folded call %+v, want 250 × 28 around the notch", w)
	}
	if w := mxWingsRect(mxTuckOf(benq, ""), mxWingsW); w != (iRect{2347, 0, 2597, 30}) {
		t.Fatalf("folded call on the BenQ %+v, want a 250 × 30 pill at its top centre", w)
	}
	if z := mxTuckOf(built, "").hover(mxWingsW); z != (iRect{631, 0, 881, 28}) {
		t.Fatalf("folded, the hover area %+v, want the wings", z)
	}
	if z := mxTuckOf(built, "").hover(0); z != built.Notch {
		t.Fatalf("unfolded, the hover area %+v, want the notch", z)
	}
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	onPhone := mxCard{kind: mxOnPhone, IslandCall: IslandCall{Since: now.Add(-65 * time.Second)}}
	if s := mxCallWingsText(&onPhone, now); s != "01:05" {
		t.Fatalf("call on the phone %q, want the call time", s)
	}
	if s := mxCallWingsText(&mxCard{kind: mxRinging, IslandCall: IslandCall{Since: now}}, now); s != "Call" {
		t.Fatalf("ringing call %q", s)
	}
}

// What shows of each wing: beside a real notch the part outside it (47 points for 250-point wings on the M4's notch),
// so nothing hides behind the notch; beside a virtual one, up to 20 points short of the middle.
func TestMxWingRoom(t *testing.T) {
	m4 := mxTuck{Area: iRect{678, 0, 834, 28}}
	if r := mxWingRoom(m4, 250); r != 47 {
		t.Fatalf("M4, 250-point wings: %d, want 47", r)
	}
	if r := mxWingRoom(m4, 300); r != 72 {
		t.Fatalf("M4, the compact pill: %d, want 72", r)
	}
	pill := mxTuck{Area: iRect{870, 0, 1050, 24}, Pill: true}
	if r := mxWingRoom(pill, 250); r != 105 {
		t.Fatalf("no notch, 250-point wings: %d, want 105", r)
	}
}
