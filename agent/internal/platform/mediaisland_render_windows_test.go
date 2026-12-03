// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// TestRenderMediaIslandFrames draws the media island's states and morph frames into PNGs (over a backdrop, at 1×
// and 1.5×) so they can be looked at without a desktop session: ORBIT_RENDER_DIR=<dir> island.test.exe
// -test.run RenderMediaIsland. Skipped otherwise. From WSL: GOOS=windows go test -c -o /mnt/c/…/Temp/island.test.exe
// ./internal/platform/, then from /mnt/c/Users/<you>/AppData/Local/Temp/<dir>: ORBIT_RENDER_DIR='C:\…\<dir>'
// WSLENV=ORBIT_RENDER_DIR/w ../island.test.exe -test.run RenderMediaIsland (the frames 23-… are island cards).
func TestRenderMediaIslandFrames(t *testing.T) {
	dir := os.Getenv("ORBIT_RENDER_DIR")
	if dir == "" {
		t.Skip("ORBIT_RENDER_DIR not set")
	}
	if a, err := strconv.ParseUint(os.Getenv("ORBIT_RENDER_ACCENT"), 16, 32); err == nil { // a Settings → Appearance colour (PROTOCOL 34)
		SetTheme("system", uint32(a), true)
		defer SetTheme("system", 0, false)
	}
	art := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			art.Set(x, y, color.RGBA{uint8(200 - x*2), uint8(60 + y*2), 180, 255})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, art)
	song := &MediaIslandItem{DeviceID: "ph1", Device: "Pixel 8", App: "Spotify", Title: "Midnight City", Artist: "M83",
		Playing: true, PositionMs: 95_000, DurationMs: 243_000, At: time.Now(), CanPrev: true, CanNext: true,
		Art: "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), Start: 1}
	artOf := func(f func(x, y int) color.RGBA) string { // another album art as a data URI
		im := image.NewRGBA(image.Rect(0, 0, 64, 64))
		for y := range 64 {
			for x := range 64 {
				im.Set(x, y, f(x, y))
			}
		}
		var b bytes.Buffer
		png.Encode(&b, im)
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	}
	sunset, grey := *song, *song // a dark navy cover with an orange sun; a black-and-white one
	sunset.Title, sunset.Artist, sunset.Art = "Nightcall", "Kavinsky", artOf(func(x, y int) color.RGBA {
		if (x-32)*(x-32)+(y-40)*(y-40) < 200 {
			return color.RGBA{250, 120, 40, 255}
		}
		return color.RGBA{20, 24, uint8(60 + y), 255}
	})
	grey.Title, grey.Art = "Clair de lune", artOf(func(x, y int) color.RGBA {
		v := uint8(40 + (x+y)*3/2)
		return color.RGBA{v, v, v, 255}
	})
	noArt := &MediaIslandItem{DeviceID: "pc2", Device: "Studio PC", App: "Chrome", Title: "Lo-fi beats to relax to",
		Artist: "Lofi Girl", PositionMs: 30_000, DurationMs: 0, At: time.Now(), CanPrev: false, CanNext: true, Start: 2}
	four := []IslandShortcut{{ID: "lockall", Label: "Lock all", Icon: "lock", Sub: "All PCs"},
		{ID: "scene:night", Label: "Goodnight", Icon: "sleep", Sub: "Laptop, Pixel 8", Hold: true},
		{ID: "find", Label: "Find phone", Icon: "bell", Sub: "Pixel 8"},
		{ID: "screen:pc2", Label: "Open screen", Icon: "monitor", Sub: "Studio PC"}}
	eight := append(append([]IslandShortcut(nil), four...),
		IslandShortcut{ID: "clip", Label: "Send clipboard", Icon: "clipboard", Sub: "Phones"},
		IslandShortcut{ID: "scene:movie", Label: "Movie night", Icon: "film"},
		IslandShortcut{ID: "scene:work", Label: "Work", Icon: "briefcase"},
		IslandShortcut{ID: "act:ph1:mute", Label: "Mute", Icon: "no_such_icon", Sub: "Pixel 8"})
	now := time.Now()
	type frame struct {
		name     string
		item     *MediaIslandItem
		from, to islandPhase
		prog     float64
		hover    int
		scs      []IslandShortcut
		hoverAct string            // hover the target with this act (instead of hover)
		setup    func(*shortcutUI) // shortcut states
		cards    []IslandCard      // docs/SYNC.md 2c
		inside   bool              // the mouse is on the island (a Secret card shows its text)
		mini     *IslandMini       // the timer pill (docs/SYNC.md 2d)
	}
	otp := IslandCard{ID: "otp:1", Kind: "otp", Icon: "key", Title: "Code from HDFC Bank", Text: "481 516", Secret: true,
		Buttons: []IslandButton{{ID: "copy", Label: "Copy", Primary: true}}}
	meeting := IslandCard{ID: "meet:1", Kind: "meeting", Title: "Standup in 5 min", Text: "10:00 – 10:15 · Google Meet",
		Ends:    now.Add(4*time.Minute + 59*time.Second + 500*time.Millisecond),
		Buttons: []IslandButton{{ID: "join", Label: "Join", Primary: true}, {ID: "snooze", Label: "Snooze 2 min"}}}
	timer := IslandCard{ID: "timer:a", Kind: "timer", Title: "Focus 2/4 · Write report", Text: "Pomodoro",
		Ends: now.Add(24*time.Minute + 13*time.Second + 500*time.Millisecond), Accent: "live",
		Buttons: []IslandButton{{ID: "pause", Label: "Pause"}, {ID: "add", Label: "+5 min"}, {ID: "stop", Label: "Stop"}}}
	steps := []string{"Placed", "Preparing", "On the way", "Arriving", "Delivered"}
	order := IslandCard{ID: "delivery:ph1:swiggy", Kind: "delivery", Icon: "package", Title: "Swiggy · On the way",
		Text: "Ramesh picked up your order · 2.1 km away", Progress: 0.62, Steps: steps, Step: 2,
		Ends: now.Add(12*time.Minute + 500*time.Millisecond), Note: "ETA 8:42 PM"}
	orderBar, orderSteps, orderWide := order, order, order
	orderBar.Steps = nil
	orderSteps.Style, orderWide.Style = CardStyleSteps, CardStyleWide
	orderDone := orderWide
	orderDone.Title, orderDone.Text, orderDone.Step, orderDone.Progress = "Swiggy · Delivered", "Enjoy your meal!", 4, 1
	orderDone.Accent, orderDone.Icon, orderDone.Ends, orderDone.Note = "live", "check", time.Time{}, "at 8:41 PM"
	ask := IslandCard{ID: "agent:q1", Kind: "info", Icon: "bot", Title: "Claude asks: deploy to staging?", Text: "orbit-island · 2 options",
		Sticky: true, Accent: "warn", Buttons: []IslandButton{{ID: "yes", Label: "Deploy", Primary: true}, {ID: "no", Label: "Not now"}}}
	alert := IslandCard{ID: "bat:ph1", Kind: "alert", Icon: "battery_low", Title: "Pixel 8 battery low", Text: "12% · not charging",
		Accent: "warn"}
	done := IslandCard{ID: "timer:b", Kind: "alert", Icon: "timer", Title: "Time's up", Text: "Tea", Accent: "bad", Sticky: true,
		Buttons: []IslandButton{{ID: "add", Label: "+5 min"}, {ID: "done", Label: "Done", Primary: true}}}
	frames := []frame{
		{name: "1-bar", from: phaseBar, to: phaseBar, prog: 1, hover: -1},
		{name: "2-bar-playing", item: song, from: phaseBar, to: phaseBar, prog: 1, hover: -1},
		{name: "3-grow-30", item: song, from: phaseBar, to: phaseExpanded, prog: 0.3, hover: -1},
		{name: "4-grow-70", item: song, from: phaseBar, to: phaseExpanded, prog: 0.7, hover: -1},
		{name: "5-card", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1},
		{name: "6-card-hover-close", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: 1},
		{name: "7-nothing", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1},
		{name: "8-compact", item: song, from: phaseCompact, to: phaseCompact, prog: 1, hover: -1},
		{name: "9-settings", item: song, from: phaseSettings, to: phaseSettings, prog: 1, hover: 3, scs: four},
		{name: "10-card-4-shortcuts", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four},
		{name: "11-card-4-hover", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four, hoverAct: "sc:lockall"},
		{name: "12-card-8-overflow", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: eight, hoverAct: "more"},
		{name: "13-nothing-shortcuts", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four, hoverAct: "sc:find"},
		{name: "14-hold-armed", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four, hoverAct: "sc:scene:night",
			setup: func(u *shortcutUI) { u.click(now, four[1]) }},
		{name: "15-ok-flash", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four,
			setup: func(u *shortcutUI) { u.started("lockall"); u.finished(now, "lockall", "") }},
		{name: "16-failed", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four,
			setup: func(u *shortcutUI) { u.started("find"); u.finished(now, "find", "Pixel 8 is offline") }},
		{name: "17-running", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: eight,
			setup: func(u *shortcutUI) { u.started("scene:movie") }},
		{name: "18-grow-shortcuts-70", item: song, from: phaseBar, to: phaseExpanded, prog: 0.7, hover: -1, scs: four},
		{name: "19-paused-noart", item: noArt, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four},
		{name: "20-compact-noart", item: noArt, from: phaseCompact, to: phaseCompact, prog: 1, hover: -1},
		{name: "21-card-sunset", item: &sunset, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four, hoverAct: "sc:screen:pc2"},
		{name: "22-card-grey", item: &grey, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four},
		{name: "23-otp-secret", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, cards: []IslandCard{otp}},
		{name: "24-otp-revealed", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, cards: []IslandCard{otp}, inside: true,
			hoverAct: "cardbtn:copy"},
		{name: "25-meeting-over-song", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four,
			cards: []IslandCard{meeting, timer}},
		{name: "26-timer-alone", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four, cards: []IslandCard{timer},
			hoverAct: "cardbtn:pause"},
		{name: "27-alert", item: &sunset, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, cards: []IslandCard{alert}},
		{name: "28-times-up", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, cards: []IslandCard{done, alert, otp},
			hoverAct: "cardx"},
		{name: "29-grow-meeting-70", item: song, from: phaseBar, to: phaseExpanded, prog: 0.7, hover: -1, cards: []IslandCard{meeting}},
		{name: "30-bar-card-waits", from: phaseBar, to: phaseBar, prog: 1, hover: -1, cards: []IslandCard{timer}},
		{name: "31-order-bar", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, cards: []IslandCard{orderBar}},
		{name: "32-order-steps", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, cards: []IslandCard{orderSteps}},
		{name: "33-order-wide", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, cards: []IslandCard{orderWide}},
		{name: "34-order-wide-song", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, cards: []IslandCard{orderWide}},
		{name: "35-order-delivered", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, cards: []IslandCard{orderDone}},
		{name: "36-pill-timer", from: phaseMini, to: phaseMini, prog: 1, hover: -1,
			mini: &IslandMini{Icon: "timer", Title: "Tea", Ends: now.Add(12*time.Minute + 34*time.Second)}},
		{name: "37-pill-pomodoro", from: phaseMini, to: phaseMini, prog: 1, hover: -1,
			mini: &IslandMini{Icon: "timer", Title: "Focus 1/4", Ends: now.Add(time.Hour + 2*time.Minute), Accent: "live"}},
		{name: "38-pill-paused", from: phaseMini, to: phaseMini, prog: 1, hover: -1, mini: &IslandMini{Icon: "pause", Text: "12:00"}},
		{name: "39-pill-focus", from: phaseMini, to: phaseMini, prog: 1, hover: -1,
			mini: &IslandMini{Icon: "focus", Text: "Focus", Accent: "live"}},
		{name: "40-grow-pill-60", from: phaseBar, to: phaseMini, prog: 0.6, hover: -1,
			mini: &IslandMini{Icon: "timer", Ends: now.Add(4*time.Minute + 59*time.Second)}},
		{name: "41-bar-card-waits", from: phaseBar, to: phaseBar, prog: 1, hover: -1, cards: []IslandCard{meeting}},
		{name: "42-card-battery-hover", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four,
			hoverAct: actBattery},
		{name: "43-ask-over-song", item: song, from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: four,
			cards: []IslandCard{ask}},
		{name: "44-idle-shortcuts", from: phaseExpanded, to: phaseExpanded, prog: 1, hover: -1, scs: eight},
		{name: "45-bar-idle", from: phaseBar, to: phaseBar, prog: 1, hover: -1},
		{name: "46-grow-50", item: song, from: phaseBar, to: phaseExpanded, prog: 0.5, hover: -1, scs: four},
	}
	batts := []IslandBattery{{ID: "ph1", Name: "Pixel 8", Kind: "phone", Level: 82},
		{ID: "self", Name: "This PC", Kind: "pc", Level: 54, Charging: true},
		{ID: "buds", Name: "Buds Pro", Kind: "accessory", Level: 18}}
	layouts := IslandLayouts
	if l := os.Getenv("ORBIT_RENDER_LAYOUT"); l != "" {
		layouts = strings.Split(l, ",")
	}
	only := os.Getenv("ORBIT_RENDER_ONLY") // frames whose name contains it
	for _, layout := range layouts {
		prefs := DefaultIslandPrefs
		prefs.Layout = layout
		for _, dark := range []bool{true, false} {
			for _, dpi := range []uint32{96, 144} {
				for _, f := range frames {
					if only != "" && !strings.Contains(f.name, only) {
						continue
					}
					mw.dpi, mw.dark, mw.anim, mw.fontDPI, mw.prefs = dpi, dark, true, 0, prefs
					mw.batts = batts
					ensureMediaFonts()
					mw.item, mw.hover, mw.busy, mw.err = f.item, f.hover, "", ""
					mediaSetArt("")
					if f.item != nil {
						mediaSetArt(f.item.Art)
					}
					mw.shortcuts, mw.sc = f.scs, shortcutUI{}
					mw.cards, mw.inside, mw.mini = f.cards, f.inside, f.mini
					mw.row, mw.more = islandRow(f.scs, prefs.Shortcuts)
					if f.setup != nil {
						f.setup(&mw.sc)
					}
					fw, fh := mediaSizes(f.from)
					tw, th := mediaSizes(f.to)
					e := f.prog
					if f.from != f.to {
						e = spring(f.prog * 0.38) // the eased position part-way through
					}
					lerp := func(a, b int32) int32 { return a + int32(float64(b-a)*e+0.5) }
					mw.curW, mw.curH = lerp(pxAt(fw, dpi), pxAt(tw, dpi)), lerp(pxAt(fh, dpi), pxAt(th, dpi))
					mw.fromPh, mw.toPh, mw.prog, mw.animating = f.from, f.to, f.prog, f.from != f.to
					mw.alpha = 1
					ensureMediaFonts()
					mediaRender()
					if f.hoverAct != "" {
						for i, tg := range mw.targets {
							if tg.act == f.hoverAct {
								mw.hover = i
							}
						}
						mediaRender()
					}
					o := mediaFinal() // the frame on its shadow (with the floating shortcuts)
					if o.bits == nil {
						t.Fatal("no frame")
					}
					img := backdrop(int(o.bw)+40, int(o.bh)+40, dark)
					px := unsafe.Slice((*uint32)(o.bits), int(o.bw)*int(o.bh))
					for y := range int(o.bh) {
						for x := range int(o.bw) {
							p := px[y*int(o.bw)+x]
							a := p >> 24
							if a == 0 {
								continue
							}
							d := img.RGBAAt(x+20, y+20)
							ch := func(sh uint, under uint8) uint8 { // premultiplied over
								return uint8(min((p>>sh&0xFF)+uint32(under)*(255-a)/255, 255))
							}
							img.SetRGBA(x+20, y+20, color.RGBA{ch(16, d.R), ch(8, d.G), ch(0, d.B), 255})
						}
					}
					theme := map[bool]string{true: "dark", false: "light"}[dark]
					name := filepath.Join(dir, layout+"-"+theme+"-"+map[uint32]string{96: "1x", 144: "15x"}[dpi]+"-"+f.name+".png")
					out, err := os.Create(name)
					if err != nil {
						t.Fatal(err)
					}
					png.Encode(out, img)
					out.Close()
				}
			}
		}
	}
	mw.cards, mw.inside, mw.batts = nil, false, nil
	mw.free()
	mw.out.free()
	mw.sideC.free()
	mw.sideOut.free()
	mw.comp.free()
	mw.final = nil
}

// backdrop is a desktop-like gradient to judge the pill's edges and transparency against.
func backdrop(w, h int, dark bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	c0, c1 := color.RGBA{214, 222, 235, 255}, color.RGBA{170, 190, 215, 255}
	if dark {
		c0, c1 = color.RGBA{30, 41, 59, 255}, color.RGBA{15, 23, 42, 255}
	}
	for y := range h {
		t := float64(y) / float64(max(h-1, 1))
		l := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t) }
		draw.Draw(img, image.Rect(0, y, w, y+1), &image.Uniform{color.RGBA{l(c0.R, c1.R), l(c0.G, c1.G), l(c0.B, c1.B), 255}}, image.Point{}, draw.Src)
	}
	return img
}
