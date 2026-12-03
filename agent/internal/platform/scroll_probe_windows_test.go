// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"
)

// TestScrollProbe feeds the encoder a full-screen scroll of text-like blocks (the worst case for a slow path) and
// reports frame sizes against the per-frame budget: ORBIT_PROBE=1 video.test.exe -test.run ScrollProbe -test.v
func TestScrollProbe(t *testing.T) {
	if os.Getenv("ORBIT_PROBE") != "1" {
		t.Skip("set ORBIT_PROBE=1 to probe this machine")
	}
	const w, h, fps = 1920, 1080, 60
	page := make([]byte, w*h*3) // a tall page of random "text" (luma only matters)
	r := rand.New(rand.NewPCG(1, 2))
	for y := 0; y < h*3; y += 18 {
		for x := 0; x < w; x += 9 {
			if r.IntN(3) > 0 {
				for dy := 2; dy < 14; dy++ {
					for dx := 1; dx < 7; dx++ {
						if yy := y + dy; yy < h*3 {
							page[yy*w+x+dx] = 230
						}
					}
				}
			}
		}
	}
	for _, sw := range []bool{false, true} {
		for _, kbps := range []int{1500, 3000, 8000} {
			enc, err := OpenH264(EncoderOptions{W: w, H: h, FPS: fps, Kbps: kbps, Software: sw})
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			nv := make([]byte, w*h*3/2)
			for i := w * h; i < len(nv); i++ {
				nv[i] = 128
			}
			var sizes []int
			for f := range 120 {
				off := (f * 24) % (h * 2) // 24 px per frame: a brisk scroll
				for y := range h {
					src := page[(y+off)*w : (y+off+1)*w]
					for x, v := range src {
						nv[y*w+x] = byte(16 + int(v)*219/255)
					}
				}
				au, err := enc.Encode(nv, time.Duration(f)*time.Second/fps, f == 0)
				if err != nil {
					t.Fatalf("encode: %v", err)
				}
				sizes = append(sizes, len(au))
			}
			name := enc.Info().Name
			if m, ok := enc.(*mfEncoder); ok && kbps == 1500 {
				t.Logf("%s settings: %v", name, m.notes)
			}
			enc.Close()
			budget := kbps * 1000 / 8 / fps
			key := sizes[0]
			rest := slices.Clone(sizes[1:])
			slices.Sort(rest)
			total := 0
			for _, s := range sizes {
				total += s
			}
			t.Logf("%-28s %5d kbps: key %6d B, p50 %6d B, p95 %6d B, max %6d B (budget %d B/frame), avg %d kbps",
				name, kbps, key, rest[len(rest)/2], rest[len(rest)*95/100], rest[len(rest)-1], budget, total*8*fps/len(sizes)/1000)
		}
	}
}
