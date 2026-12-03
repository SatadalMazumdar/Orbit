// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The battery ring in the taskbar (docs/SYNC.md 2e, island.batteryRingAt "taskbar"): rendering, the .ico, the
// tooltip and when the icon is redrawn. ORBIT_TRAY_PREVIEW=<dir> also writes PNG previews of every size and tone.

var trayCases = map[string][]IslandBattery{
	"one-full":      {{Name: "Pixel 8", Level: 100}},
	"one-half":      {{Name: "Pixel 8", Level: 50}},
	"one-low":       {{Name: "Pixel 8", Level: 25}},
	"one-critical":  {{Name: "Pixel 8", Level: 8}},
	"one-charging":  {{Name: "Pixel 8", Level: 40, Charging: true}},
	"two":           {{Name: "Pixel 8", Level: 64}, {Name: "This PC", Level: 81, Charging: true}},
	"three":         {{Name: "Pixel 8", Level: 64}, {Name: "This PC", Level: 81, Charging: true}, {Name: "Buds", Level: 22}},
	"four":          {{Name: "Pixel 8", Level: 64}, {Name: "Pixel 6", Level: 12}, {Name: "This PC", Level: 81, Charging: true}, {Name: "Buds", Level: 40}},
	"four-all-dead": {{Name: "A", Level: 0}, {Name: "B", Level: 1}, {Name: "C", Level: 2}, {Name: "D", Level: 3}},
}

func TestTrayRingGeometry(t *testing.T) {
	for n := 1; n <= batteryRingMax; n++ {
		for _, size := range trayRingSizes {
			R := float64(size)/2 - float64(size)/32
			dot, radii, wd := trayRadii(n, R)
			if len(radii) != n || wd < float64(size)/16 { // at least a pixel at 16 px
				t.Fatalf("n %d size %d: %v wd %v", n, size, radii, wd)
			}
			if radii[0]+wd/2 > R+1e-9 {
				t.Fatalf("n %d size %d: the outer ring leaves the icon", n, size)
			}
			if inner := radii[n-1] - wd/2; inner <= dot+float64(size)/32 {
				t.Fatalf("n %d size %d: the innermost ring touches the dot (%v, dot %v)", n, size, inner, dot)
			}
			for i := 1; i < n; i++ {
				if radii[i-1]-radii[i] <= wd {
					t.Fatalf("n %d size %d: rings overlap %v (wd %v)", n, size, radii, wd)
				}
			}
		}
	}
}

func TestTrayRingImage(t *testing.T) {
	list := []IslandBattery{{Level: 50}}
	for _, light := range []bool{false, true} {
		im := TrayRingImage(list, 32, light)
		pal := trayPalette(light)
		at := func(x, y int) color.NRGBA { return im.NRGBAAt(x, y) }
		if c := at(0, 0); c.A != 0 {
			t.Fatalf("corner not transparent: %v", c)
		}
		if c := at(16, 16); c != pal.fg { // the Orbit dot
			t.Fatalf("light %v: dot %v, want %v", light, c, pal.fg)
		}
		// the arc runs clockwise from 12 o'clock: the right half is drawn, the left half only the track
		R := 16 - 1.0
		_, radii, _ := trayRadii(1, R)
		y := 16
		right, left := at(16+int(radii[0]), y), at(16-int(radii[0])-1, y)
		if right.A != 255 || right.R != pal.fg.R {
			t.Fatalf("light %v: arc at 3 o'clock %v", light, right)
		}
		if left.A == 0 || left.A > 120 {
			t.Fatalf("light %v: the track at 9 o'clock should be faint: %v", light, left)
		}
	}
	// tones: the arc at 3 o'clock takes the battery's colour
	pal := trayPalette(false)
	for b, want := range map[IslandBattery]color.NRGBA{{Level: 60, Charging: true}: pal.ok, {Level: 28}: pal.low, {Level: 10}: pal.bad, {Level: 90}: pal.fg} {
		im := TrayRingImage([]IslandBattery{b}, 32, false)
		_, radii, _ := trayRadii(1, 15)
		if b.Level < 26 { // a short arc: look just right of 12 o'clock instead
			if c := im.NRGBAAt(17, 16-int(radii[0])-1); c.R != want.R || c.G != want.G {
				t.Errorf("%+v: %v, want %v", b, c, want)
			}
			continue
		}
		if c := im.NRGBAAt(16+int(radii[0]), 16); c.R != want.R || c.G != want.G {
			t.Errorf("%+v: %v, want %v", b, c, want)
		}
	}
}

