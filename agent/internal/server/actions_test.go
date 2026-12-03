// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"slices"
	"testing"

	"orbit/internal/config"
	"orbit/internal/model"
)

// The server tests run as a system without built-in actions unless a test picks one: before Linux was a supported
// platform that was the build's own GOOS, and the tests' expectations (501 for built-ins) assume it.
func init() { goos = "freebsd" }

func TestSupportedActionsMac(t *testing.T) {
	defer func(g string) { goos = g }(goos)
	goos = "darwin"
	cfg := config.Config{Commands: []config.Command{{ID: "x", Run: "/Applications/Calculator.app"}}}
	got := SupportedActions(cfg, false, false)
	for _, a := range []string{model.ActShutdown, model.ActRestart, model.ActSleep, model.ActLock, model.ActLogoff,
		model.ActScreenOff, model.ActCancel, model.ActMute, model.ActVolumeUp, model.ActVolumeDown, model.ActPlayPause,
		model.ActNext, model.ActPrevious, model.ActPauseMedia, model.ActRing, model.ActRingStop, model.ActKeepAwake,
		model.ActAllowSleep, model.ActVolumeSet, model.ActMuteOn, model.ActMuteOff, model.CustomPrefix + "x"} {
		if !slices.Contains(got, a) {
			t.Errorf("%s missing on a Mac: %v", a, got)
		}
	}
	for _, a := range []string{model.ActHibernate, model.ActSaverOn, model.ActSaverOff, model.ActScreen} {
		if slices.Contains(got, a) {
			t.Errorf("%s listed on a Mac", a)
		}
	}
	// display order follows Builtins
	var order []string
	for _, a := range Builtins {
		if slices.Contains(got, a) {
			order = append(order, a)
		}
	}
	if !slices.Equal(order, got[:len(order)]) {
		t.Errorf("order %v, want %v", got, order)
	}
	goos = "freebsd"
	if got := SupportedActions(config.Config{}, false, false); len(got) != 0 {
		t.Errorf("freebsd lists %v", got)
	}
}

// Linux lists every built-in except hibernate (only when logind can) and power saver (only with
// power-profiles-daemon).
func TestSupportedActionsLinux(t *testing.T) {
	defer func(g string, s map[string]func() bool) { goos, linuxSkip = g, s }(goos, linuxSkip)
	goos = "linux"
	for _, avail := range []bool{false, true} {
		linuxSkip = map[string]func() bool{model.ActHibernate: func() bool { return avail },
			model.ActSaverOn: func() bool { return avail }, model.ActSaverOff: func() bool { return avail }}
		got := SupportedActions(config.Config{}, false, false)
		for _, a := range Builtins {
			want := avail || (a != model.ActHibernate && a != model.ActSaverOn && a != model.ActSaverOff)
			if slices.Contains(got, a) != want {
				t.Errorf("available=%v: %s listed %v", avail, a, !want)
			}
		}
	}
}

// Labs screen view/control runs on Macs and Linux too (screen_darwin.go, screen_linux.go): "screen" is listed once
// screen control and labs.screen are on, never on other systems; a paste on a Mac presses Command-V.
func TestSupportedActionsScreen(t *testing.T) {
	defer func(g string) { goos = g }(goos)
	on := config.Config{Screen: true}
	on.Labs.Screen = true
	for _, c := range []struct {
		os   string
		cfg  config.Config
		want bool
	}{
		{"darwin", on, true},
		{"windows", on, true},
		{"linux", on, true},
		{"freebsd", on, false},
		{"darwin", config.Config{Screen: true}, false},
	} {
		goos = c.os
		if got := slices.Contains(SupportedActions(c.cfg, false, false), model.ActScreen); got != c.want {
			t.Errorf("%s (labs %v): screen listed %v, want %v", c.os, c.cfg.Labs.Screen, got, c.want)
		}
	}
	mac, win := pasteKeys("darwin"), pasteKeys("windows")
	if len(mac) != 2 || len(win) != 2 || mac[0].VK != 0x5B || win[0].VK != 0x11 || mac[1] != win[1] {
		t.Errorf("paste keys: mac %v, windows %v", mac, win)
	}
}
