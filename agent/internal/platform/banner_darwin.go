// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"sync"

	"orbit/internal/cocoa"
)

// Screen-sharing banner on macOS (PROTOCOL 19.6), like banner_windows.go: a small pill at the top centre of the main
// display, "Screen shared with Pixel 8  [Stop]", shown while any screen session is active. It is a non-activating
// floating NSPanel on every Space (also over full-screen apps), never takes focus, can be dragged by its background,
// is left out of screen capture (NSWindowSharingNone), and Stop ends every session.

const (
	bannerH       = 36 // points
	bannerPad     = 14
	bannerGap     = 10 // label ↔ button
	bannerTop     = 8  // below the menu bar
	bannerMaxText = 520
)

var bannerMac struct { // panel fields: main thread only
	mu     sync.Mutex
	onStop func() // guarded by mu
	panel  ID
	label  ID
	button ID
}

// ShowShareBanner shows (or updates) the banner; onStop runs on its own goroutine when Stop is clicked. onOpen (the
// Windows banner's "Open Orbit") isn't offered here: the menu bar icon opens Orbit.
func ShowShareBanner(text string, onStop, onOpen func()) {
	bannerMac.mu.Lock()
	bannerMac.onStop = onStop
	bannerMac.mu.Unlock()
	cocoa.Async(func() { showBanner(text) })
}

// HideShareBanner hides the banner (kept for the next session).
func HideShareBanner() {
	cocoa.Async(func() {
		if bannerMac.panel != 0 {
			cocoa.Send(bannerMac.panel, "orderOut:", ID(0))
		}
	})
}

func showBanner(text string) {
	if bannerMac.panel == 0 && !makeBanner() {
		return
	}
	cocoa.Send(bannerMac.label, "setStringValue:", cocoa.String(text))
	layoutBanner()
	cocoa.Send(bannerMac.panel, "orderFrontRegardless") // shown without activating Orbit
}

// makeBanner builds the panel once (retained for the life of the process).
func makeBanner() bool {
	cocoa.Load("AppKit")
	const (
		borderless, nonActivating = 0, 1 << 7
		statusLevel               = 25             // NSStatusWindowLevel: above full-screen apps' windows
		allSpaces, stationary     = 1 << 0, 1 << 4 // NSWindowCollectionBehavior…
		ignoresCycle, fullAux     = 1 << 6, 1 << 8 //
		sharingNone, buffered     = 0, 2           // NSWindowSharingNone, NSBackingStoreBuffered
		truncTail                 = 4              // NSLineBreakByTruncatingTail
		bezelRounded              = 1              // NSBezelStyleRounded
		fontMedium                = 0.23           // NSFontWeightMedium
	)
	p := cocoa.Send(cocoa.Send(cocoa.Class("NSPanel"), "alloc"), "initWithContentRect:styleMask:backing:defer:",
		cocoa.Rect{W: 300, H: bannerH}, uint64(borderless|nonActivating), uint64(buffered), false)
	if p == 0 {
		return false
	}
	cocoa.Send(p, "setReleasedWhenClosed:", false)
	cocoa.Send(p, "setFloatingPanel:", true)
	cocoa.Send(p, "setHidesOnDeactivate:", false) // panels hide when their app deactivates by default
	cocoa.Send(p, "setBecomesKeyOnlyIfNeeded:", true)
	cocoa.Send(p, "setLevel:", int64(statusLevel))
	cocoa.Send(p, "setCollectionBehavior:", uint64(allSpaces|stationary|ignoresCycle|fullAux))
	cocoa.Send(p, "setSharingType:", uint64(sharingNone)) // the viewer can't see (or click) Stop
	cocoa.Send(p, "setMovableByWindowBackground:", true)
	cocoa.Send(p, "setOpaque:", false)
	cocoa.Send(p, "setHasShadow:", true)
	cocoa.Send(p, "setBackgroundColor:", cocoa.Send(cocoa.Class("NSColor"), "clearColor"))

	content := cocoa.Send(p, "contentView")
	cocoa.Send(content, "setWantsLayer:", true)
	if layer := cocoa.Send(content, "layer"); layer != 0 {
		cocoa.Send(layer, "setBackgroundColor:", cocoa.Get[uintptr](cocoa.RGB(0x18, 0x18, 0x1b), "CGColor"))
		cocoa.Send(layer, "setCornerRadius:", float64(bannerH/2))
	}

	label := cocoa.Send(cocoa.Class("NSTextField"), "labelWithString:", cocoa.String(""))
	cocoa.Send(label, "setTextColor:", cocoa.RGB(0xfa, 0xfa, 0xfa))
	cocoa.Send(label, "setFont:", cocoa.Send(cocoa.Class("NSFont"), "systemFontOfSize:weight:", float64(13), float64(fontMedium)))
	cocoa.Send(label, "setLineBreakMode:", uint64(truncTail))
	cocoa.Send(content, "addSubview:", label)

	target := cocoa.Send(bannerTargetClass(), "new")
	btn := cocoa.Send(cocoa.Class("NSButton"), "buttonWithTitle:target:action:", cocoa.String("Stop"), target, cocoa.Sel("stop:"))
	cocoa.Send(btn, "setBezelStyle:", uint64(bezelRounded))
	if cocoa.Get[bool](btn, "respondsToSelector:", cocoa.Sel("setBezelColor:")) {
		cocoa.Send(btn, "setBezelColor:", cocoa.RGB(0xdc, 0x26, 0x26))
	}
	cocoa.Send(content, "addSubview:", btn)

	bannerMac.panel, bannerMac.label, bannerMac.button = p, label, btn
	return true
}