func TestTrayRingICO(t *testing.T) {
	ico := TrayRingICO(trayCases["four"], false)
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[0:]) != 0 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		t.Fatal("not an icon header")
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	if n != len(trayRingSizes) {
		t.Fatalf("%d images, want %d", n, len(trayRingSizes))
	}
	end := 6 + 16*n
	for i := range n {
		e := ico[6+16*i:]
		w, h := int(e[0]), int(e[1])
		planes, bpp := binary.LittleEndian.Uint16(e[4:]), binary.LittleEndian.Uint16(e[6:])
		size, off := int(binary.LittleEndian.Uint32(e[8:])), int(binary.LittleEndian.Uint32(e[12:]))
		if w != trayRingSizes[i] || h != w || planes != 1 || bpp != 32 {
			t.Fatalf("entry %d: %dx%d planes %d bpp %d", i, w, h, planes, bpp)
		}
		if off != end || off+size > len(ico) {
			t.Fatalf("entry %d: at %d+%d, want %d (len %d)", i, off, size, end, len(ico))
		}
		end += size
		im, err := png.Decode(bytes.NewReader(ico[off : off+size]))
		if err != nil || im.Bounds().Dx() != w || im.Bounds().Dy() != h {
			t.Fatalf("entry %d: %v %v", i, err, im.Bounds())
		}
	}
	if end != len(ico) {
		t.Fatalf("%d trailing bytes", len(ico)-end)
	}
	if !bytes.Equal(ico, TrayRingICO(trayCases["four"], false)) {
		t.Fatal("not deterministic: the tray would see a new icon every time")
	}
}

func TestTrayRingTip(t *testing.T) {
	if trayRingTip(nil) != "" {
		t.Fatal("no batteries: no line")
	}
	list := []IslandBattery{{Name: "Phone", Level: 64}, {Name: "Buds", Level: 40}, {Name: "This PC", Level: 81, Charging: true}}
	if s := trayRingTip(list); s != "Phone 64% · Buds 40% · This PC 81% charging" {
		t.Fatalf("tip %q", s)
	}
	long := strings.Repeat("Ω", 40)
	list = []IslandBattery{{Name: long, Level: 100, Charging: true}, {Name: long, Level: 100, Charging: true}, {Name: long, Level: 100, Charging: true}, {Name: long, Level: 100, Charging: true}}
	s := trayRingTip(list)
	if utf16Len(s) > trayTipMax || !strings.Contains(s, "100% charging") {
		t.Fatalf("tip doesn't fit: %d %q", utf16Len(s), s)
	}
	if s := batterySummaryN(list[:2], 0); s != "100% charging · 100% charging" {
		t.Fatalf("no names: %q", s)
	}
}

var l1 = []IslandBattery{{Level: 50}}

func TestSetTrayBatteries(t *testing.T) {
	type call struct {
		ico []byte
		tip string
	}
	var calls []call
	OnTrayRing = func(ico []byte, tip string) { calls = append(calls, call{ico, tip}) }
	defer func() { OnTrayRing = nil; trayRing.sent = false }()
	trayRing.sent = false

	SetTrayBatteries([]IslandBattery{{Name: "Phone", Level: 64}}, false) // elsewhere: the normal icon, once
	SetTrayBatteries([]IslandBattery{{Name: "Phone", Level: 64}}, false)
	if len(calls) != 1 || calls[0].ico != nil || calls[0].tip != "" {
		t.Fatalf("off: %d calls %+v", len(calls), calls)
	}
	SetTrayBatteries([]IslandBattery{{Name: "Phone", Level: 64}}, true)
	if len(calls) != 2 || calls[1].ico == nil || calls[1].tip != "Phone 64%" {
		t.Fatalf("on: %+v", calls[len(calls)-1])
	}
	first := calls[1].ico
	SetTrayBatteries([]IslandBattery{{Name: "Phone", Level: 64}}, true) // the same: nothing
	if len(calls) != 2 {
		t.Fatal("redrawn without a change")
	}
	SetTrayBatteries([]IslandBattery{{Name: "Phone", Level: 63}}, true) // the same arc step: the tooltip only
	if len(calls) != 3 || &calls[2].ico[0] != &first[0] || calls[2].tip != "Phone 63%" {
		t.Fatal("a 1 % change redrew the icon, or didn't update the tooltip")
	}
	SetTrayBatteries([]IslandBattery{{Name: "Phone", Level: 30}}, true) // a new step and amber: drawn again
	if len(calls) != 4 || bytes.Equal(calls[3].ico, first) {
		t.Fatal("a new level wasn't drawn")
	}
	SetTrayBatteries(nil, true) // no batteries: the normal icon
	if len(calls) != 5 || calls[4].ico != nil || calls[4].tip != "" {
		t.Fatal("no batteries kept the ring")
	}
	if l, _ := currentTrayRing(); l != nil {
		t.Fatal("no batteries: the window keeps a ring")
	}
	SetTrayBatteries([]IslandBattery{{Name: "Phone", Level: 64}}, true)
	if l, light := currentTrayRing(); len(l) != 1 || light {
		t.Fatalf("the window's ring: %+v", l)
	}
	if px := trayRingARGB(l1, 32, false); px[16*32+16] != 0xFFF4F4F5 || px[0] != 0 { // the dot; a clear corner
		t.Fatalf("ARGB: %08x %08x", px[16*32+16], px[0])
	}
	if trayLevel(63) != 65 || trayLevel(62) != 60 || trayLevel(-4) != 0 || trayLevel(101) != 100 {
		t.Fatal("trayLevel")
	}
}

