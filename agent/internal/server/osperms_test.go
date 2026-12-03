// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"testing"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/platform"
	"orbit/internal/registry"
)

// Settings → Permissions: PATCH one permission at a time; the others stay as they were, and the level reads custom.
func TestPairedPermsOneByOne(t *testing.T) {
	e := newEnv(t, nil)
	e.pair(t, "ph1", "phone", "100.64.1.9")
	before, _ := e.cfg.Get().Device("ph1")
	for _, body := range []string{`{"perms":{"files":"deny"}}`, `{"perms":{"screen_view":"allow"}}`, `{"perms":{"power":"ask"}}`} {
		if w := e.req("PATCH", "/api/paired/ph1", local, "session", body); w.Code != 200 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	d, _ := e.cfg.Get().Device("ph1")
	want := map[string]auth.Decision{"files": auth.Deny, "screen_view": auth.Allow, "power": auth.Ask}
	for _, p := range auth.AllPerms {
		exp := before.Perms[p]
		if v, ok := want[p]; ok {
			exp = v
		}
		if d.Perms[p] != exp {
			t.Errorf("%s = %q, want %q", p, d.Perms[p], exp)
		}
	}
	if lvl := auth.TrustOf(d.Perms, "phone"); lvl != auth.TrustCustom {
		t.Errorf("level %q", lvl)
	}
	// back to a level: one word replaces the table
	w := e.req("PATCH", "/api/paired/ph1", local, "session", `{"trust":"full"}`)
	var v pairedView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Trust != auth.TrustFull || v.Perms["files"] != auth.Allow {
		t.Fatalf("level: %d %s", w.Code, w.Body)
	}
}

// A device saved without a permission table (an old config) still takes a single permission.
func TestPairedPermsWithoutTable(t *testing.T) {
	e := newEnv(t, nil)
	if _, err := e.cfg.Update(func(c *config.Config) error { c.Devices[0].Perms = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	if w := e.req("PATCH", "/api/paired/peer1", local, "session", `{"perms":{"power":"deny"}}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	d, _ := e.cfg.Get().Device("peer1")
	if d.Perms["power"] != auth.Deny || len(d.Perms) != len(auth.AllPerms) {
		t.Fatalf("perms %v", d.Perms)
	}
}

// GET /api/os/perms lists this computer's OS permissions (macOS); POST …/open opens the pane; local only.
func TestOSPerms(t *testing.T) {
	opened := ""
	e := newEnv(t, func(o *Options, _ *registry.Options) {
		o.OSPerms = func() []platform.OSPerm {
			return []platform.OSPerm{{ID: "accessibility", Label: "Accessibility", Granted: true}, {ID: "screen", Label: "Screen Recording"}}
		}
		o.OpenOSPerm = func(id string) error {
			if id != "screen" && id != "accessibility" {
				return platform.ErrUnsupported
			}
			opened = id
			return nil
		}
	})
	w := e.req("GET", "/api/os/perms", local, "session", "")
	var out struct{ Perms []platform.OSPerm }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Perms) != 2 || !out.Perms[0].Granted || out.Perms[1].Granted {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/os/perms/screen/open", local, "session", "{}"); w.Code != 200 || opened != "screen" {
		t.Fatalf("open: %d %q", w.Code, opened)
	}
	if w := e.req("POST", "/api/os/perms/nope/open", local, "session", "{}"); w.Code != 404 {
		t.Fatalf("unknown: %d", w.Code)
	}
	for _, rt := range [][2]string{{"GET", "/api/os/perms"}, {"POST", "/api/os/perms/screen/open"}, {"PATCH", "/api/paired/ph1"}} { // a device never edits its own (or any) perms
		if w := e.req(rt[0], rt[1], tsPeer, testKey, "{}"); w.Code != 403 {
			t.Errorf("%s %s from a paired device: %d", rt[0], rt[1], w.Code)
		}
	}
	// elsewhere (Linux): an empty list, never null
	e2 := newEnv(t, func(o *Options, _ *registry.Options) { o.OSPerms = func() []platform.OSPerm { return nil } })
	if w := e2.req("GET", "/api/os/perms", local, "session", ""); w.Body.String() != "{\"perms\":[]}\n" && w.Body.String() != `{"perms":[]}` {
		t.Fatalf("empty: %s", w.Body)
	}
}
