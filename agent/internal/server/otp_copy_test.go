// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"orbit/internal/auth"
	"orbit/internal/model"
)

// POST /api/notifications/{id}/copy-code copies the feed item's code privately and clears it after 60 s; the
// dashboard sends only the id, so it can't put other text on the clipboard.
func TestNotificationCopyCode(t *testing.T) {
	desk := &privDesk{recDesk: &recDesk{}}
	f := newFeat(t, func(o *Options) { o.Desktop = desk })
	f.desk = desk.recDesk
	stubCards(t)
	body, _ := json.Marshal(model.NotificationBody{Key: "k1", App: "Bank", Title: "Login", Text: "Your OTP is 482913"})
	f.srv.handle(model.Msg{ID: "m1", Type: model.MsgNotification, From: "phone1", FromName: "Pixel", To: "self1", Time: f.now, Body: body})
	plain, _ := json.Marshal(model.NotificationBody{Key: "k2", App: "Chat", Title: "Ann", Text: "see you at 5"})
	f.srv.handle(model.Msg{ID: "m2", Type: model.MsgNotification, From: "phone1", FromName: "Pixel", To: "self1", Time: f.now, Body: plain})
	f.srv.feedMu.Lock()
	var withCode, without string
	for _, it := range f.srv.feed {
		if it.Key == "k1" {
			withCode = it.ID
		} else {
			without = it.ID
		}
	}
	f.srv.feedMu.Unlock()
	post := func(id string) int {
		r := httptest.NewRequest("POST", "http://127.0.0.1:47800/api/notifications/"+id+"/copy-code", nil)
		r.RemoteAddr = "127.0.0.1:50000"
		r.SetPathValue("id", id)
		r = r.WithContext(auth.WithPeer(r.Context(), localPeer))
		w := httptest.NewRecorder()
		f.srv.postNotificationCode(w, r)
		return w.Code
	}
	if c := post(without); c != 404 {
		t.Errorf("no code: %d", c)
	}
	if c := post("nope"); c != 404 {
		t.Errorf("unknown id: %d", c)
	}
	if c := post(withCode); c != 200 || len(desk.priv) != 1 || desk.priv[0] != "482913" || desk.recDesk.sets != 0 {
		t.Fatalf("copy: %d private %v plain %d", c, desk.priv, desk.recDesk.sets)
	}
	f.clock.fire()
	if len(desk.priv) != 2 || desk.priv[1] != "" {
		t.Fatalf("not cleared: %v", desk.priv)
	}
}

// The route is local-only: a paired device can't use it.
func TestNotificationCopyCodeLocalOnly(t *testing.T) {
	e := newEnv(t, nil)
	if w := e.req("POST", "/api/notifications/abc/copy-code", tsPeer, testKey, ""); w.Code != 403 {
		t.Errorf("paired device: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/notifications/abc/copy-code", local, "session", ""); w.Code != 404 {
		t.Errorf("dashboard, unknown id: %d %s", w.Code, w.Body)
	}
}
