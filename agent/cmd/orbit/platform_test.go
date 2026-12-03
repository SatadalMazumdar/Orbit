// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "testing"

func TestPlatformSupported(t *testing.T) {
	for _, c := range []struct {
		goos string
		demo bool
		want bool
	}{{"windows", false, true}, {"darwin", false, true}, {"linux", false, true}, {"linux", true, true}, {"freebsd", false, false}} {
		if got := platformSupported(c.goos, c.demo); got != c.want {
			t.Errorf("%s demo=%v: %v", c.goos, c.demo, got)
		}
	}
}
