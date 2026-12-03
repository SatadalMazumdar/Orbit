// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"math"
	"slices"
	"testing"
	"time"
)

// The Mac's opening styles (island.opening, SPEC addendum): Classic, Swell, Bouncy and Snappy, each its
// own spring, lag and close. Swell is the default and keeps the spec's values; a missing, unknown or retired name
// (the retired Glow and Instant) is Swell.
func TestMxOpeningStyles(t *testing.T) {
	ms := time.Millisecond
	want := map[string]mxOpening{
		"classic": {Resp: 0.38, Damp: 0.80, Lag: 60 * ms, Close: 180 * ms},
		"swell":   {Resp: 0.22, Damp: 0.70, Lag: 60 * ms, Close: 170 * ms},
		"bouncy":  {Resp: 0.32, Damp: 0.55, Lag: 60 * ms, Close: 200 * ms},
		"snappy":  {Resp: 0.18, Damp: 1.0, Lag: 20 * ms, Close: 120 * ms},
	}
	for name, w := range want {
		if o := mxOpeningOf(name); o != w {
			t.Errorf("%s: %+v, want %+v", name, o, w)
		}
	}
	for _, name := range []string{"", "glow", "instant", "Swell", "slow"} {
		if o := mxOpeningOf(name); o != want["swell"] {
			t.Errorf("%q: %+v, want Swell", name, o)
		}
	}
}

// Whatever the style, the card stays 550 ms after the pointer left it on the Mac (700 ms on Windows).
func TestMxOpeningKeepsTheStay(t *testing.T) {
	t0 := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	closedAfter := func(m *mediaMachine, opening string) time.Duration {
		p := DefaultIslandPrefs
		p.Opening = opening
		m.setPrefs(p)
		m.pointer(t0, true)
		m.pointer(t0.Add(time.Second), false)
		for d := time.Duration(0); d < 3*time.Second; d += time.Millisecond {
			if m.phase(t0.Add(time.Second+d)) != phaseExpanded {
				return d
			}
		}
		return -1
	}
	for _, name := range []string{"classic", "swell", "bouncy", "snappy", "glow", ""} {
		if d := closedAfter(&mediaMachine{mac: true}, name); d != 550*time.Millisecond {
			t.Errorf("Mac %q: the card closed %v after the pointer left, want 550 ms", name, d)
		}
		if d := closedAfter(&mediaMachine{}, name); d != 700*time.Millisecond {
			t.Errorf("Windows %q: the card closed %v after the pointer left, want 700 ms", name, d)
		}
	}
}

