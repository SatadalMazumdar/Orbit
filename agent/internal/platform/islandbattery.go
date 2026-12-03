// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The battery ring (island.batteryRing, docs/SYNC.md 2e): one ring on the island's right with an arc per device
// that reports a battery — phones, this PC when it is a laptop, other PCs, accessories (earbuds, a watch) — outer
// to inner (with island.batteryRingAt "taskbar" in Orbit's tray icon instead: trayring.go). Each arc is the level,
// coloured by it (low amber, very low red, charging green); the open island names them while the mouse is on the ring. The agent builds the list from the devices it knows (server/island_idle.go)
// and hands it over with SetIslandBatteries every few seconds. Windows draws it; the Mac ignores it for now.

// IslandBattery is one device's battery on the ring.
type IslandBattery struct {
	ID       string
	Name     string // "Pixel 8", "This PC", "Buds Pro"
	Kind     string // phone | pc | accessory
	Level    int    // 0..100
	Charging bool
}

// batteryRingMax is how many devices the ring shows (the rest are left out; the order is the agent's).
const batteryRingMax = 4

var islandBatteries struct {
	sync.Mutex
	list []IslandBattery
}

// SetIslandBatteries gives the islands the devices' batteries, outer ring first. Cheap when nothing changed.
func SetIslandBatteries(list []IslandBattery) {
	list = ringBatteries(list)
	islandBatteries.Lock()
	same := slices.Equal(islandBatteries.list, list)
	islandBatteries.list = list
	islandBatteries.Unlock()
	if !same {
		islandPrefsChanged()
	}
}

// ringBatteries is what the ring keeps of list: the first batteryRingMax, levels within 0..100 (a copy).
func ringBatteries(list []IslandBattery) []IslandBattery {
	list = slices.Clone(list[:min(len(list), batteryRingMax)])
	for i := range list {
		list[i].Level = min(max(list[i].Level, 0), 100)
	}
	return list
}

// currentIslandBatteries are the rings to draw.
func currentIslandBatteries() []IslandBattery {
	islandBatteries.Lock()
	defer islandBatteries.Unlock()
	return slices.Clone(islandBatteries.list)
}

// Battery levels that colour an arc.
const (
	batteryLow      = 30 // amber at or below
	batteryCritical = 15 // red at or below
)

// batteryTone is how an arc is coloured: 0 normal, 1 charging, 2 low, 3 critical (charging wins).
func batteryTone(b IslandBattery) int {
	switch {
	case b.Charging:
		return 1
	case b.Level <= batteryCritical:
		return 3
	case b.Level <= batteryLow:
		return 2
	}
	return 0
}

// batteryRadii are the rings' centre-line radii and stroke width for n rings in a ring of outer radius R (device
// px): outer first, a gap between two, at least 1 px wide, the innermost still clear of the centre.
func batteryRadii(n int, R float64) (radii []float64, wd float64) {
	if n <= 0 {
		return nil, 0
	}
	gap := max(R*0.08, 0.75)
	wd = (R*0.85 - gap*float64(n-1)) / float64(n) // the rings take the outer 85%: the centre stays open
	wd = min(max(wd, 1), R*0.3)
	for i := range n {
		radii = append(radii, R-wd/2-float64(i)*(wd+gap))
	}
	return radii, wd
}

// batteryArc is the arc's sweep for a level (radians, clockwise from 12 o'clock): a sliver at least, so a dead
// battery still shows its ring.
func batteryArc(level int) float64 {
	return max(float64(min(max(level, 0), 100))/100*2*math.Pi, 0.12)
}

// batterySummary names the batteries for the open island: "Pixel 8 82% · This PC 54% charging · Buds 20%".
func batterySummary(list []IslandBattery) string { return batterySummaryN(list, 16) }

// batterySummaryN is batterySummary with names cut to nameMax runes; 0 leaves the names out ("82% · 54% charging").
func batterySummaryN(list []IslandBattery, nameMax int) string {
	parts := make([]string, 0, len(list))
	for _, b := range list {
		s := strconv.Itoa(b.Level) + "%"
		if nameMax > 0 {
			name := CleanDisplay(b.Name, nameMax)
			if name == "" {
				name = "Device"
			}
			s = name + " " + s
		}
		if b.Charging {
			s += " charging"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " · ")
}

// batteryLowest is the lowest battery that isn't charging ("" when none is low): the bar's hint.
func batteryLowest(list []IslandBattery) (IslandBattery, bool) {
	var out IslandBattery
	ok := false
	for _, b := range list {
		if !b.Charging && b.Level <= batteryLow && (!ok || b.Level < out.Level) {
			out, ok = b, true
		}
	}
	return out, ok
}
