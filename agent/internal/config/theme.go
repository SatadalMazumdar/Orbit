// SPDX-License-Identifier: GPL-3.0-or-later

package config

import "slices"

// Theme is the look of the dashboard and the islands (PROTOCOL 34). Zero value = follow the system, Orbit's
// own monochrome accent.
type Theme struct {
	Mode    string `json:"mode,omitempty"`    // system | dark | light; "" = system
	Palette string `json:"palette,omitempty"` // mono | system | blue | violet | rose | amber | emerald | teal; "" = mono
}

// Theme modes and palettes (PROTOCOL 34).
var (
	ThemeModes    = []string{"system", "dark", "light"}
	ThemePalettes = []string{"mono", "system", "blue", "violet", "rose", "amber", "emerald", "teal"}
	// PaletteAccent is each fixed palette's accent, 0xRRGGBB.
	PaletteAccent = map[string]uint32{"blue": 0x3B82F6, "violet": 0x8B5CF6, "rose": 0xF43F5E, "amber": 0xF59E0B,
		"emerald": 0x10B981, "teal": 0x14B8A6}
)

// ModeOf / PaletteOf are the values with their defaults.
func (t Theme) ModeOf() string {
	if slices.Contains(ThemeModes, t.Mode) {
		return t.Mode
	}
	return "system"
}

func (t Theme) PaletteOf() string {
	if slices.Contains(ThemePalettes, t.Palette) {
		return t.Palette
	}
	return "mono"
}
