// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
)

// The battery ring in the taskbar (island.batteryRingAt "taskbar", docs/SYNC.md 2e): Orbit's notification-area icon
// becomes the island's battery ring — the same arcs, tones and order — around a small Orbit dot, and its tooltip
// names the levels. No batteries (or the ring elsewhere): the normal Orbit icon. The agent hands the list over with
// SetTrayBatteries from the island's loop; the icon is drawn here in pure Go (anti-aliased, every DPI's size packed
// into one .ico) and only when what it shows changes. Windows shows it (tray.SetRing); elsewhere OnTrayRing stays nil.

// OnTrayRing receives the tray icon (.ico bytes; nil = the normal Orbit icon) and the battery tooltip line ("" =
// none). The app sets it (cmd/orbit: tray.SetRing). It is called only when one of them changed.
var OnTrayRing func(ico []byte, tip string)

// trayRingSizes are the .ico's images (px). The tray shows SM_CXSMICON (16 / 20 / 24 / 32 at 100–200 %), but the
// tray library loads an icon file at SM_CXICON (LoadImage with LR_DEFAULTSIZE: 32 / 40 / 48 / 64) and the shell
// halves it, so both sets are drawn natively: whichever Windows picks matches one exactly.
var trayRingSizes = []int{16, 20, 24, 32, 40, 48, 64}

// trayLevelStep quantises a level for the icon (percent): the arcs move in 5 % steps, so a battery draining by
// one percent doesn't redraw the icon (the tooltip still says the exact level).
const trayLevelStep = 5

// trayTipMax is the tooltip's length limit (NOTIFYICONDATA.szTip: 128 UTF-16 units with the terminator).
const trayTipMax = 127

var trayRing struct {
	sync.Mutex
	sent     bool
	key, tip string
	ico      []byte
	list     []IslandBattery // what the icon shows (nil = Orbit's own icon): the dashboard window's icon follows it
	light    bool
}

// currentTrayRing is the ring the tray icon shows now (nil: none).
func currentTrayRing() ([]IslandBattery, bool) {
	trayRing.Lock()
	defer trayRing.Unlock()
	return trayRing.list, trayRing.light
}

// SetTrayBatteries puts the battery ring into the tray icon (on) or gives the icon back (off, or no batteries).
// Cheap when nothing changed: the icon is drawn again only when its arcs, tones or the taskbar's theme change.
func SetTrayBatteries(list []IslandBattery, on bool) {
	f := OnTrayRing
	if f == nil {
		return
	}
	if !on {
		list = nil
	}
	list = ringBatteries(list)
	light := len(list) > 0 && trayLight()
	key, tip := trayRingKey(list, light), trayRingTip(list)
	trayRing.Lock()
	if trayRing.sent && key == trayRing.key && tip == trayRing.tip {
		trayRing.Unlock()
		return
	}
	redrawn := !trayRing.sent || key != trayRing.key
	if redrawn {
		trayRing.ico = nil
		if len(list) > 0 {
			trayRing.ico = TrayRingICO(list, light)
		}
		trayRing.key, trayRing.list, trayRing.light = key, list, light
	}
	trayRing.sent, trayRing.tip = true, tip
	ico := trayRing.ico
	trayRing.Unlock()
	f(ico, tip)
	if redrawn {
		windowRingChanged() // the dashboard window's taskbar button shows the same ring
	}
}

// trayLevel is a level as the icon draws it: to the nearest trayLevelStep.
func trayLevel(level int) int {
	level = min(max(level, 0), 100)
	return (level + trayLevelStep/2) / trayLevelStep * trayLevelStep
}

// trayRingKey is everything the icon shows: the taskbar's theme and each arc's quantised level and tone.
func trayRingKey(list []IslandBattery, light bool) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	if light {
		b.WriteString("L")
	} else {
		b.WriteString("D")
	}
	for _, x := range list {
		b.WriteString(" " + strconv.Itoa(trayLevel(x.Level)) + ":" + strconv.Itoa(batteryTone(x)))
	}
	return b.String()
}

