// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

func TestCleanDisplay(t *testing.T) {
	for _, c := range []struct {
		in   string
		max  int
		want string
	}{
		{"Pixel 8", 40, "Pixel 8"},
		{"Evil\u202Egnp.exe", 40, "Evilgnp.exe"},
		{"a\u200Bb\u2066c\u2069", 40, "abc"},
		{"  line1\nline2\t\x01 ", 40, "line1 line2"},
		{"\xff\xfeok", 40, "ok"},
		{"abcdefghij", 10, "abcdefghij"},
		{"abcdefghijk", 10, "abcdefghi…"},
		{"zero\uFEFFwidth\u00ADsoft", 40, "zerowidthsoft"},
	} {
		if got := CleanDisplay(c.in, c.max); got != c.want {
			t.Errorf("CleanDisplay(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
