// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/config"
	"orbit/internal/platform"
	"orbit/internal/registry"
	"orbit/internal/tailscale"
)

// setupStatus is a tailnet: this PC (100.64.0.1), the paired peer PC, an Android phone, an offline iPhone and a
// Linux box.
func setupStatus(backend string) *tailscale.Status {
	return &tailscale.Status{BackendState: backend, SelfLogin: testLogin, Tailnet: "example.org",
		Self: tailscale.Node{ID: "nSelf", HostName: "desk", DNSName: "desk.example.ts.net", OS: "windows", UserID: 1,
			IPs: []string{"100.64.0.1"}, IPv4: "100.64.0.1", Online: true},
		Peers: []tailscale.Node{
			{ID: "nPixel", HostName: "pixel-9", DNSName: "pixel-9.example.ts.net", OS: "android", IPs: []string{"100.64.5.5"}, IPv4: "100.64.5.5", Online: true},
			{ID: "nIphone", HostName: "iphone", DNSName: "iphone.example.ts.net", OS: "iOS", IPs: []string{"100.64.5.6"}, IPv4: "100.64.5.6"},
			{ID: "nPeer", HostName: "peer", OS: "windows", IPs: []string{"100.64.1.2"}, IPv4: "100.64.1.2", Online: true},
			{ID: "nBox", HostName: "box", OS: "linux", IPs: []string{"100.64.7.7"}, IPv4: "100.64.7.7", Online: true},
		}}
}

type setupStubs struct {
	mu        sync.Mutex
	backend   string
	cli       string
	stErr     error
	calls     []string
	health    []string
	openErr   error
	autostart []bool
	opened    []string
}

func (st *setupStubs) did(s string) {
	st.mu.Lock()
	st.calls = append(st.calls, s)
	st.mu.Unlock()
}

func (st *setupStubs) got() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]string(nil), st.calls...)
}