// trayRingTip is the tooltip's battery line: batterySummary, the names shortened (then left out) until it fits.
func trayRingTip(list []IslandBattery) string {
	if len(list) == 0 {
		return ""
	}
	var s string
	for _, n := range []int{16, 12, 8, 0} {
		if s = batterySummaryN(list, n); utf16Len(s) <= trayTipMax {
			return s
		}
	}
	return s // four levels without names always fit
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// trayColors are the icon's colours on a dark or light taskbar: the dot and a normal arc (the taskbar's text
// colour), charging green, low amber, very low red — the island's tones — and the track's opacity.
type trayColors struct {
	fg, ok, low, bad color.NRGBA
	track            float64
}

func trayPalette(light bool) trayColors {
	rgb := func(v uint32) color.NRGBA { return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255} }
	if light {
		return trayColors{fg: rgb(0x1F1F23), ok: rgb(0x16A34A), low: rgb(0xD97706), bad: rgb(0xDC2626), track: 0.2}
	}
	return trayColors{fg: rgb(0xF4F4F5), ok: rgb(0x22C55E), low: rgb(0xF59E0B), bad: rgb(0xEF4444), track: 0.28}
}

func (p trayColors) tone(b IslandBattery) color.NRGBA {
	switch batteryTone(b) {
	case 1:
		return p.ok
	case 2:
		return p.low
	case 3:
		return p.bad
	}
	return p.fg
}

// trayRadii are the tray ring's geometry for n rings in an icon of radius R (px): the Orbit dot's radius, then the
// rings' centre-line radii (outer first) and stroke width. Bolder than the island's (batteryRadii): it must read at
// 16 px, so the gaps are tighter and the dot shrinks as rings are added.
func trayRadii(n int, R float64) (dot float64, radii []float64, wd float64) {
	if n <= 0 {
		return R * 0.3, nil, 0
	}
	dot = R * (0.24 - 0.03*float64(n-1))      // 0.24R alone, 0.15R with four rings
	inner := dot + R*(0.16-0.02*float64(n-1)) // the clear space around the dot
	gap := R * 0.07
	wd = (R - inner - gap*float64(n-1)) / float64(n)
	wd = min(wd, R*0.3)
	for i := range n {
		radii = append(radii, R-wd/2-float64(i)*(wd+gap))
	}
	return dot, radii, wd
}

// TrayRingImage draws the ring at size × size px on a transparent background.
func TrayRingImage(list []IslandBattery, size int, light bool) *image.NRGBA {
	c := newFcanvas(size)
	pal := trayPalette(light)
	pad := float64(size) / 32 // half a pixel at 16 px: the anti-aliased edge stays inside
	R := float64(size)/2 - pad
	cx, cy := float64(size)/2, float64(size)/2
	dot, radii, wd := trayRadii(len(list), R)
	for i, b := range list {
		c.arc(cx, cy, radii[i], wd, 0, 2*math.Pi, pal.fg, pal.track)
		c.arc(cx, cy, radii[i], wd, 0, batteryArc(trayLevel(b.Level)), pal.tone(b), 1)
	}
	c.disc(cx, cy, dot, pal.fg, 1)
	return c.image()
}

// trayRingARGB is the ring as straight-alpha ARGB pixels (Windows' icon bitmaps).
func trayRingARGB(list []IslandBattery, size int, light bool) []uint32 {
	im := TrayRingImage(list, size, light)
	px := make([]uint32, size*size)
	for i := range px {
		p := im.Pix[i*4 : i*4+4]
		px[i] = uint32(p[3])<<24 | uint32(p[0])<<16 | uint32(p[1])<<8 | uint32(p[2])
	}
	return px
}

// TrayRingICO is the ring as a .ico with an image for every tray size (PNG entries, as Orbit's own icon.ico).
func TrayRingICO(list []IslandBattery, light bool) []byte {
	imgs := make([]*image.NRGBA, 0, len(trayRingSizes))
	for _, s := range trayRingSizes {
		imgs = append(imgs, TrayRingImage(list, s, light))
	}
	return encodeICO(imgs)
}

