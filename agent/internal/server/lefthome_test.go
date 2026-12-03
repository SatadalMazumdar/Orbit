// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"sync"
	"testing"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
	"orbit/internal/registry"
)

func TestLeftHomeNotice(t *testing.T) {
	var mu sync.Mutex
	now := time.Now()
	net := "HomeWifi"
	e := newEnv(t, func(o *Options, ro *registry.Options) {
		o.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
		o.LANNets = func() []platform.LANNet {
			mu.Lock()
			defer mu.Unlock()
			return []platform.LANNet{{Name: net, Type: "wifi"}}
		}
	})
	e.phone(t, "android-1")
	e.phone(t, "android-2")
	notes := func() []platform.Note {
		e.desk.mu.Lock()
		defer e.desk.mu.Unlock()
		return append([]platform.Note(nil), e.desk.notes...)
	}
	state := func(id string, home bool, since time.Time) {
		e.srv.onRuleMsg(model.Msg{Type: model.MsgHomeState, From: id, Time: now, Body: body(model.HomeStateBody{Home: home, Since: since})})
	}
	setCfg := func(on bool, networks ...string) {
		if _, err := e.cfg.Update(func(c *config.Config) error { c.LeftHomeNotice, c.LAN.Networks = on, networks; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	state("android-1", true, now.Add(-time.Hour))
	state("android-2", true, now.Add(-time.Hour))
	n0 := len(notes())

	// off by default: nothing
	setCfg(false, net)
	state("android-1", false, now)
	if len(notes()) != n0 {
		t.Fatal("notice while the option is off")
	}
	state("android-1", true, now)

	// on, PC on its trusted home network, the other phone home: notice naming the phone
	setCfg(true, net)
	state("android-1", false, now)
	ns := notes()
	if len(ns) != n0+1 || ns[len(ns)-1].Title != "Left the home network" || ns[len(ns)-1].Device == "" {
		t.Fatalf("notes %+v", ns[n0:])
	}
	// the same away resent: no second notice
	state("android-1", false, now)
	if len(notes()) != n0+1 {
		t.Fatal("repeated away notified again")
	}
	// the second phone leaves a few minutes later: they left together, no notice
	now = now.Add(3 * time.Minute)
	state("android-2", false, now)
	if len(notes()) != n0+1 {
		t.Fatal("phones leaving together notified")
	}
	state("android-1", true, now)
	state("android-2", true, now)

	// the PC is not on a trusted network: nothing
	setCfg(true, "OtherWifi")
	now = now.Add(time.Hour)
	state("android-1", false, now)
	if len(notes()) != n0+1 {
		t.Fatal("notice off the trusted network")
	}

	// PUT /api/config switches it
	if w := e.req("PUT", "/api/config", local, "session", `{"leftHomeNotice":true}`); w.Code != 200 || !e.cfg.Get().LeftHomeNotice {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
}
