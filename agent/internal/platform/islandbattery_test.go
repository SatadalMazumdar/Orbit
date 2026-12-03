// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"math"
	"testing"
)

// The battery ring (docs/SYNC.md 2e) and the island's layouts (island.layout).
func TestIslandLayouts(t *testing.T) {
	if DefaultIslandPrefs.Layout != LayoutMinimal || !DefaultIslandPrefs.Batteries || !DefaultIslandPrefs.FloatSc {
		t.Fatalf("defaults: %+v", DefaultIslandPrefs)
	}
	for in, want := range map[string]string{"": "minimal", "minimal": "minimal", "compact": "compact", "classic": "classic", "huge": "minimal"} {
		if got := islandLayoutOf(in); got != want {
			t.Errorf("islandLayoutOf(%q) = %q, want %q", in, got, want)
		}
	}
	if islandSlimWidthPx("normal") <= islandWidthPx("normal") || islandSlimWidthPx("wider") <= islandSlimWidthPx("wide") {
		t.Fatal("the minimal island is wider than island.width's, and keeps its order")
	}
}

func TestBatteryRing(t *testing.T) {
	got := ringBatteries([]IslandBattery{{Name: "A", Level: 140}, {Name: "B", Level: -3}, {Name: "C"}, {Name: "D"}, {Name: "E"}})
	if len(got) != batteryRingMax || got[0].Level != 100 || got[1].Level != 0 {
		t.Fatalf("clamped and capped: %+v", got)
	}
	for n := 1; n <= batteryRingMax; n++ {
		for _, R := range []float64{8, 9, 15, 23} {
			radii, wd := batteryRadii(n, R)
			if len(radii) != n || wd < 1 || radii[n-1]-wd/2 <= 0 {
				t.Fatalf("n %d R %v: %v %v", n, R, radii, wd)
			}
			if radii[0]+wd/2 > R+1e-9 {
				t.Fatalf("n %d R %v: the outer ring leaves the ring's square", n, R)
			}
			for i := 1; i < n; i++ {
				if radii[i-1]-radii[i] < wd { // rings never overlap
					t.Fatalf("n %d R %v: rings %d, %d overlap: %v (wd %v)", n, R, i-1, i, radii, wd)
				}
			}
		}
	}
	if batteryArc(100) != 2*math.Pi || batteryArc(50) != math.Pi || batteryArc(0) <= 0 {
		t.Fatal("arcs follow the level; a dead battery keeps a sliver")
	}
	tones := map[IslandBattery]int{{Level: 80}: 0, {Level: 10, Charging: true}: 1, {Level: 30}: 2, {Level: 15}: 3, {Level: 31}: 0}
	for b, want := range tones {
		if got := batteryTone(b); got != want {
			t.Errorf("tone %+v = %d, want %d", b, got, want)
		}
	}
	list := []IslandBattery{{Name: "Pixel 8", Level: 82}, {Name: "This PC", Level: 54, Charging: true}, {Name: "Buds", Level: 20}, {Name: "Watch", Level: 12}}
	if s := batterySummary(list); s != "Pixel 8 82% · This PC 54% charging · Buds 20% · Watch 12%" {
		t.Fatalf("summary %q", s)
	}
	if b, ok := batteryLowest(list); !ok || b.Name != "Watch" {
		t.Fatalf("lowest %+v %v", b, ok)
	}
	if _, ok := batteryLowest(list[:2]); ok {
		t.Fatal("nothing low")
	}
}
