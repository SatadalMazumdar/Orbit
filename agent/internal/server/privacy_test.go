// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orbit/internal/platform"
)

func decodePrivacy(t *testing.T, body string) privacyView {
	t.Helper()
	var v privacyView
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("view %q: %v", body, err)
	}
	return v
}

func TestPrivacyMode(t *testing.T) {
	e := newEnv(t, nil)
	w := e.req("GET", "/api/privacy", local, testKey, "")
	if v := decodePrivacy(t, w.Body.String()); w.Code != 200 || v.On || !v.Auto || v.Paused {
		t.Fatalf("default: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/privacy", tsPeer, testKey, ""); w.Code != 403 {
		t.Errorf("privacy from another device: %d", w.Code)
	}
	w = e.req("PUT", "/api/privacy", local, testKey, `{"on":true}`)
	if v := decodePrivacy(t, w.Body.String()); !v.On || !v.Manual {
		t.Fatalf("on: %s", w.Body)
	}
	if !e.srv.privacyOn() {
		t.Error("privacyOn")
	}
	if err := e.srv.TogglePrivacy(); err != nil || e.srv.privacyOn() {
		t.Errorf("toggle off: %v %v", err, e.srv.privacyOn())
	}
}

func TestPrivacyWhileSharing(t *testing.T) {
	old := shareDetect
	t.Cleanup(func() { shareDetect = old })
	shareDetect = func() string { return "Zoom" }
	e := newEnv(t, nil)
	st := e.srv.priv()
	st.mu.Lock()
	st.sharing = shareDetect()
	st.mu.Unlock()
	v := e.srv.privacyView()
	if !v.On || v.Manual || v.SharingWith != "Zoom" {
		t.Fatalf("sharing: %+v", v)
	}
	// a card with a code stays off the island, other cards still show
	e.srv.ShowCard(platform.IslandCard{ID: "otp-1", Kind: "otp", Title: "123456"}, nil)
	e.srv.ShowCard(platform.IslandCard{ID: "i-1", Kind: "info", Title: "hi"}, nil)
	if cs := e.srv.Cards(); len(cs) != 1 || cs[0].ID != "i-1" {
		t.Errorf("cards: %+v", cs)
	}
	w := e.req("PUT", "/api/privacy", local, testKey, `{"on":false}`)
	if v := decodePrivacy(t, w.Body.String()); v.On || v.Auto {
		t.Errorf("switched off while sharing: %s", w.Body)
	}
}

func TestPause(t *testing.T) {
	e := newEnv(t, nil)
	if w := e.req("PUT", "/api/pause", local, testKey, `{"hours":30}`); w.Code != 400 {
		t.Errorf("30 hours: %d", w.Code)
	}
	w := e.req("PUT", "/api/pause", local, testKey, `{"hours":6}`)
	v := decodePrivacy(t, w.Body.String())
	if w.Code != 200 || !v.Paused || v.PausedUntil == nil || v.PausedUntil.Sub(e.srv.opt.Now()) < 5*time.Hour {
		t.Fatalf("pause: %d %s", w.Code, w.Body)
	}
	w = e.req("GET", "/api/status", tsPeer, testKey, "")
	if w.Code != 503 || !strings.Contains(w.Body.String(), `"paused":true`) || !strings.Contains(errorOf(t, w), "paused") {
		t.Errorf("a paired device while paused: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/privacy", local, testKey, ""); w.Code != 200 {
		t.Errorf("this PC's dashboard while paused: %d", w.Code)
	}
	e.srv.ShowCard(platform.IslandCard{ID: "i-1", Kind: "info", Title: "hi"}, nil)
	if len(e.srv.Cards()) != 0 {
		t.Error("a card while paused")
	}
	if w := e.req("DELETE", "/api/pause", local, testKey, ""); w.Code != 200 || decodePrivacy(t, w.Body.String()).Paused {
		t.Errorf("resume: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/status", tsPeer, testKey, ""); w.Code != 200 {
		t.Errorf("after resume: %d", w.Code)
	}
}
