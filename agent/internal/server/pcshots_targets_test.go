// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// PROTOCOL 31.4: screenshots to any of the paired devices, Copy first.

func TestPCShotsTargetsSettings(t *testing.T) {
	e := newPCShotEnv(t) // ph1 (phone) and peer1 (PC) paired
	e.pair(t, "w1", "watch", "100.64.9.60")
	for _, bad := range []string{`{"targets":["w1"]}`, `{"targets":["ph1","nope"]}`, `{"on":true,"targets":[]}`, `{"targets":[1]}`} {
		if code, _ := e.put(bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	code, v := e.put(`{"on":true,"targets":["ph1"," peer1 ","ph1",""]}`)
	if code != 200 || !v.On || strings.Join(v.Targets, ",") != "ph1,peer1" {
		t.Fatalf("PUT: %d %+v", code, v)
	}
	kinds := map[string]string{}
	for _, d := range v.Devices {
		kinds[d.ID] = d.Kind
	}
	if len(kinds) != 2 || kinds["ph1"] != "phone" || kinds["peer1"] != "pc" { // the watch isn't offered
		t.Fatalf("devices %+v", v.Devices)
	}
	// at most 8
	ids := []string{}
	for i := range 9 {
		id := fmt.Sprint("pc", i)
		e.pair(t, id, "pc", fmt.Sprintf("100.64.3.%d", i+1))
		ids = append(ids, id)
	}
	many, _ := json.Marshal(map[string]any{"targets": ids})
	if code, _ := e.put(string(many)); code != 400 {
		t.Fatalf("9 targets: %d", code)
	}
	many, _ = json.Marshal(map[string]any{"targets": ids[:8]})
	if code, v := e.put(string(many)); code != 200 || len(v.Targets) != 8 {
		t.Fatalf("8 targets: %d %+v", code, v)
	}
	// an empty list alone is off
	if code, v := e.put(`{"targets":[]}`); code != 200 || v.On || len(v.Targets) != 0 || e.cfg.Get().PCShots.On {
		t.Fatalf("empty list: %d %+v", code, v)
	}
	// one target unpaired: the other stays
	e.put(`{"on":true,"targets":["ph1","peer1"]}`)
	if w := e.req("DELETE", "/api/paired/peer1", local, "session", ""); w.Code != 200 {
		t.Fatalf("unpair: %d %s", w.Code, w.Body)
	}
	if v := e.srv.pcShotsView(e.cfg.Get()); !v.On || strings.Join(v.Targets, ",") != "ph1" {
		t.Fatalf("after unpairing peer1: %+v", v)
	}
}

func TestPCShotsMigratePhone(t *testing.T) {
	c := config.Memory(config.Config{ID: "self1", PCShots: config.PCShots{On: true, Phone: "ph1"}}).Get()
	if c.PCShots.Phone != "" || strings.Join(c.PCShots.Targets, ",") != "ph1" || !c.PCShots.On {
		t.Fatalf("migrated %+v", c.PCShots)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, []byte(`{"id":"self1","pcShots":{"on":true,"phone":"ph1","targets":["pc1","pc1"," "]}}`), 0o600)
	st, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Get().PCShots; got.Phone != "" || strings.Join(got.Targets, ",") != "pc1" { // a list already there wins
		t.Fatalf("loaded %+v", got)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), `"phone"`) {
		t.Fatalf("phone kept: %s", raw)
	}
}

func TestPCShotFanout(t *testing.T) {
	e := newPCShotEnv(t)
	for i := 1; i <= 6; i++ {
		e.pair(t, fmt.Sprint("pc", i), "pc", fmt.Sprintf("100.64.2.%d", i))
	}
	var mu sync.Mutex
	inFlight, maxIn := 0, 0
	calls := map[string]int{}
	release := make(chan struct{})
	old := shotPostTo
	shotPostTo = func(_ *Server, _ context.Context, d config.Device, name string, data []byte, mime string) (int, string) {
		mu.Lock()
		inFlight++
		maxIn = max(maxIn, inFlight)
		calls[d.ID]++
		mu.Unlock()
		defer func() { mu.Lock(); inFlight--; mu.Unlock() }()
		switch d.ID {
		case "pc1": // hangs, then fails
			<-release
			return 0, "Couldn't reach Dev pc1"
		case "pc2":
			return http.StatusConflict, "off"
		}
		time.Sleep(20 * time.Millisecond)
		return http.StatusOK, ""
	}
	t.Cleanup(func() { shotPostTo = old })
	if code, v := e.put(`{"on":true,"targets":["ph1","pc1","pc2","pc3","pc4","pc5","pc6"]}`); code != 200 || len(v.Targets) != 7 {
		t.Fatalf("PUT %d %+v", code, v)
	}
	_, data, _ := testShot()
	e.srv.deliverPCShot("Screenshot 1.png", data, "png", "k1")
	count := func(ids ...string) (n int) {
		mu.Lock()
		defer mu.Unlock()
		for _, id := range ids {
			n += calls[id]
		}
		return n
	}
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && count("pc2", "pc3", "pc4", "pc5", "pc6") < 5; {
		time.Sleep(10 * time.Millisecond)
	}
	if n := count("pc2", "pc3", "pc4", "pc5", "pc6"); n != 5 {
		t.Fatalf("pc1 hanging held up the others: %v", calls)
	}
	if msgs := e.waitInbox(t, 2, time.Second); len(msgs) != 2 {
		t.Fatalf("the phone: %+v", msgs)
	}
	mu.Lock()
	if maxIn > shotFanout {
		t.Errorf("%d PCs at once", maxIn)
	}
	mu.Unlock()
	// the same screenshot again goes nowhere; a new one waits behind pc1's first (one at a time per PC)
	e.srv.deliverPCShot("Screenshot 1 copy.png", data, "png", "k1")
	e.srv.deliverPCShot("Screenshot 2.png", data, "png", "k2")
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && count("pc3", "pc4", "pc5", "pc6") < 8; {
		time.Sleep(10 * time.Millisecond)
	}
	if count("pc1") != 1 || count("pc3", "pc4", "pc5", "pc6") != 8 {
		t.Fatalf("calls %v", calls)
	}
	close(release)
	e.srv.bg.Wait()
	if count("pc1") != 2 {
		t.Fatalf("pc1's second: %v", calls)
	}
	byID := map[string]pcShotDevJSON{}
	for _, d := range e.srv.pcShotsView(e.cfg.Get()).Devices {
		byID[d.ID] = d
	}
	if byID["pc1"].Error != "Couldn't reach Dev pc1" || byID["pc2"].Status != "Off on Dev pc2" || byID["pc3"] != (pcShotDevJSON{ID: "pc3", Name: "Dev pc3", Kind: "pc"}) {
		t.Fatalf("statuses %+v", byID)
	}
	n := 0
	for _, c := range e.srv.Cards() {
		if c.ID == "pcshot:off:pc2" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d off cards for pc2", n)
	}
	e.put(`{"on":true}`) // saving clears them
	for _, d := range e.srv.pcShotsView(e.cfg.Get()).Devices {
		if d.Status != "" || d.Error != "" {
			t.Fatalf("kept %+v", d)
		}
	}
}

// postShotTo goes through the agent client to the other PC's POST /api/shots/in with this PC's token.
func TestPostShotTo(t *testing.T) {
	const out = "out-token-for-lap1-0123456789abcdefghijkl"
	var mu sync.Mutex
	var got []*http.Request
	var bodies [][]byte
	answer := http.StatusOK
	port, auths := fakeRemote(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ping":
			json.NewEncoder(w).Encode(model.Ping{App: "orbit", ID: "lap1", Name: "Laptop"})
		case "/api/status":
			json.NewEncoder(w).Encode(model.Status{ID: "lap1", Name: "Laptop"})
		case "/api/shots/in":
			var b bytes.Buffer
			b.ReadFrom(r.Body)
			mu.Lock()
			got, bodies = append(got, r), append(bodies, b.Bytes())
			code := answer
			mu.Unlock()
			if code == http.StatusOK {
				w.Write([]byte(`{"ok":true}`))
				return
			}
			writeErr(w, code, "Screenshots from phones is off on Laptop")
		default:
			http.NotFound(w, r)
		}
	})
	e := newEnv(t, onTailnet(port))
	e.pairAgent(t, "lap1", "127.0.0.1", port, out)
	e.reg.RefreshNow(context.Background())
	d, _ := e.cfg.Get().Device("lap1")
	_, data, _ := testShot()
	if code, msg := e.srv.postShotTo(context.Background(), d, "Screenshot 1+2 50%.png", data, "image/png"); code != 200 || msg != "" {
		t.Fatalf("post: %d %q", code, msg)
	}
	mu.Lock()
	r := got[0]
	if !bytes.Equal(bodies[0], data) || r.Header.Get("Content-Type") != "image/png" || r.Header.Get("X-Orbit-From-Kind") != "pc" ||
		shotName(r.Header.Get(nameHeader), "png", time.Now()) != "Screenshot 1+2 50%.png" {
		t.Fatalf("request %v", r.Header)
	}
	answer = http.StatusConflict
	mu.Unlock()
	found := false
	for _, a := range auths() {
		found = found || a == "/api/shots/in Bearer "+out
	}
	if !found {
		t.Fatalf("auths %v", auths())
	}
	if code, _ := e.srv.postShotTo(context.Background(), d, "a.png", data, "image/png"); code != http.StatusConflict {
		t.Fatalf("off: %d", code)
	}
	mu.Lock()
	answer = http.StatusNotFound
	mu.Unlock()
	if code, msg := e.srv.postShotTo(context.Background(), d, "a.png", data, "image/png"); code != 404 || !strings.Contains(msg, "newer Orbit") {
		t.Fatalf("old PC: %d %q", code, msg)
	}
	if code, msg := e.srv.postShotTo(context.Background(), config.Device{ID: "ghost", Name: "Ghost"}, "a.png", data, "image/png"); code != 0 || msg != "Couldn't reach Ghost" {
		t.Fatalf("unknown: %d %q", code, msg)
	}
}

