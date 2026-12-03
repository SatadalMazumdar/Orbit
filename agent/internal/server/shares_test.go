// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"testing"

	"orbit/internal/auth"
)

func TestScreenShares(t *testing.T) {
	banner := stubBanner(t)
	stubConsent(t, true)
	f := newFeat(t, func(o *Options) { o.Screen = &fakeScreen{} })
	shares := func() []shareView {
		w := as(localPeer, f.srv.getShares, "GET", "/api/screen/shares", "", nil)
		var out struct{ Shares []shareView }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Shares == nil {
			t.Fatalf("shares: %d %s", w.Code, w.Body)
		}
		return out.Shares
	}
	if got := shares(); len(got) != 0 {
		t.Fatalf("no sessions yet: %+v", got)
	}
	if w := as(phonePeer, f.srv.screenSession, "POST", "/api/screen/session", `{"monitor":0,"control":true}`, nil); w.Code != 200 {
		t.Fatalf("session: %d %s", w.Code, w.Body)
	}
	// the dashboard's own sessions (viewing this PC from here) are not shares
	if _, aerr := f.srv.startScreenSession(&auth.Peer{DeviceID: "self1", Name: "Desk", Local: true}, 0, false); aerr != nil {
		t.Fatal(aerr.msg)
	}
	got := shares()
	if len(got) != 1 || got[0].Device != "phone1" || got[0].Name != "Pixel" || !got[0].Control || got[0].Streaming {
		t.Fatalf("shares %+v", got)
	}
	if w := as(localPeer, f.srv.deleteShares, "DELETE", "/api/screen/shares", "", nil); w.Code != 200 {
		t.Fatalf("stop: %d %s", w.Code, w.Body)
	}
	if n := f.srv.ScreenSessions(); n != 0 || banner.get() != "" || len(shares()) != 0 {
		t.Fatalf("after stop: %d sessions, banner %q", n, banner.get())
	}
}
