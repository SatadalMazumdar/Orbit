// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// The quick launcher (docs/PROTOCOL.md 23.4): a Spotlight / PowerToys Run style search box that a global hotkey opens
// over whatever app is in front. It is the dashboard's command palette ("lock laptop", "shutdown desk in 30",
// "call mom", "timer 25 tea") in a small borderless window of its own, centred near the top of the screen the
// pointer is on, above other windows, without a taskbar button / Dock icon. It hides again when it loses the focus,
// on Esc and after running something; the web view stays loaded while hidden (instant next open) and is freed after
// LauncherIdle. It has a cookie jar of its own, so its session never replaces the Orbit
// window's.
//
// Per OS: launcher_windows.go (+ the hotkey thread in hotkey_windows.go), launcher_darwin.go (+ Carbon hot keys in
// app_darwin.go), launcher_other.go (stubs: no launcher on Linux, which is not a supported platform).
//
//	LauncherKeys []LauncherKey                     // this OS's hotkey presets, in fallback order (first = default)
//	SetLauncherHotkey(id string, onPress func()) (name string, err error)
//	                                               // registers preset id ("" = unregister); onPress runs on a new
//	                                               // goroutine per press and calls OpenLauncher on that goroutine
//	                                               // (a hotkey press skips the tray click's toggle grace);
//	                                               // ErrHotkeyTaken when another app has it, ErrUnsupported
//	                                               // without a launcher
//	OpenLauncher(launch func() string) bool        // toggles: shows (launch() gives the page URL whenever the web
//	                                               // view has to (re)load) or hides it when it shows; false = no
//	                                               // launcher here (no WebView2): the caller falls back
//	HideLauncher()                                 // hides it (Esc, after running something); no-op when hidden
//	SizeLauncher(h int)                            // the page's content height in CSS px; clamped to the limits
//	                                               // below, the window grows / shrinks downwards (the top stays)
//	HoldLauncher(on bool)                          // on: losing the focus doesn't hide it (a Windows Hello /
//	                                               // Touch ID prompt has it) and it drops below that prompt; off:
//	                                               // back on top and, if it still shows, focused again. A hold
//	                                               // lapses after LauncherHoldMax (hidden if something else is in
//	                                               // front then), so a page that never ends it can't pin it open
//	FreeLauncher()                                 // hides it and frees the web view (its session is gone): the
//	                                               // next OpenLauncher, even one right after, loads launch() afresh
//
// All of them are non-blocking.

import "time"

// LauncherKey is a hotkey preset for the quick launcher.
type LauncherKey struct {
	ID   string `json:"id"`   // "alt+space": what shell.json stores and the dashboard sends
	Name string `json:"name"` // "Alt+Space" / "⌥Space": shown in Settings
	mods uint32 // Windows: MOD_* (without MOD_NOREPEAT); macOS: Carbon modifier mask (cmdKey, optionKey, …)
	code uint32 // Windows: virtual-key code; macOS: Carbon virtual key code (kVK_*)
}

// Launcher window geometry, logical px (CSS px in the page).
const (
	LauncherW    = 680 // width
	LauncherMinH = 64  // the search field alone
	LauncherMaxH = 560 // input + about 9 results + footer
	LauncherTop  = 0.2 // the window's top sits this far down the work area of its screen

	LauncherIdle = 10 * time.Minute // hidden this long, the web view is freed (like the flyout)
	// LauncherHoldMax: a hold (HoldLauncher) ends by itself after this, the longest a Windows Hello / Touch ID prompt
	// is waited for (hello_windows.go, touchid_darwin.go).
	LauncherHoldMax = 3 * time.Minute
)

// LauncherKeyByID finds a preset of this OS.
func LauncherKeyByID(id string) (LauncherKey, bool) {
	for _, k := range LauncherKeys {
		if k.ID == id {
			return k, true
		}
	}
	return LauncherKey{}, false
}

// ClampLauncherH clamps a page-reported height to the window limits.
func ClampLauncherH(h int) int { return min(max(h, LauncherMinH), LauncherMaxH) }