// POST /api/shots/in: paired PCs only, perm files (ask prompts), signature sniff, 25 MB, the §29.3 settings.
func TestShotsIn(t *testing.T) {
	e := newShotEnv(t)
	in := func(remote, key string, body []byte, length int64) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://100.64.0.1:47800/api/shots/in", bytes.NewReader(body))
		r.RemoteAddr = remote
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set(nameHeader, url.QueryEscape("Screenshot 2026-11-05 013210.png"))
		r.Header.Set("X-Orbit-From-Kind", "pc")
		if length != 0 {
			r.ContentLength = length
		}
		w := httptest.NewRecorder()
		e.srv.Handler().ServeHTTP(w, r)
		return w
	}
	pngData := testPNG(t)
	w := in(tsPeer, testKey, pngData, 0)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"saved":"Screenshot 2026-11-05 013210.png"`) {
		t.Fatalf("from a PC: %d %s", w.Code, w.Body)
	}
	if b, err := os.ReadFile(filepath.Join(e.pics, "Orbit Screenshots", "Screenshot 2026-11-05 013210.png")); err != nil || !bytes.Equal(b, pngData) {
		t.Fatalf("saved: %v", err)
	}
	cards := e.srv.Cards()
	if len(cards) != 1 || cards[0].Title != "Screenshot from Peer PC" || cards[0].Icon != "monitor" || cards[0].Buttons[0].ID != "copy" ||
		!cards[0].Buttons[0].Primary || cards[0].Buttons[1].ID != "open" || cards[0].Buttons[2].ID != "show" {
		t.Fatalf("card %+v", cards)
	}
	// Copy puts it on the clipboard (privately: the real function marks it so)
	e.mu.Lock()
	before := len(e.clips)
	e.mu.Unlock()
	e.srv.cardClicked(cards[0].ID, "copy")
	e.mu.Lock()
	if len(e.clips) != before+1 || !bytes.Equal(e.clips[len(e.clips)-1], pngData) {
		t.Fatalf("copy: %d clips", len(e.clips))
	}
	e.mu.Unlock()
	// a phone, and this PC itself, use their own routes
	r := e.phoneReq("POST", "/api/shots/in", bytes.NewReader(pngData))
	pw := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(pw, r)
	if pw.Code != 403 {
		t.Fatalf("phone: %d", pw.Code)
	}
	if w := e.req("POST", "/api/shots/in", local, "session", string(pngData)); w.Code != 403 {
		t.Fatalf("local: %d", w.Code)
	}
	if w := in(tsPeer, "wrong-token-0123456789abcdefghijklmnop", pngData, 0); w.Code != 401 {
		t.Fatalf("bad token: %d", w.Code)
	}
	// not an image, too large
	if w := in(tsPeer, testKey, []byte("GIF89a not this"), 0); w.Code != 415 {
		t.Fatalf("gif: %d", w.Code)
	}
	if w := in(tsPeer, testKey, pngData, maxShot+1); w.Code != 413 {
		t.Fatalf("26 MB: %d", w.Code)
	}
	// a real screenshot is far over the 64 KB API body cap: the route gets the 25 MB one (like /api/phone/screenshot)
	big := append(append([]byte{}, pngData...), make([]byte, 2<<20)...)
	if w := in(tsPeer, testKey, big, 0); w.Code != 200 {
		t.Fatalf("2 MB: %d %s", w.Code, w.Body)
	}
	// permission: deny, then ask (refused, allowed)
	oldC := auth.Consent
	allow, asked := false, 0
	auth.Consent = func(peer, perm, detail string) (bool, bool) { asked++; return allow, false }
	t.Cleanup(func() { auth.Consent = oldC })
	e.setPerm("peer1", auth.PermFiles, auth.Deny)
	if w := in(tsPeer, testKey, pngData, 0); w.Code != 403 || asked != 0 {
		t.Fatalf("deny: %d asked %d", w.Code, asked)
	}
	e.setPerm("peer1", auth.PermFiles, auth.Ask)
	if w := in(tsPeer, testKey, pngData, 0); w.Code != 403 || asked != 1 {
		t.Fatalf("ask, refused: %d asked %d", w.Code, asked)
	}
	allow = true
	if w := in(tsPeer, testKey, pngData, 0); w.Code != 200 || asked != 2 {
		t.Fatalf("ask, allowed: %d asked %d", w.Code, asked)
	}
	// off on this PC: 409 (the sender shows "Off on <PC>")
	e.cfg.Update(func(c *config.Config) error { c.Screenshots.Off = true; return nil })
	if w := in(tsPeer, testKey, pngData, 0); w.Code != 409 {
		t.Fatalf("off: %d", w.Code)
	}
}

// The clipboard writes of received screenshots are private ones (not in clipboard history or sync).
func TestShotCopyPrivate(t *testing.T) {
	if reflect.ValueOf(shotClipboard).Pointer() != reflect.ValueOf(platform.SetClipboardImagePrivate).Pointer() {
		t.Fatal("received screenshots go on the clipboard as normal clips")
	}
}

// phone_shot: a phone's screenshot to another phone through this PC (PROTOCOL 31.4).
func TestPhoneShotRelay(t *testing.T) {
	e := newEnv(t, nil)
	e.phone(t, "ph1")
	e.phone(t, "ph2")
	post := func(from, to, typ string) int {
		m, _ := json.Marshal(model.Msg{ID: fmt.Sprint("m", time.Now().UnixNano()), Type: typ, To: to, From: "spoofed", RelayedBy: "x",
			Body: body(map[string]any{"name": "Screenshot.png", "size": 10, "sha256": "ab", "mime": "image/png"})})
		if from == "pc" {
			return e.req("POST", "/api/msg", tsPeer, testKey, string(m)).Code
		}
		return e.asPhone(t, from, "POST", "/api/msg", string(m)).Code
	}
	if code := post("ph1", "ph2", model.MsgPhoneShot); code != 200 {
		t.Fatalf("ph1 → ph2: %d", code)
	}
	e.srv.bg.Wait()
	var got *model.Msg
	for _, m := range e.inbox(t, "ph2") {
		if m.Type == model.MsgPhoneShot {
			got = &m
		}
	}
	if got == nil || got.From != "ph1" || got.Origin != model.OriginRemote || got.RelayedBy != "" {
		t.Fatalf("ph2 got %+v", got)
	}
	for _, c := range []struct{ from, to string }{{"ph1", "*"}, {"ph1", "ph1"}, {"ph1", "peer1"}, {"ph1", "self1"}} {
		if code := post(c.from, c.to, model.MsgPhoneShot); code != 400 {
			t.Errorf("%s → %s: %d", c.from, c.to, code)
		}
	}
	if code := post("pc", "ph2", model.MsgPhoneShot); code != 403 {
		t.Errorf("from a PC: %d", code)
	}
	e.setPerm("ph1", auth.PermFiles, auth.Deny)
	if code := post("ph1", "ph2", model.MsgPhoneShot); code != 403 {
		t.Errorf("files denied: %d", code)
	}
	if code := post("ph2", "ph1", model.MsgMediaLink); code != 403 {
		t.Errorf("media_link from a phone: %d", code)
	}
}
