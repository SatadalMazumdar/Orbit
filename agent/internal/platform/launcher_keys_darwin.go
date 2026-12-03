// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin

package platform

// Quick launcher hotkey presets on macOS, in fallback order. ⌘Space is Spotlight's and ⌃Space / ⌃⌥Space switch the
// input source, so the default is ⌥Space (what Alfred and others use); when another app has it, the next free
// preset is used.
var LauncherKeys = []LauncherKey{
	{ID: "opt+space", Name: "⌥Space", mods: carbonOption, code: kVKSpace},
	{ID: "cmd+shift+space", Name: "⇧⌘Space", mods: carbonCmd | carbonShift, code: kVKSpace},
	{ID: "ctrl+opt+k", Name: "⌃⌥K", mods: carbonControl | carbonOption, code: kVKANSIK},
	{ID: "cmd+opt+k", Name: "⌥⌘K", mods: carbonCmd | carbonOption, code: kVKANSIK},
}

// Carbon modifier masks (Events.h) and virtual key codes (kVK_*).
const (
	carbonCmd     = 0x0100
	carbonShift   = 0x0200
	carbonOption  = 0x0800
	carbonControl = 0x1000
	kVKSpace      = 0x31
	kVKANSIK      = 0x28
)
