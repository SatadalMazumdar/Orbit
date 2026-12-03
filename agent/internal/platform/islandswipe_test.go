// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"math"
	"testing"
	"time"
)

func TestSwipeFling(t *testing.T) {
	const dpi = 96
	if !swipeFling(-pxAt(islandSwipe, dpi), 0, true, dpi) {
		t.Fatal("a long swipe up at the top flies off")
	}
	if swipeFling(-pxAt(4, dpi), 5000, true, dpi) {
		t.Fatal("a tiny twitch is no fling, however fast")
	}
	if !swipeFling(-pxAt(10, dpi), 900, true, dpi) {
		t.Fatal("a short fast flick up flies off")
	}
	if swipeFling(-pxAt(10, dpi), 100, true, dpi) {
		t.Fatal("a short slow swipe springs back")
	}
	if swipeFling(pxAt(40, dpi), 900, true, dpi) {
		t.Fatal("away from the edge never flies off")
	}
	if !swipeFling(pxAt(30, dpi), 0, false, dpi) {
		t.Fatal("at the bottom, a swipe down flies off")
	}
}

func TestSwipeBackAt(t *testing.T) {
	if got := swipeBackAt(40, 0); got != 40 {
		t.Fatalf("starts where it was let go: %d", got)
	}
	dipped := false
	for ms := 0; ms <= 600; ms += 10 {
		v := swipeBackAt(40, float64(ms)/1000)
		if v < 0 {
			dipped = true
			if v < -8 {
				t.Fatalf("overshoots only a touch: %d at %dms", v, ms)
			}
		}
	}
	if !dipped {
		t.Fatal("springs a touch past its spot")
	}
	if got := swipeBackAt(40, swipeBackDur.Seconds()); got != 0 {
		t.Fatalf("settled at its spot: %d", got)
	}
}

func TestSwipeFlyAt(t *testing.T) {
	prev, _ := swipeFlyAt(20, 120, 0)
	if prev != 20 {
		t.Fatalf("leaves from the hand: %d", prev)
	}
	for ms := 10; ms <= 220; ms += 10 {
		off, done := swipeFlyAt(20, 120, float64(ms)/1000)
		if off < prev {
			t.Fatalf("only moves off the edge: %d after %d", off, prev)
		}
		prev = off
		if done != (time.Duration(ms)*time.Millisecond >= swipeFlyDur) {
			t.Fatalf("done at %dms: %v", ms, done)
		}
	}
	if prev != 120 {
		t.Fatalf("ends out of sight: %d", prev)
	}
}

func TestSwipeFade(t *testing.T) {
	if swipeFade(0, 84) != 1 || swipeFade(-3, 84) != 1 {
		t.Fatal("opaque at rest and in the overshoot")
	}
	if f := swipeFade(42, 84); math.Abs(f-0.5) > 1e-9 {
		t.Fatalf("half faded half way: %v", f)
	}
	if f := swipeFade(200, 84); f < 0.09 || f > 0.11 {
		t.Fatalf("a trace left at the edge: %v", f)
	}
}

func TestIslandStretch(t *testing.T) {
	lin := func(t float64) float64 { return min(t/0.3, 1) }
	ew, eh := islandStretch(true, 0.1, lin)
	if ew <= eh {
		t.Fatalf("growing, the width leads: %v %v", ew, eh)
	}
	ew, eh = islandStretch(false, 0.1, lin)
	if eh <= ew {
		t.Fatalf("shrinking, the height leads: %v %v", ew, eh)
	}
	ew, eh = islandStretch(true, 1, lin)
	if ew != 1 || eh != 1 {
		t.Fatalf("both arrive: %v %v", ew, eh)
	}
}

// No dragging on the Mac (SPEC 4): once a press moves past the slop it is a swipe if it goes mostly up, and
// otherwise nothing (not a drag, and not a click when it is let go).
func TestMxPressMoves(t *testing.T) {
	for _, c := range []struct {
		dx, dy int32
		want   mxMove
	}{
		{0, 0, mxMoveNone}, {3, -4, mxMoveNone}, // still a click
		{0, -5, mxMoveSwipe}, {4, -9, mxMoveSwipe}, {-9, -9, mxMoveSwipe}, // up
		{0, 5, mxMoveStray}, {30, 0, mxMoveStray}, {-30, -10, mxMoveStray}, {10, 40, mxMoveStray}, // down or sideways
	} {
		if got := mxPressMove(c.dx, c.dy); got != c.want {
			t.Errorf("a press moving %d, %d: %v, want %v", c.dx, c.dy, got, c.want)
		}
	}
}
