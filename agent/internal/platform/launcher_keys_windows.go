// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

// Quick launcher hotkey presets on Windows, in fallback order. Win+K (Cast) and Win+Space (input language) belong
// to Windows; a plain Ctrl+K would take Ctrl+K away from every other app (browsers, editors, chat apps), so neither
// is offered. Alt+Space is what PowerToys Run uses: when PowerToys has it, the next free preset is used.
var LauncherKeys = []LauncherKey{
	{ID: "alt+space", Name: "Alt+Space", mods: modAlt, code: vkSpace},
	{ID: "ctrl+alt+space", Name: "Ctrl+Alt+Space", mods: modCtrl | modAlt, code: vkSpace},
	{ID: "win+shift+k", Name: "Win+Shift+K", mods: modWin | modShift, code: vkK},
	{ID: "ctrl+shift+space", Name: "Ctrl+Shift+Space", mods: modCtrl | modShift, code: vkSpace},
}

const (
	modCtrl  = 0x0002 // MOD_CONTROL
	modShift = 0x0004 // MOD_SHIFT
	vkK      = 0x4B   // (vkSpace = 0x20 is callpopup_windows.go's)
)