// layoutBanner sizes the pill to its text and centres it under the menu bar of the main display.
func layoutBanner() {
	lw := min(cocoa.Get[cocoa.Size](bannerMac.label, "fittingSize").W, bannerMaxText)
	lh := cocoa.Get[cocoa.Size](bannerMac.label, "fittingSize").H
	bs := cocoa.Get[cocoa.Size](bannerMac.button, "fittingSize")
	w := bannerPad + lw + bannerGap + bs.W + bannerPad/2
	cocoa.Send(bannerMac.label, "setFrame:", cocoa.Rect{X: bannerPad, Y: (bannerH - lh) / 2, W: lw, H: lh})
	cocoa.Send(bannerMac.button, "setFrame:", cocoa.Rect{X: bannerPad + lw + bannerGap, Y: (bannerH - bs.H) / 2, W: bs.W, H: bs.H})
	screens := cocoa.Items(cocoa.Send(cocoa.Class("NSScreen"), "screens"))
	if len(screens) == 0 {
		return
	}
	vf := cocoa.Get[cocoa.Rect](screens[0], "visibleFrame") // screens[0] has the menu bar
	w = min(w, vf.W-20)
	r := cocoa.Rect{X: vf.X + (vf.W-w)/2, Y: vf.Y + vf.H - bannerH - bannerTop, W: w, H: bannerH}
	if cocoa.Get[bool](bannerMac.panel, "isVisible") { // a text change keeps where the user dragged it
		old := cocoa.Get[cocoa.Rect](bannerMac.panel, "frame")
		r.X, r.Y = old.X+(old.W-w)/2, old.Y
	}
	cocoa.Send(bannerMac.panel, "setFrame:display:", r, true)
}

// bannerTargetClass is the Stop button's target (one class, one method, for the whole process).
func bannerTargetClass() ID {
	return cocoa.Define("OrbitShareBannerTarget", "NSObject", nil,
		cocoa.Method{Sel: "stop:", Fn: func(self ID, _ cocoa.SEL, sender ID) {
			defer cocoa.Recover("banner stop")
			bannerMac.mu.Lock()
			f := bannerMac.onStop
			bannerMac.mu.Unlock()
			if f != nil {
				go f() // ends sessions, then hides the banner through HideShareBanner
			}
		}},
	)
}
