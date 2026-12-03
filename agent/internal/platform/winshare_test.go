// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

func TestShortcutName(t *testing.T) {
	cases := []struct {
		vk               uint16
		ctrl, lalt, ralt bool
		want             string
	}{
		{'K', true, true, false, "k"},
		{'A', true, true, false, "a"},
		{'Z', true, true, false, "z"},
		{'0', true, true, false, "0"},
		{'9', true, true, false, "9"},
		{vkCodeReturn, true, true, false, "enter"},
		{vkCodeHome, true, true, false, "home"},
		{vkCodeEnd, true, true, false, "end"},
		{vkCodeOEM2, true, true, false, "slash"},
		{'K', true, false, true, ""},  // AltGr (left Ctrl + Right Alt)
		{'K', true, true, true, ""},   // AltGr with the left Alt too
		{'K', false, true, false, ""}, // Alt alone
		{'K', true, false, false, ""}, // Ctrl alone
		{0x70, true, true, false, ""}, // F1
		{0x1B, true, true, false, ""}, // Esc
		{0x60, true, true, false, ""}, // numpad 0
		{vkCodeLMenu, true, true, false, ""},
	}
	for _, c := range cases {
		if got := shortcutName(c.vk, c.ctrl, c.lalt, c.ralt); got != c.want {
			t.Errorf("shortcutName(%#x, %v, %v, %v) = %q, want %q", c.vk, c.ctrl, c.lalt, c.ralt, got, c.want)
		}
	}
}

func TestIconImage(t *testing.T) {
	// 2×1: alpha icon, premultiplied: an opaque red pixel and a half-transparent white one.
	img := iconImage([]byte{0, 0, 255, 255, 128, 128, 128, 128}, nil, 2, 1)
	if got := img.Pix; got[0] != 255 || got[1] != 0 || got[2] != 0 || got[3] != 255 || got[4] != 255 || got[7] != 128 {
		t.Errorf("alpha icon: %v", got)
	}
	// Straight (not premultiplied) colour stays as is.
	img = iconImage([]byte{200, 200, 200, 100}, nil, 1, 1)
	if got := img.Pix; got[0] != 200 || got[3] != 100 {
		t.Errorf("straight alpha: %v", got)
	}
	// Old-style icon: no alpha anywhere, mask white = transparent.
	img = iconImage([]byte{0, 255, 0, 0, 0, 0, 0, 0}, []byte{0, 0, 0, 0, 255, 255, 255, 0}, 2, 1)
	if got := img.Pix; got[1] != 255 || got[3] != 255 || got[7] != 0 {
		t.Errorf("mask icon: %v", got)
	}
	// No mask: opaque.
	img = iconImage([]byte{1, 2, 3, 0}, nil, 1, 1)
	if got := img.Pix; got[0] != 3 || got[3] != 255 {
		t.Errorf("no mask: %v", got)
	}
}
