// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/registry"
	"orbit/internal/tailscale"
)

// pairEnv is an env whose Tailscale shows this PC at 100.64.0.1 (pairing codes need it) with a settable clock.
func pairEnv(t *testing.T, now *time.Time, mod func(*Options, *registry.Options)) *env {
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return *now }
	e := newEnv(t, func(o *Options, r *registry.Options) {
		o.Now, r.Now = clock, clock
		r.Tailscale = func(context.Context) (*tailscale.Status, error) {
			return &tailscale.Status{SelfLogin: testLogin, Self: tailscale.Node{UserID: 1, IPs: []string{"100.64.0.1"},
				IPv4: "100.64.0.1"}}, nil
		}
		if mod != nil {
			mod(o, r)
		}
	})
	e.reg.RefreshNow(context.Background())
	return e
}

func (e *env) newCode(t *testing.T) string {
	t.Helper()
	w := e.req("POST", "/api/pair/code", local, "session", "")
	var c struct{ Code, Display, URI string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil || len(c.Code) != 8 || c.Display != c.Code[:4]+"-"+c.Code[4:] ||
		!strings.Contains(c.URI, "&code="+c.Code) || !strings.HasPrefix(c.URI, "orbit://pair?v=3&id=self1&name=Desk&host=100.64.0.1&port=47800") {
		t.Fatalf("code: %d %s", w.Code, w.Body)
	}
	return c.Code
}

func pairBody(code, id, kind string) string {
	b, _ := json.Marshal(pairRequest{Code: code, ID: id, Name: "Pixel 8", Kind: kind, OS: "android"})
	return string(b)
}

func TestPairPhone(t *testing.T) {
	now := t0()
	e := pairEnv(t, &now, nil)
	const ip = "100.64.5.5:1"
	code := e.newCode(t)

	// loopback can't pair; a wrong code doesn't burn a good one before 5 tries
	if w := e.req("POST", "/api/pair", local, "", pairBody(code, "android-1", "phone")); w.Code != 403 {
		t.Fatalf("pair over loopback: %d", w.Code)
	}
	if w := e.req("POST", "/api/pair", ip, "", pairBody("WRONGCOD", "android-1", "phone")); w.Code != 401 {
		t.Fatalf("wrong code: %d", w.Code)
	}
	// typed codes are normalized (lower case, dash, O → 0, I/L → 1)
	typed := strings.ToLower(code[:4] + "-" + code[4:])
	w := e.req("POST", "/api/pair", ip, "", pairBody(typed, "android-1", "phone"))
	var pr pairResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &pr) != nil || pr.AgentID != "self1" || pr.AgentName != "Desk" ||
		len(pr.Token) != 43 {
		t.Fatalf("pair: %d %s", w.Code, w.Body)
	}
	d, ok := e.cfg.Get().Device("android-1")
	if !ok || d.NodeID != testNode("100.64.5.5") || d.TokenHash != auth.HashToken(pr.Token) || d.OutToken != "" ||
		d.Perms[auth.PermScreenView] != auth.Ask || d.Perms[auth.PermRelay] != auth.Deny || d.Perms[auth.PermPower] != auth.Allow {
		t.Fatalf("record %+v", d)
	}
	if ti := e.desk.titles(); len(ti) != 1 || ti[0] != "Pixel 8: Paired" {
		t.Fatalf("toast %v", ti)
	}
	if w := e.req("GET", "/api/status", ip, pr.Token, ""); w.Code != 200 {
		t.Fatalf("new token: %d", w.Code)
	}
	// single use
	if w := e.req("POST", "/api/pair", "100.64.5.6:1", "", pairBody(code, "android-2", "phone")); w.Code != 401 {
		t.Fatalf("code reused: %d", w.Code)
	}
	// expiry after 5 min
	code = e.newCode(t)
	now = now.Add(5*time.Minute + time.Second)
	if w := e.req("POST", "/api/pair", "100.64.5.6:1", "", pairBody(code, "android-2", "phone")); w.Code != 401 {
		t.Fatalf("expired code: %d", w.Code)
	}
	// 5 wrong tries from one address lock that address out, not the code; 20 from anywhere burn it
	code = e.newCode(t)
	for range 5 {
		e.req("POST", "/api/pair", "100.64.6.1:1", "", pairBody("AAAAAAAA", "android-2", "phone"))
	}
	now = now.Add(time.Minute) // past the per-IP rate limit
	if w := e.req("POST", "/api/pair", "100.64.6.1:1", "", pairBody(code, "android-2", "phone")); w.Code != 401 {
		t.Fatalf("right code from a locked-out address: %d", w.Code)
	}
	if w := e.req("POST", "/api/pair", "100.64.5.6:1", "", pairBody(code, "android-2", "phone")); w.Code != 200 {
		t.Fatalf("code after another address's 5 wrong tries: %d %s", w.Code, w.Body)
	}
	code = e.newCode(t)
	for i := range codeTriesAll {
		e.req("POST", "/api/pair", fmt.Sprintf("100.64.9.%d:1", i+1), "", pairBody("AAAAAAAA", "android-4", "phone"))
	}
	if w := e.req("POST", "/api/pair", "100.64.5.7:1", "", pairBody(code, "android-4", "phone")); w.Code != 401 {
		t.Fatalf("code after %d wrong tries: %d", codeTriesAll, w.Code)
	}
	// 5 attempts per minute and IP
	code = e.newCode(t)
	for range 5 {
		e.req("POST", "/api/pair", "100.64.7.7:1", "", `{}`)
	}
	if w := e.req("POST", "/api/pair", "100.64.7.7:1", "", pairBody(code, "android-3", "phone")); w.Code != 429 {
		t.Fatalf("rate limit: %d", w.Code)
	}
	now = now.Add(time.Minute)
	if w := e.req("POST", "/api/pair", "100.64.7.7:1", "", pairBody(code, "android-3", "phone")); w.Code != 200 {
		t.Fatalf("after a minute: %d %s", w.Code, w.Body)
	}
	// a phone can't hand us a token; a bad id is refused before the code is used
	code = e.newCode(t)
	b, _ := json.Marshal(pairRequest{Code: code, ID: "x", Name: "x", Kind: "phone", Token: auth.NewToken()})
	if w := e.req("POST", "/api/pair", "100.64.8.8:1", "", string(b)); w.Code != 400 {
		t.Fatalf("phone with token: %d", w.Code)
	}
	if w := e.req("POST", "/api/pair", "100.64.8.8:1", "", pairBody(code, "self1", "phone")); w.Code != 400 {
		t.Fatalf("our own id: %d", w.Code)
	}
	// re-pairing the same node replaces its old record (and its old token stops working)
	if w := e.req("POST", "/api/pair", ip, "", pairBody(code, "android-1b", "phone")); w.Code != 200 {
		t.Fatalf("re-pair: %d %s", w.Code, w.Body)
	}
	if _, ok := e.cfg.Get().Device("android-1"); ok {
		t.Fatal("old record kept")
	}
	if w := e.req("GET", "/api/status", ip, pr.Token, ""); w.Code != 401 {
		t.Fatalf("old token: %d", w.Code)
	}
}

