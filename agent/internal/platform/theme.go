// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "sync"

// Orbit's own theme for its native windows (the islands and popups), set in the dashboard (PROTOCOL 34):
// mode "system" | "dark" | "light", and an accent colour (0 = the built-in one).
var theme struct {
	sync.Mutex
	mode   string
	accent uint32
	set    bool
}

// SetTheme applies the dashboard's theme to the native windows; they redraw at once.
func SetTheme(mode string, accent uint32, custom bool) {
	theme.Lock()
	changed := theme.mode != mode || theme.accent != accent || theme.set != custom
	theme.mode, theme.accent, theme.set = mode, accent, custom
	theme.Unlock()
	if changed {
		themeChanged()
	}
}

// themeLight: the mode, or the system's when "system".
func themeLight(system func() bool) bool {
	theme.Lock()
	m := theme.mode
	theme.Unlock()
	switch m {
	case "dark":
		return false
	case "light":
		return true
	}
	return system()
}

// themeAccent is the chosen accent, or def.
func themeAccent(def uint32) uint32 {
	theme.Lock()
	defer theme.Unlock()
	if theme.set {
		return theme.accent
	}
	return def
}