// Each style's open is its own spring (the height trailing the width by its lag) and its close its own ease-out
// (the width trailing by the lag); the first-contact swell is the spec's quick spring in every style.
func TestMxOpeningMotion(t *testing.T) {
	rest := mxShape{X: 680, W: 152, H: 26, Rad: mxNotchRad}
	swell := mxShape{X: 672, W: 168, H: 30, Rad: mxNotchRad}
	card := mxShape{X: 546, W: 420, H: 104, Rad: mxNotchCardRad}
	for name, w := range map[string]struct{ zeta, resp, lag, close float64 }{
		"classic": {0.80, 0.38, 0.060, 0.240},
		"swell":   {0.70, 0.22, 0.060, 0.230},
		"bouncy":  {0.55, 0.32, 0.060, 0.260},
		"snappy":  {1.0, 0.18, 0.020, 0.140},
	} {
		o := mxOpeningOf(name)
		op := mxPlanFor(mxMotionOpen, rest, card, mxShape{}, o)
		if !nearf(op.H.Delay, w.lag, 1e-9) || op.W.Delay != 0 {
			t.Errorf("%s: open lags %v / %v, want the height %v s behind", name, op.W.Delay, op.H.Delay, w.lag)
		}
		for _, at := range []float64{0.03, 0.08, 0.12} { // before any of them settles
			p, _ := mxSpringAt(at, w.zeta, w.resp, 0)
			if s := op.At(at); !nearf(s.W, rest.W+(card.W-rest.W)*p, 1e-6) {
				t.Errorf("%s: open width at %v s is %v, want the spring's %v", name, at, s.W, rest.W+(card.W-rest.W)*p)
			}
		}
		om := 2 * math.Pi / w.resp
		if k, c := mxCASpring(op.W.spring()); !nearf(k, om*om, 1e-6) || !nearf(c, 2*w.zeta*om, 1e-9) {
			t.Errorf("%s: Core Animation spring %v / %v", name, k, c)
		}
		cl := mxPlanFor(mxMotionClose, card, rest, mxShape{}, o)
		if !nearf(cl.Dur(), w.close, 1e-9) || !nearf(cl.W.Delay, w.lag, 1e-9) {
			t.Errorf("%s: close runs %v s (width delay %v), want %v", name, cl.Dur(), cl.W.Delay, w.close)
		}
		if s := cl.At(w.close - w.lag); s.H != rest.H || s.W == rest.W {
			t.Errorf("%s: the close's height should be done and its width not at %v s: %+v", name, w.close-w.lag, s)
		}
		sw := mxPlanFor(mxMotionSwell, rest, swell, mxShape{}, o)
		if z, r := sw.W.spring(); z != 0.55 || r != 0.22 || sw.H.Delay != 0 {
			t.Errorf("%s: the swell is %v / %v s, lag %v", name, z, r, sw.H.Delay)
		}
	}
}

// The style is the card's: it grows open (from the rest or from the wings) and folds closed (into either) on the
// chosen style. The wings themselves (the compact pill, a waiting card, a folded call) appear, go and change width
// on Swell's motion whatever the style.
func TestMxOpeningLeavesTheWingsOnSwell(t *testing.T) {
	rest := mxShape{X: 680, W: 152, H: 26, Rad: mxNotchRad}
	wings := mxShape{X: 606, W: 300, H: 28, Rad: mxWingsRad}
	waiting := mxShape{X: 631, W: 250, H: 28, Rad: mxWingsRad}
	card := mxShape{X: 546, W: 420, H: 104, Rad: mxNotchCardRad}
	type motion struct {
		what             string
		kind             mxMotion
		from, to         mxShape
		fromCard, toCard bool
	}
	swell := mxOpeningOf("swell")
	for _, name := range []string{"classic", "bouncy", "snappy"} {
		o := mxOpeningOf(name)
		for _, m := range []motion{
			{"the wings appear", mxMotionOpen, rest, wings, false, false},
			{"the wings go", mxMotionClose, wings, rest, false, false},
			{"the wings narrow", mxMotionClose, wings, waiting, false, false},
		} {
			got := mxPlanFor(m.kind, m.from, m.to, mxShape{}, mxStyleOf(o, m.fromCard, m.toCard))
			if want := mxPlanFor(m.kind, m.from, m.to, mxShape{}, swell); got != want {
				t.Errorf("%s: %s on %+v / %+v, want Swell's %+v / %+v", name, m.what, got.W, got.H, want.W, want.H)
			}
		}
		for _, m := range []motion{
			{"the card opens from the rest", mxMotionOpen, rest, card, false, true},
			{"the card opens from the wings", mxMotionOpen, wings, card, false, true},
			{"the card folds into the wings", mxMotionClose, card, wings, true, false},
			{"the card folds into the rest", mxMotionClose, card, rest, true, false},
		} {
			got := mxPlanFor(m.kind, m.from, m.to, mxShape{}, mxStyleOf(o, m.fromCard, m.toCard))
			if want := mxPlanFor(m.kind, m.from, m.to, mxShape{}, o); got != want {
				t.Errorf("%s: %s doesn't use the style", name, m.what)
			}
		}
	}
}

