// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"testing"
	"time"
)

// The slim layouts (island.layout): the sizes per layout, the battery ring as a target, and the floating shortcuts
// laid out beside the card — their targets and the window's hit area (mediaOnCard) match where they are drawn,
// and the frame that goes on screen holds both.
func TestIslandSlimLayout(t *testing.T) {
	noIslandWindow(t)
	defer func() {
		mw.cards, mw.item, mw.batts, mw.shortcuts, mw.row, mw.more = nil, nil, nil, nil, nil, nil
		mw.free()
		mw.out.free()
		mw.sideC.free()
		mw.sideOut.free()
		mw.comp.free()
		mw.final, mw.sideR, mw.offX, mw.offY = nil, rect{}, 0, 0
	}()
	scs := []IslandShortcut{{ID: "lockall", Label: "Lock all", Icon: "lock"}, {ID: "find", Label: "Find phone", Icon: "bell"}}
	song := &MediaIslandItem{DeviceID: "ph1", Device: "Pixel 8", Title: "Song", Playing: true, At: time.Now(), CanPrev: true, CanNext: true}
	setup := func(layout string, batts []IslandBattery, float bool) {
		p := DefaultIslandPrefs
		p.Layout, p.FloatSc = layout, float
		mw.dpi, mw.dark, mw.anim, mw.fontDPI, mw.prefs = 96, true, false, 0, p
		mw.item, mw.hover, mw.cards, mw.mini, mw.batts, mw.pos, mw.mons = song, -1, nil, nil, batts, nil, nil
		mw.shortcuts = scs
		mw.row, mw.more = islandRow(scs, true)
		mediaSetArt("")
		ensureMediaFonts()
	}
	batts := []IslandBattery{{ID: "p", Name: "Pixel", Level: 80}, {ID: "s", Name: "This PC", Level: 20, Charging: true}}

	// sizes
	setup(LayoutClassic, batts, true)
	if w, h := mediaSizes(phaseBar); w != barW || h != barH {
		t.Fatalf("classic bar %dx%d", w, h)
	}
	if w, h := mediaSizes(phaseExpanded); w != islandWidthPx("normal") || h != mExpH+mRowH {
		t.Fatalf("classic card %dx%d", w, h)
	}
	setup(LayoutMinimal, batts, true)
	if w, h := mediaSizes(phaseBar); w != mSlimBarW || h != mSlimBarH {
		t.Fatalf("minimal bar %dx%d", w, h)
	}
	if w, h := mediaSizes(phaseExpanded); w != islandSlimWidthPx("normal") || h != mSlimExpH {
		t.Fatalf("minimal card %dx%d: wider, lower, no shortcut row inside", w, h)
	}
	setup(LayoutMinimal, batts, false)
	if _, h := mediaSizes(phaseExpanded); h != mSlimExpH+mRowH {
		t.Fatalf("floating off: the row is back inside (%d)", h)
	}
	setup(LayoutCompact, batts, true)
	if w, h := mediaSizes(phaseBar); w != mRingBarW || h != mSlimBarH {
		t.Fatalf("compact bar %dx%d", w, h)
	}
	if w, _ := mediaSizes(phaseExpanded); w != islandWidthPx("normal") {
		t.Fatalf("compact card %d wide", w)
	}
	setup(LayoutCompact, nil, true)
	if w, h := mediaSizes(phaseBar); w != barW || h != barH {
		t.Fatalf("compact without batteries: the thin bar, not %dx%d", w, h)
	}

	// the open minimal island: ring and floating shortcuts
	setup(LayoutMinimal, batts, true)
	w, h := mediaSizes(phaseExpanded)
	mw.curW, mw.curH, mw.alpha, mw.prog = pxAt(w, 96), pxAt(h, 96), 1, 1
	mw.fromPh, mw.toPh, mw.animating = phaseExpanded, phaseExpanded, false
	mediaRender()
	ring, ok := mediaTargetRect(actBattery)
	if !ok || ring.Right > mw.curW || ring.Left < mw.curW/2 {
		t.Fatalf("the battery ring sits at the island's right: %v %v", ring, ok)
	}
	if mw.sideR.Right > -pxAt(mFloatSep, 96)+1 || mw.sideR.Right <= mw.sideR.Left {
		t.Fatalf("the shortcuts float left of the card: %v", mw.sideR)
	}
	n := 0
	for i, tg := range mw.targets {
		if !tg.side {
			continue
		}
		n++
		if !inRect(mw.sideR, tg.r.Left, tg.r.Top) || !inRect(mw.sideR, tg.r.Right-1, tg.r.Bottom-1) {
			t.Fatalf("shortcut %s drawn outside its pill: %v in %v", tg.act, tg.r, mw.sideR)
		}
		cx, cy := (tg.r.Left+tg.r.Right)/2, (tg.r.Top+tg.r.Bottom)/2
		if got := mediaHit(cx, cy); got != i {
			t.Fatalf("a click on %s hits target %d, want %d", tg.act, got, i)
		}
		if !mediaOnCard(cx, cy) {
			t.Fatalf("the mouse on %s is not on the island", tg.act)
		}
	}
	if n != len(scs) {
		t.Fatalf("%d floating shortcuts, want %d", n, len(scs))
	}
	if mediaOnCard(mw.sideR.Right+1, mw.sideR.Top+1) {
		t.Fatal("the gap between the pill and the card is not the island")
	}
	f := mediaFinal()
	if f != &mw.comp || f.bw < mw.curW+(mw.sideR.Right-mw.sideR.Left) || mw.offX < mw.sideR.Right-mw.sideR.Left {
		t.Fatalf("the frame on screen holds the card and the pill: %dx%d off %d,%d", f.bw, f.bh, mw.offX, mw.offY)
	}

	// classic: no ring, no floating pill, the frame is the card's
	setup(LayoutClassic, batts, true)
	w, h = mediaSizes(phaseExpanded)
	mw.curW, mw.curH = pxAt(w, 96), pxAt(h, 96)
	mediaRender()
	if _, ok := mediaTargetRect(actBattery); ok || mw.sideR.Right > mw.sideR.Left || mediaFinal() != &mw.out || mw.offX != 0 {
		t.Fatal("classic keeps its look")
	}
	for _, tg := range mw.targets {
		if tg.side {
			t.Fatal("classic: the shortcuts are in the card")
		}
	}
}

// noIslandWindow closes the island's window if another test's Set… call opened one (its thread draws with the same
// mw state this test lays out) and keeps it closed until the test ends.
func noIslandWindow(t *testing.T) {
	CloseMediaIsland()
	deadline := time.Now().Add(5 * time.Second)
	for {
		mi.Lock()
		running := mi.running
		mi.Unlock()
		if !running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the island's window didn't close")
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Cleanup(func() {
		mi.Lock()
		mi.quit = false
		mi.Unlock()
	})
}