// encodeICO packs square images into a .ico (ICONDIR, an ICONDIRENTRY each, then each image as PNG; Windows Vista
// and later read PNG entries of any size).
func encodeICO(imgs []*image.NRGBA) []byte {
	pngs := make([][]byte, len(imgs))
	for i, im := range imgs {
		var b bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, im); err != nil {
			return nil
		}
		pngs[i] = b.Bytes()
	}
	var out bytes.Buffer
	le := func(v any) { binary.Write(&out, binary.LittleEndian, v) }
	le(uint16(0))         // reserved
	le(uint16(1))         // type: icon
	le(uint16(len(imgs))) // count
	off := 6 + 16*len(imgs)
	for i, im := range imgs {
		w, h := im.Bounds().Dx(), im.Bounds().Dy()
		dim := func(v int) uint8 {
			if v >= 256 {
				return 0 // 0 means 256
			}
			return uint8(v)
		}
		out.Write([]byte{dim(w), dim(h), 0, 0}) // width, height, palette colours, reserved
		le(uint16(1))                           // planes
		le(uint16(32))                          // bits per pixel
		le(uint32(len(pngs[i])))
		le(uint32(off))
		off += len(pngs[i])
	}
	for _, p := range pngs {
		out.Write(p)
	}
	return out.Bytes()
}

// fcanvas is a small premultiplied float canvas: shapes blend "over" with analytic (distance-based) anti-aliasing.
type fcanvas struct {
	n  int
	px []float64 // r, g, b, a premultiplied, row by row
}

func newFcanvas(n int) *fcanvas { return &fcanvas{n: n, px: make([]float64, n*n*4)} }

// cover blends col at opacity op where d (the signed distance to the shape's edge at the pixel's centre, negative
// inside) says the pixel is covered.
func (c *fcanvas) cover(x, y int, d float64, col color.NRGBA, op float64) {
	a := min(max(0.5-d, 0), 1) * op * float64(col.A) / 255
	if a <= 0 {
		return
	}
	i := (y*c.n + x) * 4
	for k, v := range []uint8{col.R, col.G, col.B} {
		c.px[i+k] = float64(v)/255*a + c.px[i+k]*(1-a)
	}
	c.px[i+3] = a + c.px[i+3]*(1-a)
}

// arc is a stroke of width wd on the circle of radius rad around (cx, cy) with round caps, from a0 over span
// (radians, clockwise from 12 o'clock); a full ring when span ≥ 2π. Like the island's fillArc.
func (c *fcanvas) arc(cx, cy, rad, wd, a0, span float64, col color.NRGBA, op float64) {
	full := span >= 2*math.Pi
	hw := wd / 2
	p0x, p0y := cx+rad*math.Sin(a0), cy-rad*math.Cos(a0)
	p1x, p1y := cx+rad*math.Sin(a0+span), cy-rad*math.Cos(a0+span)
	for y := range c.n {
		for x := range c.n {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			dx, dy := fx-cx, fy-cy
			var d float64
			if ang := math.Mod(math.Atan2(dx, -dy)-a0+4*math.Pi, 2*math.Pi); full || ang <= span {
				d = math.Abs(math.Hypot(dx, dy)-rad) - hw
			} else { // past an end: the round cap
				d = min(math.Hypot(fx-p0x, fy-p0y), math.Hypot(fx-p1x, fy-p1y)) - hw
			}
			c.cover(x, y, d, col, op)
		}
	}
}

func (c *fcanvas) disc(cx, cy, r float64, col color.NRGBA, op float64) {
	for y := range c.n {
		for x := range c.n {
			c.cover(x, y, math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)-r, col, op)
		}
	}
}

// image is the canvas as straight-alpha 8-bit RGBA.
func (c *fcanvas) image() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, c.n, c.n))
	for i := 0; i < c.n*c.n; i++ {
		a := c.px[i*4+3]
		if a <= 0 {
			continue
		}
		for k := range 3 {
			im.Pix[i*4+k] = uint8(math.Round(min(c.px[i*4+k]/a, 1) * 255))
		}
		im.Pix[i*4+3] = uint8(math.Round(min(a, 1) * 255))
	}
	return im
}
