// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

// TestDropPreview renders the drop panel's states to PNGs (ORBIT_DROP_PREVIEW=<dir>), for a look on a real Windows.
func TestDropPreview(t *testing.T) {
	dir := os.Getenv("ORBIT_DROP_PREVIEW")
	if dir == "" {
		t.Skip("ORBIT_DROP_PREVIEW not set")
	}
	devs := []IslandDevice{{ID: "a", Name: "Alex's A54", Kind: "phone", Online: true}, {ID: "b", Name: "Z", Kind: "laptop", Online: true},
		{ID: "c", Name: "Pixel", Kind: "phone"}}
	for _, dark := range []bool{true, false} {
		for name, st := range map[string]func(){
			"idle":  func() { dd.hover, dd.sent, dd.grow = -1, -1, []float64{0, 0, 0} },
			"hover": func() { dd.hover, dd.sent, dd.grow = 0, -1, []float64{1, 0, 0} },
			"off":   func() { dd.hover, dd.sent, dd.grow = 2, -1, []float64{0, 0, 1} },
			"hover2": func() {
				dd.hover, dd.sent, dd.grow, dd.glowAt = 1, -1, []float64{0, 1, 0}, time.Now().Add(-1100*time.Millisecond)
			},
			"sent": func() { dd.hover, dd.sent, dd.sentTo, dd.grow = 0, 0, "Alex's A54", []float64{1, 0, 0} },
		} {
			dd.devs, dd.dpi, dd.dark, dd.mode, dd.alpha, dd.files, dd.first, dd.sentTo = devs, 144, dark, dropOpen, 1, 2, "Quarterly report.pdf", ""
			dd.glowAt = time.Now()
			st()
			w, h, slots := dropLayout(len(devs), islandWidthPx(currentIslandPrefs().Width))
			dd.slots, dd.w, dd.h = slots, pxAt(w, 144), pxAt(h, 144)
			dropPaint()
			c := &dd.out
			px := unsafe.Slice((*uint32)(c.bits), int(c.bw)*int(c.bh))
			img := image.NewRGBA(image.Rect(0, 0, int(c.bw), int(c.bh)))
			bg := map[bool]uint8{true: 40, false: 225}[dark]
			for i, p := range px {
				a := float64(p>>24) / 255
				mixc := func(v uint32) uint8 { return uint8(float64(v&0xFF) + float64(bg)*(1-a)) } // premultiplied
				img.Set(i%int(c.bw), i/int(c.bw), color.RGBA{mixc(p >> 16), mixc(p >> 8), mixc(p), 255})
			}
			f, _ := os.Create(filepath.Join(dir, map[bool]string{true: "dark-", false: "light-"}[dark]+name+".png"))
			png.Encode(f, img)
			f.Close()
		}
	}
}
