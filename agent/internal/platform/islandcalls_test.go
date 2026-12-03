// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"slices"
	"testing"
)

// Calls in the notch (docs/wayfinder/island-smoothness/SPEC.md 4): the call shows in each display's black card, with
// no window of its own.

// While a call rings it shows on every display; once it is answered, declined or folded it stays on the display the
// pointer was on then, even when the pointer moves on. A display that goes takes it to the pointer's.
func TestMxCallShowsWhereItRings(t *testing.T) {
	names := []string{"Built-in", "BenQ"}
	var s mxCallStay
	if got := s.where(true, names, "BenQ"); !slices.Equal(got, names) {
		t.Fatalf("ringing: %v, want every display", got)
	}
	if got := s.where(false, names, "BenQ"); !slices.Equal(got, []string{"BenQ"}) {
		t.Fatalf("answered with the pointer on the BenQ: %v", got)
	}
	if got := s.where(false, names, "Built-in"); !slices.Equal(got, []string{"BenQ"}) {
		t.Fatalf("the pointer moved on: %v, want the BenQ still", got)
	}
	if got := s.where(false, []string{"Built-in"}, "Built-in"); !slices.Equal(got, []string{"Built-in"}) {
		t.Fatalf("the BenQ went: %v", got)
	}
	if got := s.where(true, names, "BenQ"); !slices.Equal(got, names) {
		t.Fatalf("a second call rings: %v, want every display again", got)
	}
	if got := s.where(false, names, "BenQ"); !slices.Equal(got, []string{"BenQ"}) {
		t.Fatalf("… and is answered on the BenQ: %v", got)
	}
}

// A call shows everywhere while a visible pill rings and the island isn't folded.
func TestMxCallEverywhere(t *testing.T) {
	ring := mxCard{kind: mxRinging}
	onPhone := mxCard{kind: mxOnPhone}
	if !mxCallEverywhere([]mxCard{onPhone, ring}, []int{0, 1}, false) {
		t.Fatal("a second call rings: everywhere")
	}
	if mxCallEverywhere([]mxCard{ring}, []int{0}, true) {
		t.Fatal("folded while ringing: one display")
	}
	if mxCallEverywhere([]mxCard{onPhone, ring}, []int{0}, false) {
		t.Fatal("the ringing pill is hidden: one display")
	}
}

// The call is the black card 420 points wide growing out of the notch (or the pill's menu bar strip), its pills as
// rows under the notch, one under another with a 6-point gap, inset from the card's round bottom corners. Several
// calls make the card taller.
func TestMxCallCard(t *testing.T) {
	m4 := mxTuck{Area: iRect{678, 0, 834, 28}}
	r, rows := mxCallCard(m4, []int32{64})
	if r != (iRect{546, 0, 966, 100}) {
		t.Fatalf("one ringing call: %+v, want 420 × (28 + 64 + 8) out of the notch", r)
	}
	if !slices.Equal(rows, []iRect{{12, 0, 408, 64}}) {
		t.Fatalf("its row: %+v", rows)
	}
	r, rows = mxCallCard(m4, []int32{64, 48})
	if r != (iRect{546, 0, 966, 154}) {
		t.Fatalf("two calls: %+v, want 28 + 64 + 6 + 48 + 8 tall", r)
	}
	if !slices.Equal(rows, []iRect{{12, 0, 408, 64}, {12, 70, 408, 118}}) {
		t.Fatalf("their rows: %+v", rows)
	}
	pill := mxTuck{Area: iRect{870, 0, 1050, 24}, Pill: true}
	if r, _ := mxCallCard(pill, []int32{48}); r != (iRect{750, 0, 1170, 80}) {
		t.Fatalf("no notch: %+v, want 420 × (24 + 48 + 8) at the top centre", r)
	}
}

// Over a full-screen app a call still shows its card, ringing or answered, but folded wings hide there until full
// screen ends. A display the call isn't on shows none of it.
func TestMxCallOverFullScreen(t *testing.T) {
	cases := []struct {
		on, folded, quiet bool
		want              mxCallShow
	}{
		{true, false, false, mxCallShowsCard},
		{true, false, true, mxCallShowsCard},
		{true, true, false, mxCallShowsWings},
		{true, true, true, mxCallShowsNone},
		{false, false, false, mxCallShowsNone},
	}
	for _, c := range cases {
		if got := mxCallShowOn(c.on, c.folded, c.quiet); got != c.want {
			t.Errorf("on %v folded %v quiet %v: %d, want %d", c.on, c.folded, c.quiet, got, c.want)
		}
	}
}
