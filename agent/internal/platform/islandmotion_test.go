// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"math"
	"testing"
)

// The numbers here come from docs/wayfinder/island-smoothness/SPEC.md (3.2 and the timings table in 6).

// The notch's resting shape on the M4 (152 × 26) and the card it opens to (420 × 144), centred in a 520-point window.
var (
	motionRest = mxShape{X: 184, Y: 0, W: 152, H: 26, Rad: 8}
	motionCard = mxShape{X: 50, Y: 0, W: 420, H: 144, Rad: 24}
)

func nearf(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestMxOpenSpringMatchesTheSpec(t *testing.T) {
	k, c := mxCASpring(0.70, 0.22) // Swell's, the spec's
	if !nearf(k, 815.7, 0.1) || !nearf(c, 40.0, 0.05) {
		t.Fatalf("CASpringAnimation stiffness %v damping %v, want ≈ 815.7 and ≈ 40.0", k, c)
	}
	pl := mxPlanFor(mxMotionOpen, motionRest, motionCard, mxShape{}, mxOpeningOf(""))
	// the width leads; the height waits 60 ms
	if s := pl.At(0.059); s.H != motionRest.H || s.W <= motionRest.W+10 {
		t.Fatalf("at 59 ms: %+v (the height starts 60 ms after the width)", s)
	}
	// it overshoots 4.6 %
	peak := 0.0
	for ms := 0; ms <= 600; ms++ {
		peak = max(peak, pl.At(float64(ms)/1000).W)
	}
	if over := (peak - motionCard.W) / (motionCard.W - motionRest.W); !nearf(over, 0.046, 0.002) {
		t.Fatalf("overshoot %.4f, want 0.046", over)
	}
	// within half a point of the card 327 ms after it starts, and it stays there
	settled := func(s mxShape) bool {
		return nearf(s.X, motionCard.X, 0.5) && nearf(s.W, motionCard.W, 0.5) && nearf(s.Y, motionCard.Y, 0.5) &&
			nearf(s.H, motionCard.H, 0.5)
	}
	last := 0
	for ms := 0; ms <= 1000; ms++ {
		if !settled(pl.At(float64(ms) / 1000)) {
			last = ms
		}
	}
	if last < 320 || last > 330 {
		t.Fatalf("last frame more than half a point off at %d ms, want about 327", last)
	}
	if d := pl.Dur(); d < 0.326 || d > 0.34 {
		t.Fatalf("Dur %v", d)
	}
	if pl.At(5) != motionCard {
		t.Fatalf("end %+v", pl.At(5))
	}
}

func TestMxCloseEasesOutHeightFirst(t *testing.T) {
	pl := mxPlanFor(mxMotionClose, motionCard, motionRest, mxShape{}, mxOpeningOf(""))
	if d := pl.Dur(); !nearf(d, 0.230, 1e-9) {
		t.Fatalf("close lasts %v s, want 0.230 (170 ms plus the 60 ms lag)", d)
	}
	// the height folds first; the width follows 60 ms later
	if s := pl.At(0.059); s.W != motionCard.W || s.H >= motionCard.H-20 {
		t.Fatalf("at 59 ms: %+v", s)
	}
	// a cubic ease-out (control points 0.215, 0.61, 0.355, 1): at half its time about 1 - 0.5³ of the way
	if s := pl.At(0.085); !nearf((motionCard.H-s.H)/(motionCard.H-motionRest.H), 0.875, 0.02) {
		t.Fatalf("height at half the ease-out: %v", s.H)
	}
	// nothing passes the end
	for ms := 0; ms <= 240; ms++ {
		if s := pl.At(float64(ms) / 1000); s.H < motionRest.H || s.W < motionRest.W {
			t.Fatalf("passes the end at %d ms: %+v", ms, s)
		}
	}
	if pl.At(0.230) != motionRest {
		t.Fatalf("end %+v", pl.At(0.230))
	}
	// the content fades out over the first 60 % of the close
	if outAt, outFor, _, _ := pl.Fades(); outAt != 0 || !nearf(outFor, 0.138, 1e-9) {
		t.Fatalf("fade out %v for %v", outAt, outFor)
	}
}

func TestMxOpenFadesTheContentIn(t *testing.T) {
	pl := mxPlanFor(mxMotionOpen, motionRest, motionCard, mxShape{}, mxOpeningOf(""))
	outAt, outFor, inAt, inFor := pl.Fades()
	if outAt != 0 || !nearf(outFor, 0.06, 1e-9) || !nearf(inAt, 0.06, 1e-9) || !nearf(inFor, 0.16, 1e-9) {
		t.Fatalf("fades: out %v+%v, in %v+%v; want the new content in from 60 to 220 ms", outAt, outFor, inAt, inFor)
	}
}

func TestMxReopenDuringACloseKeepsItsPlaceAndSpeed(t *testing.T) {
	cl := mxPlanFor(mxMotionClose, motionCard, motionRest, mxShape{}, mxOpeningOf(""))
	at, vel := cl.At(0.1), cl.Velocity(0.1)
	if vel.H >= 0 || vel.W >= 0 {
		t.Fatalf("a close is shrinking: %+v", vel)
	}
	op := mxPlanFor(mxMotionOpen, at, motionCard, vel, mxOpeningOf(""))
	if op.At(0) != at {
		t.Fatalf("starts at %+v, want where the close was, %+v", op.At(0), at)
	}
	// both sides are moving, so neither waits, and each keeps its speed for a moment
	v := op.Velocity(0)
	if !nearf(v.W, vel.W, 1) || !nearf(v.H, vel.H, 1) || !nearf(v.X, vel.X, 1) {
		t.Fatalf("speed at the reopen %+v, want %+v", v, vel)
	}
	if op.At(3) != motionCard {
		t.Fatalf("end %+v", op.At(3))
	}
}

func TestMxMoveWithoutResizeHasNoLag(t *testing.T) {
	// the shortcut row comes: only the height changes, so it doesn't wait for a width that isn't moving
	to := motionCard
	to.H += 40
	pl := mxPlanFor(mxMotionOpen, motionCard, to, mxShape{}, mxOpeningOf(""))
	if s := pl.At(0.03); s.H <= motionCard.H+5 {
		t.Fatalf("at 30 ms the height is still %v", s.H)
	}
}

func TestMxEnvelopeHoldsTheShapes(t *testing.T) {
	mon := iRect{0, 0, 1512, 982}
	bar := iRect{732, 37, 780, 43}    // tucked away under the menu bar
	card := iRect{546, 35, 966, 179}  // the card
	env := mxEnvelope(mon, bar, card) // top-down points
	if env.T != mon.T {
		t.Fatalf("a top island's window reaches the display's top edge: %+v", env)
	}
	room := int32(mxEnvShadow)
	if env.L > card.L-room || env.R < card.R+room || env.B < card.B+room+int32(0.04*float64(card.h())) {
		t.Fatalf("no room for the shadow and the overshoot: %+v around %+v", env, card)
	}
	if env.w() > card.w()+card.w()*3/10+2*room || env.h() > card.B+card.h()*3/10+room { // Bouncy's 12.6 % each way

		t.Fatalf("far larger than the card: %+v", env)
	}
	if !mxHolds(env, mon, bar, card) {
		t.Fatal("holds what it was made for")
	}
	if !mxHolds(env, mon, iRect{546, 35, 966, 120}) {
		t.Fatal("a smaller card needs no new window")
	}
	if mxHolds(env, mon, iRect{546, 35, 966, 300}) {
		t.Fatal("a taller card needs a bigger window")
	}
	if mxHolds(env, iRect{1512, 0, 3432, 1080}, iRect{2262, 35, 2682, 179}) {
		t.Fatal("another display needs another window")
	}
	// clamped to its display: never past its edges
	edge := mxEnvelope(mon, iRect{1300, 35, 1510, 100})
	if edge.R > mon.R || edge.L < mon.L {
		t.Fatalf("spans past the display: %+v", edge)
	}
	// an island at the bottom reaches the bottom edge instead
	low := mxEnvelope(mon, iRect{546, 800, 966, 944})
	if low.B != mon.B || low.T > 800-room {
		t.Fatalf("bottom island: %+v", low)
	}
}

func TestMxInShapeSkipsTheCorners(t *testing.T) {
	s := mxShape{X: 100, Y: 50, W: 200, H: 100, Rad: 20}
	for _, c := range []struct {
		x, y float64
		in   bool
	}{
		{200, 100, true},  // the middle
		{101, 100, true},  // just inside the left edge
		{99, 100, false},  // just outside it
		{101, 51, false},  // the top-left corner, outside the curve
		{106, 56, true},   // … inside it
		{299, 149, false}, // the bottom-right corner, outside the curve
		{200, 151, false}, // under it
	} {
		if got := mxInShape(s, false, c.x, c.y); got != c.in {
			t.Errorf("(%v, %v): %v, want %v", c.x, c.y, got, c.in)
		}
	}
}
