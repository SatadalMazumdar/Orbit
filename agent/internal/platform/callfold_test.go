// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"testing"
	"time"
)

func TestCallFold(t *testing.T) {
	t0 := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	ms := time.Millisecond
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	var f callFold
	want := func(d time.Duration, v foldView) {
		t.Helper()
		if got := f.view(at(d)); got != v {
			t.Fatalf("at %v: view %d, want %d", d, got, v)
		}
	}
	ring := []IslandCall{{PhoneID: "ph1", Caller: "Mom", State: "ringing", Incoming: true}}

	// callHideAfter 0 (the default): never folds
	f.setPrefs(DefaultIslandPrefs)
	f.feed(at(0), ring)
	want(time.Hour, foldOpen)
	if f.next(at(0)) != 0 || f.watch(at(time.Hour)) {
		t.Fatal("a call island that never folds wakes up or reads the cursor")
	}

	// 10 s after the calls last changed it folds; the timer ticking or muting doesn't count as a change
	p := DefaultIslandPrefs
	p.CallHideAfter = 10 * time.Second
	f = callFold{}
	f.setPrefs(p)
	if !f.feed(at(0), ring) {
		t.Fatal("a new call isn't a change")
	}
	if n := f.next(at(0)); n != 10*time.Second {
		t.Fatalf("next: %v", n)
	}
	want(9*time.Second, foldOpen)
	want(10*time.Second, foldBar)
	if !f.watch(at(10 * time.Second)) {
		t.Fatal("a folded island with reveal doesn't watch the edge")
	}
	same := []IslandCall{ring[0]}
	same[0].Since = at(5 * time.Second)
	if f.feed(at(11*time.Second), same) {
		t.Fatal("the timer counted as a change")
	}
	want(11*time.Second, foldBar)

	// ringing → active unfolds it for another 10 s
	active := []IslandCall{{PhoneID: "ph1", Caller: "Mom", State: "active", Incoming: true}}
	if !f.feed(at(20*time.Second), active) {
		t.Fatal("ringing → active isn't a change")
	}
	want(20*time.Second, foldOpen)
	want(29*time.Second, foldOpen)
	want(30*time.Second, foldBar)
	// a second call, a call ending, a call answered: each a change
	two := append([]IslandCall{{PhoneID: "ph2", State: "ringing"}}, active...)
	ended := []IslandCall{{PhoneID: "ph1", State: "ended"}}
	back := []IslandCall{active[0], {PhoneID: "ph2", State: "active"}}
	for i, c := range [][]IslandCall{two, ended, back} {
		d := time.Duration(40+20*i) * time.Second
		if !f.feed(at(d), c) {
			t.Fatalf("change %d not seen", i)
		}
		want(d, foldOpen)
		want(d+10*time.Second, foldBar)
	}
	// the same calls in another order: no change
	if f.feed(at(81*time.Second), []IslandCall{back[1], back[0]}) {
		t.Fatal("the same call counted as a change")
	}

	// the mouse on the bar unfolds it at once; it stays while the mouse does and 0.7 s after it left
	base := 100 * time.Second
	f.feed(at(base-20*time.Second), active)
	want(base, foldBar)
	f.pointer(at(base), true, false)
	want(base, foldOpen)
	want(base+time.Minute, foldOpen)
	if f.next(at(base+time.Minute)) != 0 {
		t.Fatal("a hovered island wakes up by itself")
	}
	f.pointer(at(base+time.Minute), false, false)
	want(base+time.Minute+600*ms, foldOpen)
	if n := f.next(at(base + time.Minute)); n != islandLeave {
		t.Fatalf("next after leaving: %v", n)
	}
	want(base+time.Minute+700*ms, foldBar)

	// resting at the edge: unfolds after islandDwell, stays while the mouse is in the zone or on the island
	base = 200 * time.Second
	f.pointer(at(base), false, true)
	f.pointer(at(base+150*ms), false, true)
	want(base+150*ms, foldBar)
	f.pointer(at(base+200*ms), false, true)
	want(base+200*ms, foldOpen)
	if !f.watch(at(base + 200*ms)) {
		t.Fatal("unfolded from the edge: not watching the zone")
	}
	f.pointer(at(base+time.Second), true, false) // down onto the island
	want(base+5*time.Second, foldOpen)
	if f.watch(at(base + 5*time.Second)) {
		t.Fatal("watching the cursor while the mouse is on the island (window messages tell)")
	}
	f.pointer(at(base+6*time.Second), false, true) // back up into the zone: still open, no new dwell
	want(base+7*time.Second, foldOpen)
	f.pointer(at(base+8*time.Second), false, false)
	want(base+8*time.Second+699*ms, foldOpen)
	if !f.watch(at(base + 8*time.Second)) {
		t.Fatal("not watching while about to fold (the mouse may come back)")
	}
	f.pointer(at(base+8*time.Second+300*ms), false, true) // came back during the leave delay: open again
	want(base+10*time.Second, foldOpen)
	f.pointer(at(base+10*time.Second), false, false)
	want(base+10*time.Second+700*ms, foldBar)

	// a brief pass through the zone doesn't unfold it
	base = 300 * time.Second
	f.pointer(at(base), false, true)
	f.pointer(at(base+100*ms), false, false)
	f.pointer(at(base+150*ms), false, true)
	f.pointer(at(base+300*ms), false, true)
	want(base+300*ms, foldBar)

	// reveal off: the edge does nothing, the bar still does, and nobody reads the cursor
	p.Reveal = false
	f.setPrefs(p)
	base = 400 * time.Second
	f.pointer(at(base), false, false)
	for i := range 10 {
		f.pointer(at(base+time.Duration(i)*100*ms), false, true)
	}
	want(base+time.Second, foldBar)
	if f.watch(at(base + time.Second)) {
		t.Fatal("reveal off but watching the cursor")
	}
	f.pointer(at(base+time.Second), true, false)
	want(base+time.Second, foldOpen)
	f.pointer(at(base+2*time.Second), false, false)
	want(base+2*time.Second+700*ms, foldBar)
	p.Reveal = true
	f.setPrefs(p)

	// a full-screen app: a folded island hides its bar and ignores the bar's spot and the edge …
	base = 500 * time.Second
	f.setQuiet(true)
	want(base, foldGone)
	if f.watch(at(base)) {
		t.Fatal("watching the edge under a full-screen app")
	}
	for i := range 10 {
		f.pointer(at(base+time.Duration(i)*100*ms), true, true)
	}
	want(base+time.Second, foldGone)
	// … but a change still shows it unfolded
	f.feed(at(base+2*time.Second), two)
	want(base+2*time.Second, foldOpen)
	want(base+12*time.Second, foldGone)
	f.setQuiet(false)
	want(base+12*time.Second, foldBar)
	f.pointer(at(base+13*time.Second), false, false)

	// held (the ended card, a dial prompt, the keyboard): never folded; letting go waits islandLeave
	base = 600 * time.Second
	want(base, foldBar)
	f.hold(at(base), true)
	want(base, foldOpen)
	want(base+time.Minute, foldOpen)
	if f.next(at(base)) != 0 || f.watch(at(base)) {
		t.Fatal("a held island wakes up or reads the cursor")
	}
	f.hold(at(base+time.Minute), false)
	want(base+time.Minute+600*ms, foldOpen)
	want(base+time.Minute+700*ms, foldBar)

	// no live calls (only the ended card / dial prompt, or closing): not folded
	f.feed(at(700*time.Second), nil)
	want(800*time.Second, foldOpen)
	if f.next(at(800*time.Second)) != 0 {
		t.Fatal("no calls but a wake-up")
	}

	// callHideAfter set back to 0: unfolds at once
	f.feed(at(900*time.Second), ring)
	want(910*time.Second, foldBar)
	p.CallHideAfter = 0
	f.setPrefs(p)
	want(910*time.Second, foldOpen)
}

func TestCallSig(t *testing.T) {
	a := IslandCall{PhoneID: "a", State: "active", Since: time.Unix(1, 0)}
	b := IslandCall{PhoneID: "b", State: "ringing"}
	if callSig([]IslandCall{a, b}) != callSig([]IslandCall{b, a}) {
		t.Fatal("order matters")
	}
	if callSig(nil) == callSig([]IslandCall{{}}) {
		t.Fatal("an empty call is no call")
	}
	a2 := a
	a2.Since, a2.Caller = time.Unix(99, 0), "Mom"
	if callSig([]IslandCall{a}) != callSig([]IslandCall{a2}) {
		t.Fatal("timer / name counted")
	}
	for _, c := range []IslandCall{{PhoneID: "a", State: "ended"}, {PhoneID: "a", State: "answering"},
		{PhoneID: "b", State: "active"}} {
		if callSig([]IslandCall{a}) == callSig([]IslandCall{c}) {
			t.Fatalf("%+v not a change", c)
		}
	}
}
