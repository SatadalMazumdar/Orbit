// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orbit/internal/model"
	"orbit/internal/platform"
	"orbit/internal/registry"
)

// Notification centre (PROTOCOL 10): toast buttons, their activations, the tray's unread count and open intent.
func TestNotificationToastsTrayIntent(t *testing.T) {
	var shown, unread atomic.Int32
	unread.Store(-1)
	e := newEnv(t, func(o *Options, _ *registry.Options) {
		o.OnShow = func() { shown.Add(1) }
		o.OnUnread = func(n int) { unread.Store(int32(n)) }
	})
	e.phone(t, "android-1")
	e.rename("android-1", "Pixel")
	t0 := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	e.msg(t, model.Msg{ID: "n1", Type: "notification", From: "android-1", To: "*", Time: t0,
		Body: body(model.NotificationBody{Key: "k1", App: "Bank", Title: "Sign-in", Text: "Your verification code is 482913"})}, nil)
	e.msg(t, model.Msg{ID: "n2", Type: "notification", From: "android-1", To: "*", Time: t0.Add(time.Minute),
		Body: body(model.NotificationBody{Key: "k2", App: "Chat", Title: "Ann", Text: "see you at 7", Category: "msg"})}, nil)
	if unread.Load() != 2 || e.srv.UnreadNotifications() != 2 {
		t.Fatalf("unread %d", unread.Load())
	}
	var feed struct{ Items []model.FeedItem }
	json.Unmarshal(e.req("GET", "/api/notifications", tsPeer, testKey, "").Body.Bytes(), &feed)
	code, chat := feed.Items[1], feed.Items[0]

	if len(e.desk.notes) != 2 {
		t.Fatalf("toasts %v", e.desk.titles())
	}
	n0, n1 := e.desk.notes[0], e.desk.notes[1]
	label := func(n platform.Note) (out []string) {
		for _, b := range n.Buttons {
			out = append(out, b.Label+"="+b.Args)
		}
		return out
	}
	if n0.Device != "Pixel" || n0.Args != "orbit:notifs" ||
		!slices.Equal(label(n0), []string{"Copy code=orbit:notif:code:" + code.ID, "Dismiss=orbit:notif:dismiss:" + code.ID}) {
		t.Fatalf("code toast %+v", n0)
	}
	if !slices.Equal(label(n1), []string{"Dismiss=orbit:notif:dismiss:" + chat.ID}) || strings.Contains(n1.Buttons[0].Args, "see you") {
		t.Fatalf("plain toast %+v", n1)
	}

	// Copy code: the code from the feed (never from the arguments), quietly confirmed
	e.srv.ToastAction("orbit:notif:code:" + code.ID)
	if e.desk.clip != "482913" || e.desk.notes[len(e.desk.notes)-1].Title != "Code copied" {
		t.Fatalf("clipboard %q", e.desk.clip)
	}
	e.srv.ToastAction("orbit:notif:code:" + chat.ID) // no code: nothing
	e.srv.ToastAction("orbit:notif:code:nope")
	if e.desk.sets != 1 {
		t.Fatalf("clipboard set %d times", e.desk.sets)
	}

	// Dismiss: gone here, dismissed on the phone as a local action
	e.srv.ToastAction("orbit:notif:dismiss:" + code.ID)
	e.srv.bg.Wait()
	got := e.inbox(t, "android-1")
	if len(got) != 1 || got[0].Type != model.MsgNotificationDismiss || string(got[0].Body) != `{"key":"k1"}` || got[0].Origin != model.OriginLocal {
		t.Fatalf("dismiss: %+v", got)
	}
	if unread.Load() != 1 {
		t.Fatalf("unread after dismiss %d", unread.Load())
	}
	e.srv.ToastAction("orbit:notif:dismiss:" + code.ID) // twice: nothing more
	e.srv.bg.Wait()
	if got := e.inbox(t, "android-1"); len(got) != 0 {
		t.Fatalf("dismissed twice: %+v", got)
	}

	// seen: local only; the tray count follows
	if w := e.req("POST", "/api/notifications/seen", tsPeer, testKey, `{"time":"2026-11-02T10:01:00Z"}`); w.Code != 403 {
		t.Fatalf("seen from the tailnet: %d", w.Code)
	}
	seen := `{"time":"` + chat.Time.Format(time.RFC3339Nano) + `"}`
	if w := e.req("POST", "/api/notifications/seen", local, testKey, seen); w.Code != 200 || unread.Load() != 0 {
		t.Fatalf("seen: %d, unread %d", w.Code, unread.Load())
	}
	e.req("POST", "/api/notifications/seen", local, testKey, `{"time":"2001-01-01T00:00:00Z"}`) // never goes back
	if e.srv.UnreadNotifications() != 0 {
		t.Fatal("seen went back")
	}

	// open intent: tray / toast click → window shown; the page reads it once, local session only
	if w := e.req("POST", "/api/app/intent", tsPeer, testKey, "{}"); w.Code != 403 {
		t.Fatalf("intent from the tailnet: %d", w.Code)
	}
	e.srv.ToastAction("orbit:notifs")
	if shown.Load() != 1 {
		t.Fatalf("shown %d", shown.Load())
	}
	if w := e.req("POST", "/api/app/intent", local, testKey, "{}"); !strings.Contains(w.Body.String(), `"open":"notifs"`) {
		t.Fatalf("intent: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/app/intent", local, testKey, "{}"); !strings.Contains(w.Body.String(), `"open":""`) {
		t.Fatalf("intent twice: %s", w.Body)
	}
}