func setupEnv(t *testing.T, stubs *setupStubs, mod func(*Options)) *env {
	return newEnv(t, func(o *Options, _ *registry.Options) {
		o.Setup = SetupHooks{
			TailscaleCLI: func() string { return stubs.cli },
			TailscaleStatus: func(context.Context) (*tailscale.Status, error) {
				stubs.mu.Lock()
				defer stubs.mu.Unlock()
				if stubs.stErr != nil {
					return nil, stubs.stErr
				}
				return setupStatus(stubs.backend), nil
			},
			TailscalePing: func(_ context.Context, ip netip.Addr) (tailscale.Pong, error) {
				switch ip.String() {
				case "100.64.5.5":
					return tailscale.Pong{IP: ip.String(), Direct: true, Via: "192.168.1.20:41641", Time: 12 * time.Millisecond}, nil
				case "100.64.1.2":
					return tailscale.Pong{IP: ip.String(), Via: "DERP(fra)", Time: 84 * time.Millisecond}, nil
				}
				return tailscale.Pong{}, errors.New(`tailscale ping: ping "` + ip.String() + `" timed out`)
			},
			TailscaleLogin: func(open func(string) error) error {
				stubs.did("login")
				return open("https://login.tailscale.com/a/abc")
			},
			OpenTailscale: func() error { stubs.did("open"); return stubs.openErr },
			Firewall:      func(port int) (string, string) { return "bad", "no rule" },
			FirewallFix:   "firewall.allow",
			FixFirewall:   func(port int) error { stubs.did("firewall:" + itoa(port)); return nil },
			Health: func(_ context.Context, hp string) error {
				stubs.mu.Lock()
				stubs.health = append(stubs.health, hp)
				stubs.mu.Unlock()
				return nil
			},
		}
		o.OSPerms = func() []platform.OSPerm {
			return []platform.OSPerm{{ID: "accessibility", Label: "Accessibility", Granted: true}, {ID: "screen", Label: "Screen Recording"}}
		}
		o.OpenOSPerm = func(id string) error { stubs.did("os:" + id); return nil }
		o.SetAutostart = func(on bool) error {
			stubs.mu.Lock()
			stubs.autostart = append(stubs.autostart, on)
			stubs.mu.Unlock()
			return nil
		}
		if mod != nil {
			mod(o)
		}
	})
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func checksOf(t *testing.T, w *httptest.ResponseRecorder) map[string]setupCheck {
	t.Helper()
	var out struct {
		Platform string
		OK       *bool
		Checks   []setupCheck
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	m := map[string]setupCheck{}
	for _, c := range out.Checks {
		m[c.ID] = c
	}
	return m
}

func TestSetupChecks(t *testing.T) {
	stubs := &setupStubs{backend: "Running", cli: "/usr/bin/tailscale"}
	e := setupEnv(t, stubs, nil)
	w := e.req("GET", "/api/setup", local, "session", "")
	var raw struct {
		Platform string
		Checks   []setupCheck
	}
	json.Unmarshal(w.Body.Bytes(), &raw)
	if raw.Platform != "linux" && raw.Platform != "windows" && raw.Platform != "darwin" {
		t.Fatalf("platform %q", raw.Platform)
	}
	var ids []string
	for _, c := range raw.Checks {
		ids = append(ids, c.ID)
	}
	want := "tailscale.installed tailscale.running tailscale.login tailscale.address firewall listen.tailscale lan os.accessibility os.screen autostart phone.paired"
	if strings.Join(ids, " ") != want {
		t.Fatalf("ids %v", ids)
	}
	c := checksOf(t, w)
	exp := map[string]string{"tailscale.installed": "ok", "tailscale.running": "ok", "tailscale.login": "ok",
		"tailscale.address": "ok", "firewall": "bad", "listen.tailscale": "ok", "os.accessibility": "ok", "os.screen": "bad",
		"autostart": "warn", "phone.paired": "bad"}
	for id, s := range exp {
		if c[id].State != s {
			t.Errorf("%s = %s (%s), want %s", id, c[id].State, c[id].Detail, s)
		}
	}
	if d := c["tailscale.login"].Detail; d != testLogin+" · example.org" {
		t.Errorf("login detail %q", d)
	}
	if d := c["tailscale.address"].Detail; d != "100.64.0.1 · desk.example.ts.net" {
		t.Errorf("address detail %q", d)
	}
	if f := c["firewall"].Fix; f == nil || f.ID != "firewall.allow" {
		t.Errorf("firewall fix %+v", f)
	}
	if f := c["os.screen"].Fix; f == nil || f.ID != "os.screen" || c["os.accessibility"].Fix != nil {
		t.Errorf("os fixes %+v", c["os.screen"])
	}
	if f := c["autostart"].Fix; f == nil || f.ID != "autostart.on" {
		t.Errorf("autostart fix %+v", f)
	}
	if !c["lan"].Optional || c["lan"].Group != "network" || c["tailscale.address"].Group != "tailscale" || c["os.screen"].Group != "permissions" || c["phone.paired"].Group != "phone" {
		t.Errorf("groups/optional %+v", c["lan"])
	}
	if len(stubs.health) != 1 || stubs.health[0] != "100.64.0.1:47800" {
		t.Errorf("health probes %v", stubs.health)
	}
	// cached for 5 s: a second GET doesn't probe again
	e.req("GET", "/api/setup", local, "session", "")
	if len(stubs.health) != 1 {
		t.Errorf("not cached: %v", stubs.health)
	}
	// a paired phone turns phone.paired green
	e.pair(t, "ph1", "phone", "100.64.5.6")
	if c := checksOf(t, e.req("GET", "/api/setup", local, "session", "")); c["phone.paired"].State != "ok" || c["phone.paired"].Detail != "Dev ph1" {
		t.Errorf("phone.paired %+v", c["phone.paired"])
	}
	// devices can't see it
	if w := e.req("GET", "/api/setup", tsPeer, testKey, ""); w.Code != 403 {
		t.Errorf("from a device: %d", w.Code)
	}

	// signed out
	stubs2 := &setupStubs{backend: "NeedsLogin", cli: "/usr/bin/tailscale"}
	c = checksOf(t, setupEnv(t, stubs2, nil).req("GET", "/api/setup", local, "session", ""))
	if c["tailscale.running"].State != "warn" || c["tailscale.login"].State != "bad" || c["tailscale.login"].Fix.ID != "tailscale.login" ||
		c["tailscale.address"].State != "unknown" {
		t.Errorf("needs login: %+v / %+v / %+v", c["tailscale.running"], c["tailscale.login"], c["tailscale.address"])
	}
	// not running
	stubs3 := &setupStubs{cli: "/usr/bin/tailscale", stErr: errors.New("failed to connect to local tailscaled")}
	c = checksOf(t, setupEnv(t, stubs3, nil).req("GET", "/api/setup", local, "session", ""))
	if c["tailscale.running"].State != "bad" || c["tailscale.running"].Fix.ID != "tailscale.open" || c["listen.tailscale"].State != "unknown" {
		t.Errorf("not running: %+v / %+v", c["tailscale.running"], c["listen.tailscale"])
	}
	// not installed
	stubs4 := &setupStubs{stErr: tailscale.ErrNotFound}
	c = checksOf(t, setupEnv(t, stubs4, nil).req("GET", "/api/setup", local, "session", ""))
	if c["tailscale.installed"].State != "bad" || c["tailscale.installed"].Fix.ID != "tailscale.install" || c["tailscale.running"].State != "unknown" {
		t.Errorf("not installed: %+v", c["tailscale.installed"])
	}
}

func TestSetupFixes(t *testing.T) {
	stubs := &setupStubs{backend: "Running", cli: "/usr/bin/tailscale"}
	e := setupEnv(t, stubs, nil)
	for _, f := range []string{"tailscale.install", "tailscale.open", "tailscale.login", "firewall.allow", "os.screen", "autostart.on", "lan.on"} {
		w := e.req("POST", "/api/setup/fix/"+f, local, "session", "{}")
		var out struct {
			OK     bool
			Checks []setupCheck
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.OK || len(out.Checks) == 0 {
			t.Fatalf("%s: %d %s", f, w.Code, w.Body)
		}
	}
	if got := strings.Join(stubs.got(), ","); got != "open,login,firewall:47800,os:screen" {
		t.Errorf("calls %s", got)
	}
	if op := e.desk.opened; len(op) != 2 || op[0] != "https://tailscale.com/download" || op[1] != "https://login.tailscale.com/a/abc" {
		t.Errorf("opened %v", op)
	}
	cfg := e.cfg.Get()
	if len(stubs.autostart) != 1 || !stubs.autostart[0] || !cfg.Autostart || !cfg.LAN.Enabled {
		t.Errorf("autostart %v %v lan %v", stubs.autostart, cfg.Autostart, cfg.LAN.Enabled)
	}
	for _, f := range []string{"nope", "firewall.open", "os.nope"} {
		w := e.req("POST", "/api/setup/fix/"+f, local, "session", "{}")
		var out struct {
			OK    *bool
			Error string
		}
		if w.Code != 404 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.OK == nil || *out.OK || out.Error == "" {
			t.Errorf("%s: %d %s", f, w.Code, w.Body)
		}
	}
	stubs.openErr = errors.New("tailscale-ipn.exe not found")
	if w := e.req("POST", "/api/setup/fix/tailscale.open", local, "session", "{}"); w.Code != 500 || !strings.Contains(w.Body.String(), `"ok":false`) {
		t.Errorf("failing fix: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/setup/fix/autostart.on", tsPeer, testKey, "{}"); w.Code != 403 {
		t.Errorf("from a device: %d", w.Code)
	}
}

func TestPairTailnetList(t *testing.T) {
	stubs := &setupStubs{backend: "Running", cli: "/usr/bin/tailscale"}
	e := setupEnv(t, stubs, nil)
	e.pair(t, "ph1", "phone", "100.64.5.6")
	w := e.req("GET", "/api/pair/tailnet", local, "session", "")
	var out struct{ Phones []tailnetPhone }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Phones) != 2 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	a, b := out.Phones[0], out.Phones[1]
	if a != (tailnetPhone{Name: "pixel-9", Host: "pixel-9.example.ts.net", IP: "100.64.5.5", OS: "android", Online: true}) ||
		b != (tailnetPhone{Name: "iphone", Host: "iphone.example.ts.net", IP: "100.64.5.6", OS: "iOS", Paired: true}) {
		t.Fatalf("phones %+v", out.Phones)
	}
	if w := e.req("GET", "/api/pair/tailnet", tsPeer, testKey, ""); w.Code != 403 {
		t.Errorf("from a device: %d", w.Code)
	}
}

func TestPairTailnetOffer(t *testing.T) {
	var mu sync.Mutex
	answer := http.StatusAccepted
	var got []byte
	phone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method != "POST" || r.URL.Path != pairOfferPath || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(400)
			return
		}
		got, _ = io.ReadAll(r.Body)
		w.WriteHeader(answer)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer phone.Close()
	dead, _ := net.Listen("tcp4", "127.0.0.1:0") // closed at once: nothing answers there
	deadAddr := dead.Addr().String()
	dead.Close()
	offerTo := ""
	stubs := &setupStubs{backend: "Running", cli: "/usr/bin/tailscale"}
	e := setupEnv(t, stubs, func(o *Options) {
		o.Setup.PairOfferURL = func(ip string) string {
			offerTo = ip
			if ip == "100.64.5.6" { // the offline iPhone: nothing listens
				return "http://" + deadAddr + pairOfferPath
			}
			return phone.URL + pairOfferPath
		}
	})
	for _, body := range []string{`{"ip":"100.64.1.2"}`, `{"ip":"100.64.7.7"}`, `{"ip":"8.8.8.8"}`, `{"ip":"nope"}`, `{"ip":"100.64.0.1"}`} {
		if w := e.req("POST", "/api/pair/tailnet", local, "session", body); w.Code != 400 {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if offerTo != "" {
		t.Fatalf("offered to a non-phone %s", offerTo)
	}
	w := e.req("POST", "/api/pair/tailnet", local, "session", `{"ip":"100.64.5.5"}`)
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"ok":true}` || offerTo != "100.64.5.5" {
		t.Fatalf("offer: %d %s → %s", w.Code, w.Body, offerTo)
	}
	var offer struct {
		V    int
		URI  string
		Name string
		Kind string
	}
	mu.Lock()
	err := json.Unmarshal(got, &offer)
	mu.Unlock()
	if err != nil || offer.V != 1 || offer.Name != "Desk" || offer.Kind != "pc" ||
		!strings.HasPrefix(offer.URI, "orbit://pair?v=3&id=self1&name=Desk&host=100.64.0.1&port=47800&code=") {
		t.Fatalf("offer body %s", got)
	}
	u, _ := url.Parse(offer.URI)
	code := u.Query().Get("code")
	// the phone answers with the normal POST /api/pair from its own address
	if w := e.req("POST", "/api/pair", "100.64.5.5:40000", "", pairBody(code, "android-9", "phone")); w.Code != 200 {
		t.Fatalf("pair with the offered code: %d %s", w.Code, w.Body)
	}
	if _, ok := e.cfg.Get().Device("android-9"); !ok {
		t.Fatal("not paired")
	}
	// now listed as paired
	var out struct{ Phones []tailnetPhone }
	json.Unmarshal(e.req("GET", "/api/pair/tailnet", local, "session", "").Body.Bytes(), &out)
	if len(out.Phones) != 2 || !out.Phones[0].Paired {
		t.Errorf("after pairing %+v", out.Phones)
	}

	// an active QR code with time left is offered as is (the QR keeps working)
	qr := codeOf(t, e)
	e.req("POST", "/api/pair/tailnet", local, "session", `{"ip":"100.64.5.5"}`)
	mu.Lock()
	json.Unmarshal(got, &offer)
	mu.Unlock()
	if u, _ := url.Parse(offer.URI); u.Query().Get("code") != qr {
		t.Errorf("QR code replaced: %s vs %s", offer.URI, qr)
	}

	mu.Lock()
	answer = http.StatusConflict
	mu.Unlock()
	if w := e.req("POST", "/api/pair/tailnet", local, "session", `{"ip":"100.64.5.5"}`); w.Code != 409 || errorOf(t, w) != "busy" {
		t.Errorf("busy: %d %s", w.Code, w.Body)
	}
	mu.Lock()
	answer = http.StatusTooManyRequests
	mu.Unlock()
	if w := e.req("POST", "/api/pair/tailnet", local, "session", `{"ip":"100.64.5.5"}`); w.Code != 502 || errorOf(t, w) != errNoOrbitPhone {
		t.Errorf("ignored: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/pair/tailnet", local, "session", `{"ip":"100.64.5.6"}`); w.Code != 502 || errorOf(t, w) != errNoOrbitPhone {
		t.Errorf("no answer: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/pair/tailnet", tsPeer, testKey, `{"ip":"100.64.5.5"}`); w.Code != 403 {
		t.Errorf("from a device: %d", w.Code)
	}
}

// codeOf makes a QR pairing code (POST /api/pair/code needs this PC's Tailscale address from the registry, so
// it is made directly).
func codeOf(t *testing.T, e *env) string {
	t.Helper()
	c, _ := e.srv.newPairCode("qr")
	return c
}

func TestSetupConnectionTest(t *testing.T) {
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/ping" {
			w.Write([]byte(`{"app":"orbit","proto":1,"id":"peer1","name":"Peer PC"}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer agent.Close()
	stubs := &setupStubs{backend: "Running", cli: "/usr/bin/tailscale"}
	e := setupEnv(t, stubs, func(o *Options) {
		d := &net.Dialer{}
		o.Client = &http.Client{Transport: &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr == "100.64.1.2:17800" {
				return d.DialContext(ctx, network, agent.Listener.Addr().String())
			}
			return nil, errors.New("unreachable")
		}}}
	})
	e.pair(t, "ph1", "phone", "100.64.5.6") // the offline iPhone, paired
	if _, err := e.cfg.Update(func(c *config.Config) error {
		c.Devices = append(c.Devices, config.Device{ID: "lan1", Name: "Home phone", Kind: "phone"}) // paired over the LAN only
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	w := e.req("POST", "/api/setup/test", local, "session", "{}")
	if time.Since(start) > 8*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
	var out struct{ Results []setupResult }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("test: %d %s", w.Code, w.Body)
	}
	by := map[string]setupResult{}
	for _, r := range out.Results {
		by[r.IP+"/"+r.Name] = r
	}
	if len(out.Results) != 4 {
		t.Fatalf("results %s", w.Body)
	}
	pc := by["100.64.1.2/Peer PC"]
	if !pc.OK || pc.Kind != "pc" || !pc.Paired || pc.ID != "peer1" || pc.Via != "relay" || pc.MS == nil || *pc.MS != 84 {
		t.Errorf("pc %+v", pc)
	}
	px := by["100.64.5.5/pixel-9"]
	if !px.OK || px.Kind != "phone" || px.Paired || px.ID != "" || px.Via != "direct" || *px.MS != 12 {
		t.Errorf("pixel %+v", px)
	}
	ip := by["100.64.5.6/Dev ph1"]
	if ip.OK || !ip.Paired || ip.Error != "not reachable" {
		t.Errorf("iphone %+v", ip)
	}
	if l := by["/Home phone"]; l.OK || l.Error == "" {
		t.Errorf("lan-only %+v", l)
	}
	if !strings.Contains(w.Body.String(), `"via":"direct"`) || strings.Contains(w.Body.String(), `"port"`) {
		t.Errorf("json %s", w.Body)
	}
}