func TestPairLimit(t *testing.T) {
	now := t0()
	e := pairEnv(t, &now, nil)
	e.cfg.Update(func(c *config.Config) error {
		for len(c.Devices) < config.MaxDevices {
			c.Devices = append(c.Devices, config.Device{ID: "d" + config.RandomHex(2), Kind: "phone", NodeID: config.RandomHex(4)})
		}
		return nil
	})
	if w := e.req("POST", "/api/pair", "100.64.5.5:1", "", pairBody(e.newCode(t), "android-1", "phone")); w.Code != 409 {
		t.Fatalf("33rd device: %d %s", w.Code, w.Body)
	}
}

// TestPairAgentsMutual: PC B pairs with PC A by A's code; both end up with a record and a token for the other.
func TestPairAgentsMutual(t *testing.T) {
	nowA, nowB := t0(), t0()
	a := pairEnv(t, &nowA, nil)
	// A's handler as seen from B: the request comes from B's tailnet address 100.64.0.2
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "100.64.0.2:5555"
		a.srv.Handler().ServeHTTP(w, r)
	}))
	defer srvA.Close()
	_, ps, _ := net.SplitHostPort(srvA.Listener.Addr().String())
	portN, _ := strconv.Atoi(ps)
	// A lives at the tailnet address 100.64.0.3; the dialer takes B there (the test server on loopback)
	dial := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if strings.HasPrefix(addr, "100.64.0.3:") {
			addr = srvA.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}}
	b := pairEnv(t, &nowB, func(o *Options, r *registry.Options) {
		r.AgentPort = portN
		o.Client, r.Client = dial, dial
		r.Tailscale = func(context.Context) (*tailscale.Status, error) {
			return &tailscale.Status{SelfLogin: testLogin, Self: tailscale.Node{UserID: 1, IPs: []string{"100.64.0.2"}},
				Peers: []tailscale.Node{{ID: "a", HostName: "desk", IPs: []string{"100.64.0.3"}, IPv4: "100.64.0.3", Online: true, UserID: 1}}}, nil
		}
	})
	// both fixtures start as "self1": B gets its own identity, then discovers A at 127.0.0.1
	b.cfg.Update(func(c *config.Config) error { c.ID, c.Name = "selfB", "Laptop B"; return nil })
	b.reg.RefreshNow(context.Background())
	var agents struct{ Agents []registry.Found }
	json.Unmarshal(b.req("GET", "/api/pair/agents", local, "session", "").Body.Bytes(), &agents)
	if len(agents.Agents) != 1 || agents.Agents[0].ID != "self1" {
		t.Fatalf("B sees %+v", agents)
	}
	code := a.newCode(t)
	if w := b.req("POST", "/api/pair/agent", local, "session", `{"id":"self1","code":"WRONG000"}`); w.Code != 401 {
		t.Fatalf("wrong code: %d %s", w.Code, w.Body)
	}
	w := b.req("POST", "/api/pair/agent", local, "session", `{"id":"self1","code":"`+code+`"}`)
	if w.Code != 200 {
		t.Fatalf("pair agent: %d %s", w.Code, w.Body)
	}
	recA, ok := b.cfg.Get().Device("self1")  // B's record of A
	recB, ok2 := a.cfg.Get().Device("selfB") // A's record of B
	if !ok || !ok2 || recA.OutToken == "" || recB.OutToken == "" || recA.NodeID != testNode("100.64.0.3") ||
		recB.NodeID != testNode("100.64.0.2") || !recA.Agent() || !recB.Agent() {
		t.Fatalf("records %+v / %+v", recA, recB)
	}
	// each holds the other's token: B's outgoing token is what A stored the hash of, and vice versa
	outB, _ := b.srv.unprotect(recA.OutToken)
	outA, _ := a.srv.unprotect(recB.OutToken)
	if auth.HashToken(outB) != recB.TokenHash || auth.HashToken(outA) != recA.TokenHash {
		t.Fatal("tokens don't match the hashes")
	}
	// B now polls A with its token
	b.reg.RefreshNow(context.Background())
	if d, ok := b.reg.Device("self1"); !ok || !d.Online || d.Note == keyMismatch {
		t.Fatalf("A from B after pairing: %+v", d)
	}
	// the dashboard never sees tokens
	if body := b.req("GET", "/api/paired", local, "session", "").Body.String(); strings.Contains(body, recA.OutToken) ||
		strings.Contains(body, recA.TokenHash) || !strings.Contains(body, `"mutual":true`) {
		t.Fatalf("paired list %s", body)
	}
}

