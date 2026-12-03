// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"slices"
	"testing"
	"unicode/utf8"
)

func TestFitButtons(t *testing.T) {
	sum := func(ws []int32, gap int32) int32 {
		s := gap * int32(len(ws)-1)
		for _, w := range ws {
			s += w
		}
		return s
	}
	// fits: unchanged
	if got := fitButtons([]int32{80, 90, 70}, 400, 8, 56); !slices.Equal(got, []int32{80, 90, 70}) {
		t.Fatalf("fits: %v", got)
	}
	// two long answers and Open: the long ones shrink to one width, Open keeps its own, the row fits
	got := fitButtons([]int32{300, 260, 70}, 344, 8, 56)
	if got[2] != 70 || got[0] != got[1] || sum(got, 8) > 344 {
		t.Fatalf("long: %v (sum %d)", got, sum(got, 8))
	}
	// far too tight: equal shares, still within avail
	got = fitButtons([]int32{300, 300, 300}, 120, 8, 56)
	if sum(got, 8) > 120 || got[0] != got[2] {
		t.Fatalf("tight: %v", got)
	}
	if len(fitButtons(nil, 100, 8, 56)) != 0 {
		t.Fatal("empty")
	}
}

func TestFitLabel(t *testing.T) {
	measure := func(s string) int32 { return int32(utf8.RuneCountInString(s)) * 7 }
	if got := fitLabel("Yes", 100, measure); got != "Yes" {
		t.Fatalf("fits: %q", got)
	}
	got := fitLabel("Use the staging database instead", 100, measure)
	if measure(got) > 100 || got[len(got)-len("…"):] != "…" {
		t.Fatalf("cut: %q", got)
	}
	if got := fitLabel("Anything", 3, measure); got != "" {
		t.Fatalf("none: %q", got)
	}
}

func TestIslandWidthPx(t *testing.T) {
	for _, name := range IslandWidths {
		if islandWidthPx(name) < 420 {
			t.Fatal(name)
		}
	}
	if islandWidthPx("") != 420 || islandWidthPx("wider") <= islandWidthPx("wide") {
		t.Fatal("widths")
	}
}
