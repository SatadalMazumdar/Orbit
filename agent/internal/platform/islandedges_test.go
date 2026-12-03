// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

// Content follows its edge (SPEC addendum). Each element of a layout rides the side it sits on: the left
// half the shape's left edge, the right half its right edge; a plain view across most of the width (the progress
// track, the hairline, a row's box) stretches with both, and one centred on the middle stays centred. The frames are
// the real card's at 420 points and the wings' at 300.
func TestMxEdgeOf(t *testing.T) {
	for _, c := range []struct {
		what     string
		x, w, in float64
		plain    bool
		want     mxEdge
	}{
		{"the art", 10, 56, 420, false, mxEdgeLeft},
		{"the title", 78, 172, 420, false, mxEdgeLeft},
		{"an island card's icon", 12, 34, 420, true, mxEdgeLeft},
		{"⏯", 302, 36, 420, false, mxEdgeRight},
		{"the settings button", 384, 28, 420, false, mxEdgeRight},
		{"an island card's countdown", 300, 66, 420, false, mxEdgeRight},
		{"the progress track", 78, 296, 420, true, mxEdgeStretch},
		{"the hairline", 14, 392, 420, true, mxEdgeStretch},
		{"the content below the notch", 0, 420, 420, true, mxEdgeStretch},
		{"a call row", 12, 396, 420, true, mxEdgeStretch},
		{"the grab handle", 192, 36, 420, true, mxEdgeCentre},
		{"a centred label", 160, 100, 420, false, mxEdgeCentre},
		{"a wide label never stretches (its text would)", 14, 392, 420, false, mxEdgeCentre},
		{"a wide label off the middle", 78, 296, 420, false, mxEdgeRight},
		{"the left wing's art", 6, 16, 300, false, mxEdgeLeft},
		{"the right wing's indicator", 278, 16, 300, false, mxEdgeRight},
	} {
		if got := mxEdgeOf(c.x, c.w, c.in, c.plain); got != c.want {
			t.Errorf("%s (%v + %v of %v): %v, want %v", c.what, c.x, c.w, c.in, got, c.want)
		}
	}
}

// During a motion each element keeps its distance to its edge (its left margin, its right margin, both, or its
// offset from the middle), at every moment of every style's open and close, the wings' too; at rest it is exactly
// where the layout put it.
func TestMxEdgeFollowsTheShape(t *testing.T) {
	const layout = 420.0
	elems := []struct {
		what string
		x, w float64
		edge mxEdge
	}{
		{"art", 10, 56, mxEdgeLeft}, {"⏯", 302, 36, mxEdgeRight}, {"track", 78, 296, mxEdgeStretch},
		{"grip", 192, 36, mxEdgeCentre},
	}
	for _, e := range elems {
		if x, w := mxEdgeAt(e.edge, e.x, e.w, 0); x != e.x || w != e.w {
			t.Errorf("%s at rest: %v + %v, want the layout's %v + %v", e.what, x, w, e.x, e.w)
		}
	}
	rest := mxShape{X: 680, W: 152, H: 32, Rad: mxNotchRad}
	wings := mxShape{X: 606, W: 300, H: 32, Rad: mxWingsRad}
	card := mxShape{X: 546, W: layout, H: 296, Rad: mxNotchCardRad}
	for name := range mxOpenings {
		for _, m := range []struct {
			kind     mxMotion
			from, to mxShape
		}{{mxMotionOpen, rest, card}, {mxMotionClose, card, rest}, {mxMotionOpen, wings, card},
			{mxMotionClose, card, wings}} {
			pl := mxPlanFor(m.kind, m.from, m.to, mxShape{}, mxOpeningOf(name))
			for ms := 0.0; ms <= pl.Dur()*1000+1; ms += 5 {
				s := pl.At(ms / 1000)
				for _, e := range elems {
					x, w := mxEdgeAt(e.edge, e.x, e.w, s.W-layout)
					l, r := x, s.W-(x+w) // its margins in the shape now
					ok := true
					switch e.edge {
					case mxEdgeLeft:
						ok = nearf(l, e.x, 1e-9) && w == e.w
					case mxEdgeRight:
						ok = nearf(r, layout-e.x-e.w, 1e-9) && w == e.w
					case mxEdgeStretch:
						ok = nearf(l, e.x, 1e-9) && nearf(r, layout-e.x-e.w, 1e-9)
					case mxEdgeCentre:
						ok = nearf(x+w/2-s.W/2, e.x+e.w/2-layout/2, 1e-9) && w == e.w
					}
					if !ok {
						t.Errorf("%s, %v → %v at %v ms: %s at %v + %v in a shape %v wide", name, m.from.W, m.to.W, ms, e.what, x, w, s.W)
					}
				}
			}
		}
	}
	if _, w := mxEdgeAt(mxEdgeStretch, 78, 296, 120-layout); w != 0 { // the card folding into the 120-point pill
		t.Errorf("a stretched element narrower than nothing: %v", w)
	}
}