func TestPairedEditAndRevoke(t *testing.T) {
	e := newEnv(t, nil)
	w := e.req("PATCH", "/api/paired/peer1", local, "session", `{"name":"Study","perms":{"power":"deny","screen_view":"ask"}}`)
	var v pairedView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Name != "Study" || v.Perms["power"] != auth.Deny {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	for _, bad := range []string{`{"perms":{"fly":"allow"}}`, `{"perms":{"power":"maybe"}}`, `{"name":""}`} {
		if w := e.req("PATCH", "/api/paired/peer1", local, "session", bad); w.Code != 400 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	if w := e.req("PATCH", "/api/paired/nope", local, "session", `{}`); w.Code != 404 {
		t.Errorf("unknown: %d", w.Code)
	}
	if w := e.req("POST", "/api/action", tsPeer, testKey, `{"action":"lock"}`); w.Code != 403 {
		t.Fatalf("power denied: %d", w.Code)
	}
	if w := e.req("DELETE", "/api/paired/peer1", local, "session", ""); w.Code != 200 {
		t.Fatalf("revoke: %d", w.Code)
	}
	if w := e.req("GET", "/api/status", tsPeer, testKey, ""); w.Code != 401 {
		t.Fatalf("revoked token: %d", w.Code)
	}
}

// TestPermsPerRoute: every route checks its permission; status needs none; "ask" prompts, and "always" sticks.
func TestPermsPerRoute(t *testing.T) {
	routes := []struct {
		perm, method, path, body string
	}{
		{auth.PermPower, "POST", "/api/action", `{"action":"lock"}`},
		{auth.PermPower, "POST", "/api/action", `{"action":"custom:steam"}`},
		{auth.PermMedia, "POST", "/api/action", `{"action":"volume_up"}`},
		{auth.PermRing, "POST", "/api/action", `{"action":"ring"}`},
		{auth.PermPower, "POST", "/api/devices/self1/action", `{"action":"sleep"}`},
		{auth.PermWake, "POST", "/api/devices/m:1/action", `{"action":"wake"}`},
		{auth.PermWake, "POST", "/api/wol", `{"mac":"aa:bb:cc:dd:ee:ff"}`},
		{auth.PermScenes, "GET", "/api/scenes", ""},
		{auth.PermNotify, "GET", "/api/notifications", ""},
		{auth.PermNotify, "POST", "/api/msg", `{"id":"m1","type":"alert","to":"self1"}`},
		{auth.PermClipboard, "POST", "/api/msg", `{"id":"m2","type":"clipboard","to":"self1"}`},
		{auth.PermFiles, "POST", "/api/msg", `{"id":"m3","type":"share","to":"self1","body":{"kind":"file"}}`},
		{auth.PermFiles, "POST", "/api/files", "x"},
		{auth.PermFiles, "GET", "/api/files/0123456789abcdef", ""},
		{auth.PermTelephony, "GET", "/api/calls", ""},
		{auth.PermTelephony, "GET", "/api/sms/android-1", ""},
		{auth.PermMedia, "GET", "/api/audio", ""},
		{auth.PermScreenView, "GET", "/api/screen/info", ""},
	}
	for _, rt := range routes {
		e := newEnv(t, nil)
		e.setPerm("peer1", rt.perm, auth.Deny)
		if w := e.req(rt.method, rt.path, tsPeer, testKey, rt.body); w.Code != 403 {
			t.Errorf("%s %s %s with %s denied: %d %s", rt.method, rt.path, rt.body, rt.perm, w.Code, w.Body)
		}
	}
	// status and the device list need no permission
	e := newEnv(t, nil)
	for _, p := range auth.AllPerms {
		e.setPerm("peer1", p, auth.Deny)
	}
	for _, p := range []string{"/api/status", "/api/devices"} {
		if w := e.req("GET", p, tsPeer, testKey, ""); w.Code != 200 {
			t.Errorf("%s with every permission denied: %d", p, w.Code)
		}
	}
	// ask → the consent hook; "always" turns it into allow
	asked := 0
	old := auth.Consent
	t.Cleanup(func() { auth.Consent = old })
	auth.Consent = func(name, perm, detail string) (bool, bool) { asked++; return asked > 1, asked > 1 }
	e.setPerm("peer1", auth.PermPower, auth.Ask)
	if w := e.req("POST", "/api/action", tsPeer, testKey, `{"action":"lock"}`); w.Code != 403 || asked != 1 {
		t.Fatalf("ask, refused: %d (asked %d)", w.Code, asked)
	}
	e.req("POST", "/api/action", tsPeer, testKey, `{"action":"lock"}`)
	if d, _ := e.cfg.Get().Device("peer1"); d.Perms[auth.PermPower] != auth.Allow || asked != 2 {
		t.Fatalf("always allow not stored: %v (asked %d)", d.Perms[auth.PermPower], asked)
	}
	e.req("POST", "/api/action", tsPeer, testKey, `{"action":"lock"}`)
	if asked != 2 {
		t.Fatal("asked again after always allow")
	}
	_ = model.ActLock
}

// A waiter only joins a consent dialog that shows the same detail: approving one request never lets a different
// one (another action, command or port) through on the same answer.
// One device can't line up dialog after dialog by naming new details: past a few, it is refused at once.
func TestConsentQueueIsCapped(t *testing.T) {
	e := newEnv(t, nil)
	e.setPerm("peer1", auth.PermPower, auth.Ask)
	shown, answer := make(chan string, 16), make(chan struct{})
	auth.Consent = func(name, perm, detail string) (bool, bool) {
		shown <- detail
		<-answer
		return true, false
	}
	d, _ := e.cfg.Get().Device("peer1")
	res := make(chan bool, 16)
	for i := range maxConsentsPerDevice {
		go func() { res <- e.srv.allowed(peerFor(d), auth.PermPower, fmt.Sprint("action-", i)) }()
	}
	for range maxConsentsPerDevice {
		select {
		case <-shown:
		case <-time.After(3 * time.Second):
			t.Fatal("no consent dialog")
		}
	}
	// One more, while those wait: no dialog, no waiting.
	done := make(chan bool, 1)
	go func() { done <- e.srv.allowed(peerFor(d), auth.PermPower, "one-too-many") }()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("allowed past the cap")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the request past the cap waited for a dialog")
	}
	close(answer)
	for range maxConsentsPerDevice {
		if !<-res {
			t.Fatal("a queued question was refused")
		}
	}
}

func TestConsentPerDetail(t *testing.T) {
	e := newEnv(t, nil)
	e.setPerm("peer1", auth.PermPower, auth.Ask)
	shown, answer := make(chan string, 4), make(chan struct{})
	auth.Consent = func(name, perm, detail string) (bool, bool) {
		shown <- detail
		<-answer
		return detail == "lock", false // the user approves the decoy only
	}
	d, _ := e.cfg.Get().Device("peer1")
	res := make(chan [2]any, 3)
	ask := func(detail string) {
		go func() { res <- [2]any{detail, e.srv.allowed(peerFor(d), auth.PermPower, detail)} }()
	}
	wait := func() string {
		select {
		case d := <-shown:
			return d
		case <-time.After(3 * time.Second):
			t.Fatal("no consent dialog")
			return ""
		}
	}
	ask("lock")
	if got := wait(); got != "lock" {
		t.Fatalf("first dialog shows %q", got)
	}
	ask("shutdown") // while the first dialog is up
	if got := wait(); got != "shutdown" {
		t.Fatalf("second dialog shows %q", got)
	}
	ask("lock") // the same detail joins the open dialog
	select {
	case d := <-shown:
		t.Fatalf("a third dialog for %q", d)
	case <-time.After(100 * time.Millisecond):
	}
	close(answer)
	for range 3 {
		select {
		case r := <-res:
			if r[1].(bool) != (r[0] == "lock") {
				t.Errorf("%v allowed = %v", r[0], r[1])
			}
		case <-time.After(3 * time.Second):
			t.Fatal("a consent call never returned")
		}
	}
}

// A code that was only offered to a phone over the tailnet pairs a phone: a device can't use it to come in as a
// PC (a PC gets "relay" and the PC-only routes), and the try doesn't burn the code for the phone. The code of the
// pairing dialog is also the one typed on another PC, so it takes a PC, with a toast that says so aloud.
func TestPairKindFollowsCodeSource(t *testing.T) {
	now := t0()
	e := pairEnv(t, &now, nil)
	const ip = "100.64.5.5:1"
	code, _ := e.srv.newPairCode("tailnet")
	if w := e.req("POST", "/api/pair", ip, "", pairBody(code, "fakepc1", "pc")); w.Code != 401 {
		t.Fatalf("phone-offer code used as a PC: %d %s", w.Code, w.Body)
	}
	if _, ok := e.cfg.Get().Device("fakepc1"); ok {
		t.Fatal("the PC was stored")
	}
	if w := e.req("POST", "/api/pair", "100.64.5.6:1", "", pairBody(code, "android-1", "phone")); w.Code != 200 {
		t.Fatalf("the phone the code was for: %d %s", w.Code, w.Body)
	}
	if d, _ := e.cfg.Get().Device("android-1"); d.Perms[auth.PermRelay] != auth.Deny {
		t.Fatalf("phone relay = %s", d.Perms[auth.PermRelay])
	}

	// The dialog's code is reused for an offer: the address it was offered to still pairs a phone only, while a PC
	// where the user typed the code pairs as a PC.
	code = e.newCode(t)
	if got := e.srv.offerCode("100.64.5.9"); got != code {
		t.Fatalf("offer code %q, want the dialog's %q", got, code)
	}
	if w := e.req("POST", "/api/pair", "100.64.5.9:1", "", pairBody(code, "fakepc2", "pc")); w.Code != 401 {
		t.Fatalf("offered address paired as a PC: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/pair", ip, "", pairBody(code, "pc2", "pc")); w.Code != 200 {
		t.Fatalf("dialog code, PC: %d %s", w.Code, w.Body)
	}
	e.desk.mu.Lock()
	last := e.desk.notes[len(e.desk.notes)-1]
	e.desk.mu.Unlock()
	if last.Title != "Paired as a PC" || last.Silent || !last.Security {
		t.Fatalf("PC pairing toast: %+v", last)
	}
}
