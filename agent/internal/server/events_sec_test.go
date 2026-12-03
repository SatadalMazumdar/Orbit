// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
)

// An open /api/events stream ends when its device is unpaired or its permissions change (it was authorised
// with the old ones); other changes and the dashboard's own stream are left alone.
func TestEventStreamEndsOnRevoke(t *testing.T) {
	f := newFeat(t, nil)
	open := func(p *auth.Peer) chan struct{} {
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(func() { cancel(); <-done }) // no stream outlives the test
		go func() {
			defer close(done)
			r := httptest.NewRequestWithContext(auth.WithPeer(ctx, p), "GET", "http://127.0.0.1:47800/api/events", nil)
			f.srv.getEvents(httptest.NewRecorder(), r)
		}()
		deadline := time.Now().Add(3 * time.Second)
		for f.srv.events.Subscribers() == 0 || !slices.ContainsFunc(subPeers(&f.srv.events), func(q *auth.Peer) bool { return q == p }) {
			if time.Now().After(deadline) {
				t.Fatal("stream didn't open")
			}
			time.Sleep(5 * time.Millisecond)
		}
		return done
	}
	ended := func(done chan struct{}) bool {
		select {
		case <-done:
			return true
		case <-time.After(2 * time.Second):
			return false
		}
	}
	edit := func(fn func(c *config.Config, i int)) {
		f.cfg.Update(func(c *config.Config) error {
			fn(c, slices.IndexFunc(c.Devices, func(d config.Device) bool { return d.ID == "phone1" }))
			return nil
		})
	}
	dash := open(localPeer)
	ph := open(phonePeer)
	edit(func(c *config.Config, i int) { c.Devices[i].Name = "Pixel 9" })
	select {
	case <-ph:
		t.Fatal("stream ended on a rename")
	case <-time.After(100 * time.Millisecond):
	}
	edit(func(c *config.Config, i int) { c.Devices[i].Perms[auth.PermNotify] = auth.Deny })
	if !ended(ph) {
		t.Fatal("stream survived a permission change")
	}
	ph = open(phonePeer)
	edit(func(c *config.Config, i int) { c.Devices[i].TokenHash = auth.HashToken("re-paired") })
	if !ended(ph) {
		t.Fatal("stream survived re-pairing (a new token)")
	}
	ph = open(phonePeer)
	edit(func(c *config.Config, i int) { c.Devices = slices.Delete(c.Devices, i, i+1) })
	if !ended(ph) {
		t.Fatal("stream survived unpairing")
	}
	select {
	case <-dash:
		t.Fatal("the dashboard's stream ended")
	default:
	}
}

func subPeers(h *eventHub) []*auth.Peer {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []*auth.Peer
	for s := range h.subs {
		out = append(out, s.peer)
	}
	return out
}

func TestEventStreamCap(t *testing.T) {
	var h eventHub
	p := &auth.Peer{DeviceID: "ph", Kind: "phone"}
	for range maxDeviceStreams {
		if h.subscribe(p) == nil {
			t.Fatal("refused under the cap")
		}
	}
	if h.subscribe(&auth.Peer{DeviceID: "ph", Kind: "phone"}) != nil {
		t.Error("over the cap")
	}
	if h.subscribe(&auth.Peer{DeviceID: "other"}) == nil || h.subscribe(&auth.Peer{Local: true}) == nil || h.subscribe(nil) == nil {
		t.Error("others refused")
	}
	f := newFeat(t, nil)
	for range maxDeviceStreams {
		f.srv.events.subscribe(phonePeer)
	}
	w := as(phonePeer, f.srv.getEvents, "GET", "/api/events", "", nil)
	if w.Code != 429 || !strings.Contains(w.Body.String(), "too many") {
		t.Errorf("HTTP: %d %s", w.Code, w.Body)
	}
}
