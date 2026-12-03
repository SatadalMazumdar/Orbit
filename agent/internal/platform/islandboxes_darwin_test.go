// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

// The card kept built while tucked away (SPEC 3.2): closing stows it, opening unstows it in place of the resting
// box, and the list never loses or doubles a box. View ids are never messaged here.
func TestMxBoxesStowAndUnstow(t *testing.T) {
	const card, rest, wings, pre ID = 1, 2, 3, 4
	views := func(bs mxBoxes) (out []string) {
		for _, b := range bs {
			s := string(rune('0' + b.view))
			switch {
			case b.leaving:
				s += "-"
			case b.stowed:
				s += "s"
			}
			out = append(out, s)
		}
		return out
	}
	want := func(bs mxBoxes, w ...string) {
		t.Helper()
		got := views(bs)
		if len(got) != len(w) {
			t.Fatalf("boxes %v, want %v", got, w)
		}
		for i := range w {
			if got[i] != w[i] {
				t.Fatalf("boxes %v, want %v", got, w)
			}
		}
	}

	bs := mxBoxes{{view: card, placed: true}}
	if ok, gone := bs.stow(rest); ok || gone != 0 {
		t.Fatalf("stowed a box that isn't current: %v %v", ok, gone)
	}
	if ok, gone := bs.stow(card); !ok || gone != 0 {
		t.Fatalf("stow the card: %v %v", ok, gone)
	}
	bs = append(bs, mxPinned{view: rest}) // the resting box (newContent) comes in
	want(bs, "1s", "2")
	if c := bs.current(); bs[c].view != rest {
		t.Fatalf("current %d", c)
	}

	// opening before the resting box was ever shown: it goes, the card is current again
	if ok, gone := bs.unstow(card); !ok || gone != rest {
		t.Fatalf("unstow: %v %v", ok, gone)
	}
	want(bs, "1")

	// opening after it showed: it is replaced (fades out) and the card comes back newest
	bs.stow(card)
	bs = append(bs, mxPinned{view: rest, placed: true})
	if ok, gone := bs.unstow(card); !ok || gone != 0 {
		t.Fatalf("unstow: %v %v", ok, gone)
	}
	want(bs, "2-", "1")
	if ok, _ := bs.unstow(card); ok {
		t.Fatal("unstowed a box that isn't stowed")
	}

	// a card built out of sight (newStowed) while the wings show, then dropped as out of date
	bs = mxBoxes{{view: wings, placed: true}, {view: pre, stowed: true}}
	if c := bs.current(); bs[c].view != wings {
		t.Fatalf("current %d", c)
	}
	if !bs.drop(pre) || bs.drop(pre) {
		t.Fatal("drop the stowed card once")
	}
	want(bs, "3")

	// a card never shown can't be stowed: it goes
	bs = mxBoxes{{view: card}}
	if ok, gone := bs.stow(card); ok || gone != card {
		t.Fatalf("stow an unshown card: %v %v", ok, gone)
	}
	want(bs)
}
