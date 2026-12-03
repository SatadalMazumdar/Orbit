// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"testing"

	"orbit/internal/auth"
	"orbit/internal/config"
)

func TestHomeFull(t *testing.T) {
	e := newEnv(t, nil)
	tok := e.pair(t, "android-1", "phone", "100.64.5.5")
	setPerm := func(perm string, d auth.Decision) {
		e.cfg.Update(func(c *config.Config) error {
			for i := range c.Devices {
				if c.Devices[i].ID == "android-1" {
					c.Devices[i].Perms[perm] = d
				}
			}
			return nil
		})
	}
	full := func(on bool) {
		e.cfg.Update(func(c *config.Config) error { c.LAN.Full = on; return nil })
	}
	setPerm(auth.PermPower, auth.Ask) // asks; the test's consent says no
	lock := func(via, remote string) int {
		return e.viaReq(via, "POST", "/api/action", remote, tok, `{"action":"lock"}`).Code
	}
	if c := lock(viaLAN, lanPhone); c != 403 {
		t.Fatalf("ask over the home network without full: %d", c)
	}
	full(true)
	if c := lock(viaLAN, lanPhone); c == 403 || c == 401 {
		t.Fatalf("ask over the home network with full: %d", c)
	}
	if c := lock(viaBT, btPhone); c != 403 {
		t.Fatalf("full is the home network only, not Bluetooth: %d", c)
	}
	setPerm(auth.PermPower, auth.Deny) // an explicit deny stays
	if c := lock(viaLAN, lanPhone); c != 403 {
		t.Fatalf("deny with full: %d", c)
	}
	// PCs still never get in over the home network
	if w := e.viaReq(viaLAN, "GET", "/api/status", lanPhone, testKey, ""); w.Code != 401 {
		t.Fatalf("PC token over the home network: %d", w.Code)
	}

	p := &auth.Peer{Kind: "phone", Perms: auth.DefaultPerms("phone")}
	homeFull(p)
	for _, perm := range auth.AllPerms {
		want := auth.Allow
		if perm == auth.PermRelay {
			want = auth.Deny
		}
		if p.Perms[perm] != want {
			t.Errorf("%s: %s", perm, p.Perms[perm])
		}
	}
	// the listener runs on trusted networks even with Tailscale here
	if !e.srv.lanOn(config.Config{LAN: config.LAN{Full: true}}) {
		t.Fatal("lanOn with full")
	}
}