// Snappy's spring is critically damped (a damping ratio of exactly 1): it rises to its end and never passes it.
// With no starting speed it is 1 - (1 + ωt)·e^(-ωt), so at ωt = 1 it is 1 - 2/e (0.2642…) and moves at ω/e.
// Bouncy's (0.55) passes its end by e^(-πζ/√(1-ζ²)), about 12.6 %, once.
func TestMxOpeningSpringShapes(t *testing.T) {
	sn := mxOpeningOf("snappy")
	w := 2 * math.Pi / sn.Resp
	if p, v := mxSpringAt(1/w, sn.Damp, sn.Resp, 0); !nearf(p, 0.26424111765711533, 1e-9) || !nearf(v, w*0.36787944117144233, 1e-6) {
		t.Errorf("snappy at ωt = 1: %v at %v/s, want 0.2642 at %v/s", p, v, w/math.E)
	}
	if p, v := mxSpringAt(0, sn.Damp, sn.Resp, 3); p != 0 || !nearf(v, 3, 1e-9) {
		t.Errorf("snappy keeps the speed it starts with: %v at %v/s", p, v)
	}
	peak := func(o mxOpening) float64 {
		m := 0.0
		for us := 0; us <= 10000; us++ { // a second, every 0.1 ms
			p, _ := mxSpringAt(float64(us)/10000, o.Damp, o.Resp, 0)
			if math.IsNaN(p) {
				return p
			}
			m = max(m, p)
		}
		return m
	}
	if p := peak(sn); p > 1 || p < 0.999 {
		t.Errorf("snappy peaks at %v, want it to reach 1 and never pass it", p)
	}
	if p := peak(mxOpeningOf("bouncy")); !nearf(p, 1.1263, 5e-4) {
		t.Errorf("bouncy peaks at %v, want about 1.126 (12.6 %% overshoot)", p)
	}
	rest := mxShape{X: 680, W: 152, H: 26, Rad: mxNotchRad}
	card := mxShape{X: 546, W: 420, H: 104, Rad: mxNotchCardRad}
	if d := mxPlanFor(mxMotionOpen, rest, card, mxShape{}, sn).Dur(); d <= 0 || d > 0.5 || math.IsNaN(d) {
		t.Errorf("snappy's open settles after %v s", d)
	}
}

// The window leaves room for every style's open, Bouncy's overshoot included: the shape and its shadow
// (mxEnvShadow) stay inside the window from the resting notch to the tallest card (settings) and back.
func TestMxOpeningFitsTheWindow(t *testing.T) {
	mon := iRect{0, 0, 1512, 982}
	rest := iRect{680, 0, 832, 32}
	card := iRect{546, 0, 966, 32 + mxMediaSetH}
	env := mxEnvelope(mon, rest, card)
	for name := range mxOpenings {
		o := mxOpeningOf(name)
		for _, m := range []struct {
			kind     mxMotion
			from, to iRect
		}{{mxMotionOpen, rest, card}, {mxMotionClose, card, rest}} {
			pl := mxPlanFor(m.kind, mxShapeOf(m.from, mxNotchRad), mxShapeOf(m.to, mxNotchCardRad), mxShape{}, o)
			for ms := 0.0; ms <= pl.Dur()*1000; ms++ {
				s := pl.At(ms / 1000)
				if s.X-mxEnvShadow < float64(env.L) || s.X+s.W+mxEnvShadow > float64(env.R) || s.Y+s.H+mxEnvShadow > float64(env.B) {
					t.Errorf("%s: at %v ms the shape %+v and its shadow leave the window %+v", name, ms, s, env)
					break
				}
			}
		}
	}
}

// Every named style has its values, and every style with values is offered.
func TestMxOpeningsMatchTheirNames(t *testing.T) {
	if len(Openings) != len(mxOpenings) || !slices.Contains(Openings, DefaultOpening) {
		t.Fatalf("Openings %v, mxOpenings %d, default %q", Openings, len(mxOpenings), DefaultOpening)
	}
	for _, name := range Openings {
		if _, ok := mxOpenings[name]; !ok {
			t.Errorf("%q has no values", name)
		}
	}
}