// TestTrayRingPreview writes previews for eyes: each case at every size on a dark and a light taskbar, natively
// and as the shell shows the SM_CXICON image (halved), plus an 8× sheet.
func TestTrayRingPreview(t *testing.T) {
	dir := os.Getenv("ORBIT_TRAY_PREVIEW")
	if dir == "" {
		t.Skip("ORBIT_TRAY_PREVIEW not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"one-full", "one-half", "one-low", "one-critical", "one-charging", "two", "three", "four", "four-all-dead"}
	const zoom = 6
	sheetSizes := []int{16, 20, 24, 32}
	cols := len(sheetSizes) * 2
	for _, light := range []bool{false, true} {
		bg := color.NRGBA{0x20, 0x20, 0x20, 255}
		theme := "dark"
		if light {
			bg, theme = color.NRGBA{0xEE, 0xEE, 0xEE, 255}, "light"
		}
		sheet := image.NewNRGBA(image.Rect(0, 0, cols*(zoom*32+8)+8, len(names)*(zoom*32+8)+8))
		draw.Draw(sheet, sheet.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
		for row, name := range names {
			list := trayCases[name]
			for _, s := range trayRingSizes {
				write(t, filepath.Join(dir, fmt.Sprintf("%s-%s-%d.png", theme, name, s)), TrayRingImage(list, s, light))
			}
			for k, s := range sheetSizes {
				native := TrayRingImage(list, s, light)
				shown := halve(TrayRingImage(list, 2*s, light)) // what the tray shows from the SM_CXICON image
				write(t, filepath.Join(dir, fmt.Sprintf("%s-%s-%d-shown.png", theme, name, s)), shown)
				for j, im := range []*image.NRGBA{native, shown} {
					x0, y0 := 8+(2*k+j)*(zoom*32+8), 8+row*(zoom*32+8)
					for y := range s * zoom {
						for x := range s * zoom {
							c := im.NRGBAAt(x/zoom, y/zoom)
							o := sheet.NRGBAAt(x0+x, y0+y)
							a := float64(c.A) / 255
							sheet.SetNRGBA(x0+x, y0+y, color.NRGBA{blend(o.R, c.R, a), blend(o.G, c.G, a), blend(o.B, c.B, a), 255})
						}
					}
				}
			}
		}
		write(t, filepath.Join(dir, "sheet-"+theme+".png"), sheet)
		// the real size on a taskbar strip: every case side by side at 16, 20, 24, 32 (shown), 1×
		strip := image.NewNRGBA(image.Rect(0, 0, len(names)*40+8, len(sheetSizes)*40+8))
		draw.Draw(strip, strip.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
		for k, s := range sheetSizes {
			for i, name := range names {
				im := halve(TrayRingImage(trayCases[name], 2*s, light))
				draw.Draw(strip, image.Rect(8+i*40, 8+k*40, 8+i*40+s, 8+k*40+s), im, image.Point{}, draw.Over)
			}
		}
		write(t, filepath.Join(dir, "strip-"+theme+".png"), strip)
		big := image.NewNRGBA(image.Rect(0, 0, strip.Bounds().Dx()*4, strip.Bounds().Dy()*4))
		for y := range big.Bounds().Dy() {
			for x := range big.Bounds().Dx() {
				big.SetNRGBA(x, y, strip.NRGBAAt(x/4, y/4))
			}
		}
		write(t, filepath.Join(dir, "strip-"+theme+"-4x.png"), big)
	}
}

func blend(o, c uint8, a float64) uint8 { return uint8(float64(o)*(1-a) + float64(c)*a + 0.5) }

// halve is a 2:1 box downsample (premultiplied), roughly what the shell does with a too-big tray icon.
func halve(im *image.NRGBA) *image.NRGBA {
	n := im.Bounds().Dx() / 2
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			var r, g, b, a float64
			for _, p := range [][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
				c := im.NRGBAAt(2*x+p[0], 2*y+p[1])
				ca := float64(c.A) / 255
				r, g, b, a = r+float64(c.R)*ca, g+float64(c.G)*ca, b+float64(c.B)*ca, a+ca
			}
			if a > 0 {
				out.SetNRGBA(x, y, color.NRGBA{uint8(r/a + 0.5), uint8(g/a + 0.5), uint8(b/a + 0.5), uint8(a/4*255 + 0.5)})
			}
		}
	}
	return out
}

func write(t *testing.T, path string, im image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, im); err != nil {
		t.Fatal(err)
	}
}
