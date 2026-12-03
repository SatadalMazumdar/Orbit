// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin

package cocoa

import (
	"sync"

	"github.com/ebitengine/purego/objc"
)

// SEL is a selector (method name), for method signatures of classes made with [Define].
type SEL = objc.SEL

// Activation policies (NSApplicationActivationPolicy).
const (
	PolicyRegular   = 0 // Dock icon and menu bar: while a window is open
	PolicyAccessory = 1 // menu bar item only (LSUIElement)
)

// App is NSApp ([NSApplication sharedApplication]); AppKit is loaded on first use.
func App() ID {
	Load("AppKit")
	return Send(Class("NSApplication"), "sharedApplication")
}

// Run runs the app's event loop on the main thread until [Stop].
func Run() { Send(App(), "run") }

// Stop ends [Run] (from any goroutine). AppKit only notices after the next event, so one is posted.
func Stop() {
	Async(func() {
		app := App()
		Send(app, "stop:", ID(0))
		ev := Send(Class("NSEvent"), "otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:",
			uint64(15), Point{}, uint64(0), float64(0), int64(0), ID(0), int16(0), int64(0), int64(0)) // NSEventTypeApplicationDefined
		Send(app, "postEvent:atStart:", ev, true)
	})
}

// Activate brings the app to the front (ignoring other apps), e.g. when a window opens from the menu bar.
func Activate() { Send(App(), "activateIgnoringOtherApps:", true) }

// SetPolicy switches between a menu-bar-only app and a regular one (Dock icon, app menu, Cmd-Tab).
func SetPolicy(p int) { Send(App(), "setActivationPolicy:", int64(p)) }

var (
	statusMu  sync.Mutex
	statusBtn ID
)

// SetStatusButton records the menu bar item's button (tray) so popovers can anchor to it (platform).
func SetStatusButton(b ID) {
	statusMu.Lock()
	statusBtn = b
	statusMu.Unlock()
}

// StatusButton is the menu bar item's button, nil before the item exists.
func StatusButton() ID {
	statusMu.Lock()
	defer statusMu.Unlock()
	return statusBtn
}

var (
	dockMu   sync.Mutex
	dockMenu ID
)

// SetDockMenu sets the menu the app delegate returns for the Dock icon (retained; nil = none).
func SetDockMenu(m ID) {
	dockMu.Lock()
	defer dockMu.Unlock()
	if dockMenu != 0 {
		Release(dockMenu)
	}
	dockMenu = Retain(m)
}

// DockMenu is the current Dock menu (main thread).
func DockMenu() ID {
	dockMu.Lock()
	defer dockMu.Unlock()
	return dockMenu
}
