// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

func TestMacFirewall(t *testing.T) {
	for _, c := range []struct{ global, all, app, want string }{
		{"Firewall is disabled. (State = 0)", "", "", "ok"},
		{"Firewall is enabled. (State = 1)", "Firewall has block all state set to disabled.", "The application /Applications/Orbit.app/Contents/MacOS/Orbit is permitted", "ok"},
		{"Firewall is enabled. (State = 1)", "Firewall has block all state set to disabled.", "The application /x is blocking incoming connections", "bad"},
		{"Firewall is enabled. (State = 1)", "Firewall has block all state set to enabled.", "", "bad"},
		{"Firewall is enabled. (State = 1)", "", "The application is not part of the firewall", "ok"},
		{"garbage", "", "", "unknown"},
	} {
		if got, _ := macFirewall(c.global, c.all, c.app); got != c.want {
			t.Errorf("%q / %q / %q: %s, want %s", c.global, c.all, c.app, got, c.want)
		}
	}
}
