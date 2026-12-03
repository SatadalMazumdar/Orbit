// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// The quick launcher's automatic hotkey (shell.go applyLauncher) yields to another launcher that is set up for a
// preset, even when that launcher hasn't registered it yet this boot (both start with Windows, in no fixed order;
// RegisterHotKey is first come, first served) or holds it through a keyboard hook RegisterHotKey can't see.

// foreignLauncherKeys are the preset ids another launcher is set up for; tests replace it.
var foreignLauncherKeys = powerToysRunKeys

// powerToysRunKeys: PowerToys Run's activation shortcut when PowerToys is set up with Run turned on —
// %LOCALAPPDATA%\Microsoft\PowerToys\settings.json ("enabled": {"PowerToys Run": …}, on by default) and
// PowerToys Run\settings.json ("properties": {"open_powerlauncher": {win, ctrl, alt, shift, code}}, Alt+Space by
// default). Nothing when PowerToys was never run here, or on macOS.
func powerToysRunKeys() map[string]bool {
	base := os.Getenv("LOCALAPPDATA")
	if runtime.GOOS != "windows" || base == "" {
		return nil
	}
	return powerToysRunKeysIn(filepath.Join(base, "Microsoft", "PowerToys"))
}

func powerToysRunKeysIn(dir string) map[string]bool {
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return nil // not installed, or never started
	}
	var general struct {
		Enabled map[string]bool `json:"enabled"`
	}
	if json.Unmarshal(data, &general) == nil {
		if on, ok := general.Enabled["PowerToys Run"]; ok && !on {
			return nil
		}
	}
	id := "alt+space" // PowerToys Run's default
	if data, err := os.ReadFile(filepath.Join(dir, "PowerToys Run", "settings.json")); err == nil {
		var run struct {
			Properties struct {
				Open *struct {
					Win, Ctrl, Alt, Shift bool
					Code                  int
				} `json:"open_powerlauncher"`
			} `json:"properties"`
		}
		if json.Unmarshal(data, &run) == nil && run.Properties.Open != nil {
			id = hotkeyID(run.Properties.Open.Win, run.Properties.Open.Ctrl, run.Properties.Open.Alt,
				run.Properties.Open.Shift, run.Properties.Open.Code)
		}
	}
	if id == "" {
		return nil
	}
	return map[string]bool{id: true}
}

// hotkeyID spells a Windows hotkey like the launcher presets' ids ("ctrl+alt+space", "win+shift+k"); "" when the
// key is neither Space nor a letter (no preset uses one).
func hotkeyID(win, ctrl, alt, shift bool, code int) string {
	var key string
	switch {
	case code == 0x20:
		key = "space"
	case code >= 'A' && code <= 'Z':
		key = strings.ToLower(string(rune(code)))
	default:
		return ""
	}
	var parts []string
	for _, m := range []struct {
		on   bool
		name string
	}{{win, "win"}, {ctrl, "ctrl"}, {alt, "alt"}, {shift, "shift"}} {
		if m.on {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, key), "+")
}
