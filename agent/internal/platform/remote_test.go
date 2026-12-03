// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"slices"
	"testing"
)

func TestParseKeys(t *testing.T) {
	cases := map[string][]Key{
		"enter":          {{0x0D, false}},
		" Ctrl+C ":       {{0x11, false}, {'C', false}},
		"alt+tab":        {{0x12, false}, {0x09, false}},
		"ctrl+shift+esc": {{0x11, false}, {0x10, false}, {0x1B, false}},
		"win+d":          {{0x5B, true}, {'D', false}},
		"up":             {{0x26, true}},
		"f5":             {{0x74, false}},
		"F12":            {{0x7B, false}},
		"ctrl+plus":      {{0x11, false}, {0xBB, false}},
		"7":              {{'7', false}},
	}
	for in, want := range cases {
		got, err := ParseKeys(in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ParseKeys(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ctrl+", "f0", "f25", "fx", "hyper", "é", "a+b+c+d+e+f"} {
		if _, err := ParseKeys(bad); err == nil {
			t.Errorf("ParseKeys(%q) accepted", bad)
		}
	}
}
