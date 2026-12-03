// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"orbit/internal/model"
)

// A page on another 127.0.0.1 port is "same-site": it gets the SameSite=Strict cookie on GETs that carry no
// Origin (img, script, navigation). Sec-Fetch-Site tells them apart.
func TestSessionRefusesOtherOrigins(t *testing.T) {
	e := newEnv(t, nil)
	cookie := e.session()
	get := func(sfs string) int {
		r := httptest.NewRequest("GET", "http://127.0.0.1:47800/api/config", nil)
		r.RemoteAddr = local
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		if sfs != "" {
			r.Header.Set("Sec-Fetch-Site", sfs)
		}
		w := httptest.NewRecorder()
		e.srv.Handler().ServeHTTP(w, r)
		return w.Code
	}
	for sfs, want := range map[string]int{"": 200, "same-origin": 200, "none": 200, "same-site": 401, "cross-site": 401} {
		if got := get(sfs); got != want {
			t.Errorf("Sec-Fetch-Site %q: %d, want %d", sfs, got, want)
		}
	}
}

// DNS rebinding: a website whose name now points at 127.0.0.1 must not read this PC's name from /api/ping.
func TestPingRebinding(t *testing.T) {
	e := newEnv(t, nil)
	if w := e.req("GET", "http://evil.example:47800/api/ping", local, "", ""); w.Code != 403 || strings.Contains(w.Body.String(), "Desk") {
		t.Fatalf("rebound ping: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/ping", local, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Desk") {
		t.Fatalf("dashboard ping: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/ping", tsPeer, "", ""); w.Code != 200 { // other agents (registry discovery)
		t.Fatalf("tailnet ping: %d %s", w.Code, w.Body)
	}
}

func TestDashboardCSPHeader(t *testing.T) {
	e := newEnv(t, nil)
	w := e.req("GET", "/", local, "", "")
	if csp := w.Header().Get("Content-Security-Policy"); w.Code != 200 || !strings.Contains(csp, "frame-ancestors 'none'") ||
		!strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("index: %d CSP %q", w.Code, csp)
	}
}

// Device ids are [A-Za-z0-9_-]{1,64}; a new pairing can't take over another device's id (a PC's, or a device
// pinned to another Tailscale node).
func TestPairDeviceIDs(t *testing.T) {
	now := t0()
	e := pairEnv(t, &now, nil)
	try := func(src, id, kind string) int {
		code := e.newCode(t)
		now = now.Add(15e9) // keep under the per-IP rate limit
		return e.req("POST", "/api/pair", src, "", pairBody(code, id, kind)).Code
	}
	for _, id := range []string{"__proto__", "constructor", "prototype", "a/b", "a:b", "a.b", "a b", "ü",
		strings.Repeat("a", 65), "self1"} {
		if c := try("100.64.5.5:1", id, "phone"); c != 400 {
			t.Errorf("id %q: %d, want 400", id, c)
		}
	}
	// peer1 is a paired PC: a phone can't pair as it (its messages would be attributed to that PC)
	if c := try("100.64.5.5:1", "peer1", "phone"); c != 409 {
		t.Fatalf("phone as a PC's id: %d", c)
	}
	if d, _ := e.cfg.Get().Device("peer1"); d.Kind != "pc" {
		t.Fatalf("PC record replaced: %+v", d)
	}
	if c := try("100.64.5.5:1", "android-0123456789abcdef", "phone"); c != 200 {
		t.Fatalf("valid id: %d", c)
	}
	// the same id from another node can't replace it; from its own node it may (reinstalled app)
	if c := try("100.64.5.6:1", "android-0123456789abcdef", "phone"); c != 409 {
		t.Fatalf("id from another node: %d", c)
	}
	if c := try("100.64.5.5:1", "android-0123456789abcdef", "phone"); c != 200 {
		t.Fatalf("re-pair from its node: %d", c)
	}
}

func TestUniqueIDs(t *testing.T) {
	in := []model.Device{{ID: "a", Name: "1"}, {ID: "b"}, {ID: "a", Name: "2"}, {ID: "c"}, {ID: "b"}}
	out := uniqueIDs(in, func(d model.Device) string { return d.ID })
	if len(out) != 3 || out[0].ID != "a" || out[0].Name != "1" || out[1].ID != "b" || out[2].ID != "c" {
		t.Fatalf("%+v", out)
	}
}

// A one-time code copied from the dashboard (navigator.clipboard: not marked private) stays out of the clipboard
// history and sync and is cleared later; other text still goes in.
func TestFeedCodeNotInClipHistory(t *testing.T) {
	desk := &privDesk{recDesk: &recDesk{}}
	f := newFeat(t, func(o *Options) { o.Desktop = desk })
	body, _ := json.Marshal(model.NotificationBody{Key: "k1", App: "Bank", Title: "Login", Text: "Your OTP is 482 913. Don't share it."})
	f.srv.handle(model.Msg{ID: "m1", Type: model.MsgNotification, From: "phone1", FromName: "Pixel", To: "self1", Time: f.now, Body: body})
	f.clock.fire()

	desk.mu.Lock()
	desk.snap, desk.clip = "482913", "482913"
	desk.mu.Unlock()
	f.srv.syncClipboard()
	h := f.srv.clips()
	h.mu.Lock()
	n := len(h.list.items)
	h.mu.Unlock()
	if n != 0 {
		t.Fatalf("code in history: %d items", n)
	}
	f.clock.fire() // the 60 s clear
	if c, _ := desk.Clipboard(); c != "" {
		t.Fatalf("code not cleared: %q", c)
	}

	desk.mu.Lock()
	desk.snap = "hello there"
	desk.mu.Unlock()
	f.srv.syncClipboard()
	h.mu.Lock()
	n = len(h.list.items)
	h.mu.Unlock()
	if n != 1 {
		t.Fatalf("ordinary clip: %d items", n)
	}
}

// The toast's "Copy code" button copies privately (no history, no sync) like the island's Copy.
func TestToastCodeCopyPrivate(t *testing.T) {
	desk := &privDesk{recDesk: &recDesk{}}
	f := newFeat(t, func(o *Options) { o.Desktop = desk })
	body, _ := json.Marshal(model.NotificationBody{Key: "k1", App: "Bank", Title: "Login", Text: "Your OTP is 482 913."})
	f.srv.handle(model.Msg{ID: "m1", Type: model.MsgNotification, From: "phone1", FromName: "Pixel", To: "self1", Time: f.now, Body: body})
	f.srv.feedMu.Lock()
	id := f.srv.feed[0].ID
	f.srv.feedMu.Unlock()
	if !f.srv.feedToast("notif:code:" + id) {
		t.Fatal("not a feed action")
	}
	desk.pmu.Lock()
	priv := append([]string(nil), desk.priv...)
	desk.pmu.Unlock()
	if len(priv) != 1 || priv[0] != "482913" {
		t.Fatalf("private sets %v", priv)
	}
}

// Shared links and meeting links only ever reach the shell as http(s) (meetings: https) URLs.
func TestOpenOnlyWebLinks(t *testing.T) {
	e := newEnv(t, nil)
	bad := []string{"file:///C:/Windows/System32/cmd.exe", "javascript:alert(1)", `\\evil\share\x.exe`, "ms-settings:",
		"cmd.exe /c calc", "search-ms:query=x", "C:\\Windows\\notepad.exe", "http:/x", "https://a b"}
	for _, u := range bad {
		e.srv.openLink(e.srv.links.put(u, e.srv.now()))
		if meetingURL(u) || httpURL(u) {
			t.Errorf("%q accepted", u)
		}
	}
	e.srv.openLink(e.srv.links.put("https://example.com/x", e.srv.now()))
	e.desk.mu.Lock()
	opened := append([]string(nil), e.desk.opened...)
	e.desk.mu.Unlock()
	if len(opened) != 1 || opened[0] != "https://example.com/x" {
		t.Fatalf("opened %v", opened)
	}
	if !meetingURL("https://meet.google.com/abc-defg-hij") || meetingURL("http://meet.google.com/x") {
		t.Fatal("meetingURL")
	}
}

func TestSensitiveClip(t *testing.T) {
	f := newFeat(t, nil)
	for text, want := range map[string]bool{"482913": true, " 482 913 ": true, "4829-1302": true, "123": false,
		"123456789": false, "hello 482913": false, "https://x.example": false} {
		if got := f.srv.sensitiveClip(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

// A received clip marked sensitive is set privately and never enters the clipboard history.
func TestReceiveSensitiveClip(t *testing.T) {
	desk := &privDesk{recDesk: &recDesk{}}
	f := newFeat(t, func(o *Options) { o.Desktop = desk })
	f.srv.setPerm("phone1", "clipboard", "allow")
	f.srv.receiveClip(model.ClipboardBody{Text: "secret-token-xyz", Sensitive: true}, "phone1", "Pixel")
	desk.pmu.Lock()
	priv := append([]string(nil), desk.priv...)
	desk.pmu.Unlock()
	h := f.srv.clips()
	h.mu.Lock()
	n := len(h.list.items)
	h.mu.Unlock()
	if len(priv) != 1 || priv[0] != "secret-token-xyz" || n != 0 {
		t.Fatalf("private %v, history %d", priv, n)
	}
	for _, note := range desk.all() {
		if strings.Contains(note.Text, "secret") {
			t.Fatalf("preview in toast: %+v", note)
		}
	}
}
