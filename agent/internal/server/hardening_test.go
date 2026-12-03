// SPDX-License-Identifier: GPL-3.0-or-later

package server

// Regression tests for the security and correctness review (calls, pairing, transports, OTP, media, updates).

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
	"orbit/internal/registry"
)

// ---- calls ---------------------------------------------------------------------------------------------

// A paired phone or watch can't read the live calls (numbers, contact names).
func TestCallsPCsOnly(t *testing.T) {
	e := newEnv(t, nil)
	e.telPhone(t, "android-1", "Pixel 8")
	e.callMsg(t, model.CallOffhook, t0())
	watch := e.pair(t, "watch-1", "watch", "100.64.5.9")
	phone := e.pair(t, "android-7", "phone", "100.64.5.8")
	for _, c := range []struct{ ip, tok string }{{"100.64.5.9:1", watch}, {"100.64.5.8:1", phone}} {
		if w := e.req("GET", "/api/calls", c.ip, c.tok, ""); w.Code != 403 || strings.Contains(w.Body.String(), "+1555") {
			t.Errorf("GET /api/calls as %s: %d %s", c.ip, w.Code, w.Body)
		}
	}
	if w := e.req("GET", "/api/calls", tsPeer, testKey, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "+15550100") {
		t.Errorf("paired PC: %d %s", w.Code, w.Body)
	}
	if len(e.calls(t)) != 1 {
		t.Error("local dashboard")
	}
}

// B1: "Answer on phone" clicked after the call ended (the toast stays) must not create an entry or send anything.
func TestAnswerAfterCallEnded(t *testing.T) {
	e := newEnv(t, nil)
	e.telPhone(t, "android-1", "Pixel 8")
	e.callMsg(t, model.CallRinging, t0())
	e.callMsg(t, model.CallIdle, t0().Add(time.Second))
	e.inbox(t, "android-1")
	e.srv.ToastAction("orbit:call:answer_phone:android-1")
	if e.srv.calls.get("android-1") != nil || len(e.calls(t)) != 0 {
		t.Fatalf("an entry was created: %+v", e.calls(t))
	}
	eq(t, "nothing sent", callActions(t, e.inbox(t, "android-1")), nil)
	if w := e.req("POST", "/api/calls/android-1/answer", local, testKey, ""); w.Code != 409 {
		t.Errorf("answer without a call: %d %s", w.Code, w.Body)
	}
	if err := e.srv.CallAction("android-1", "answer"); err == nil {
		t.Error("call popup answer without a call")
	}
}

// B8: once quitting, no call action goes out any more.
func TestNoCallActionsAfterQuit(t *testing.T) {
	e := newEnv(t, nil)
	e.telPhone(t, "android-1", "Pixel 8")
	e.callMsg(t, model.CallRinging, t0())
	e.srv.Shutdown(context.Background())
	if w := e.req("POST", "/api/calls/android-1/answer", local, testKey, ""); w.Code != 503 {
		t.Errorf("answer while quitting: %d %s", w.Code, w.Body)
	}
	e.callMsg(t, model.CallRinging, t0().Add(time.Second))
	if e.srv.calls.get("android-1") != nil {
		t.Error("call tracked after quit")
	}
}

// Quitting waits for in-flight home network / Bluetooth handlers like the main listener, and once bg is being
// drained no new message work is started.
func TestShutdownDrainsAltAndBG(t *testing.T) {
	e := newEnv(t, nil)
	entered, release := make(chan struct{}), make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		w.Write([]byte("ok"))
	})}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	e.srv.alt.mu.Lock()
	e.srv.alt.lan = srv
	e.srv.alt.mu.Unlock()
	got := make(chan int, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/api/msg")
		if err != nil {
			got <- 0
			return
		}
		resp.Body.Close()
		got <- resp.StatusCode
	}()
	<-entered
	stopped := make(chan struct{})
	go func() { e.srv.stopAlt(context.Background()); close(stopped) }()
	select {
	case <-stopped:
		t.Fatal("stopAlt returned while a handler was still running")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("stopAlt didn't return after the handler did")
	}
	if code := <-got; code != 200 {
		t.Errorf("in-flight request: %d", code)
	}

	if !e.srv.goBG(func() {}) {
		t.Error("goBG refused before shutdown")
	}
	e.srv.bgMu.Lock()
	e.srv.bgClosed = true
	e.srv.bgMu.Unlock()
	ran := false
	if e.srv.goBG(func() { ran = true }) || ran {
		t.Error("goBG started work while draining")
	}
	e.srv.bg.Wait()
}

// ---- pairing, local-only routes -------------------------------------------------------------------------

// S8: loopback-looking sources on the home network / Bluetooth transports never count as this PC.
func TestLocalOnlyNeedsPlainLoopback(t *testing.T) {
	e := newEnv(t, nil)
	for _, via := range []string{viaLAN, viaBT} {
		for _, path := range []string{"/api/connections", "/", "/app.js"} {
			if w := e.viaReq(via, "GET", path, "127.0.0.1:1", "", ""); w.Code != 403 {
				t.Errorf("%s %s from loopback: %d", via, path, w.Code)
			}
		}
	}
	r, _ := http.NewRequest("GET", "/", nil)
	r.RemoteAddr = local
	if !onThisPC(r) || onThisPC(r.WithContext(context.WithValue(r.Context(), viaKey{}, viaBT))) {
		t.Fatal("onThisPC")
	}
}

// ---- transports ---------------------------------------------------------------------------------------

// S5: connections are capped per source address as well as in total; refused sources never take a slot.
func TestConnLimit(t *testing.T) {
	l := newConnLimit(8, 3, lanPeer)
	addr := func(s string) net.Addr { return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(s)) }
	var rel []func()
	for i := range 3 {
		r, ok := l.take(addr("192.168.1.5:" + string(rune('1'+i))))
		if !ok {
			t.Fatalf("slot %d refused", i)
		}
		rel = append(rel, r)
	}
	if _, ok := l.take(addr("192.168.1.5:9")); ok {
		t.Fatal("4th connection from one address admitted")
	}
	for _, src := range []string{"8.8.8.8:1", "100.64.1.2:1", "127.0.0.1:1"} {
		if _, ok := l.take(addr(src)); ok {
			t.Errorf("%s admitted", src)
		}
	}
	for i := range 6 {
		if _, ok := l.take(addr(fmt.Sprintf("192.168.1.%d:1", 100+i))); ok == (i == 5) {
			t.Fatalf("other address %d: ok=%v", i, ok) // 3 + 5 = the total of 8
		}
	}
	rel[0]()
	if _, ok := l.take(addr("192.168.1.5:9")); !ok {
		t.Fatal("released slot not reusable")
	}
	if l.n != 8 || len(l.by) != 6 {
		t.Fatalf("n=%d by=%v", l.n, l.by)
	}
}

// S5: an idle home network connection that never authenticated is closed after unauthIdle; one that did stays.
func TestIdleGuardClosesUnauthenticated(t *testing.T) {
	old := unauthIdle
	unauthIdle = 50 * time.Millisecond
	t.Cleanup(func() { unauthIdle = old })
	g := &idleGuard{}
	srv := &http.Server{ConnContext: g.connContext(viaLAN), ConnState: g.connState,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if viaOf(r) != viaLAN {
				t.Error("via lost")
			}
			if r.Header.Get("X-Token") != "" {
				markAuthed(r)
			}
			w.Write([]byte("ok"))
		})}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	open := func(hdr string) bool { // one request, then: is the connection still open after 4×unauthIdle?
		c, err := net.Dial("tcp4", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n" + hdr + "\r\n"))
		br := bufio.NewReader(c)
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		c.SetReadDeadline(time.Now().Add(4 * unauthIdle))
		_, err = br.ReadByte()
		var ne net.Error
		return errors.As(err, &ne) && ne.Timeout()
	}
	if open("") {
		t.Error("unauthenticated idle connection kept")
	}
	if !open("X-Token: 1\r\n") {
		t.Error("authenticated idle connection closed")
	}
}

// S5b: a connection that keeps sending requests without ever authenticating is still closed unauthLife after it
// opened, and its refusals carry "Connection: close"; an authenticated one stays and keeps its keep-alive.
func TestUnauthenticatedLifetimeAndRefusals(t *testing.T) {
	oldI, oldL := unauthIdle, unauthLife
	unauthIdle, unauthLife = time.Hour, 150*time.Millisecond
	t.Cleanup(func() { unauthIdle, unauthLife = oldI, oldL })
	g := &idleGuard{}
	srv := &http.Server{ConnContext: g.connContext(viaLAN), ConnState: g.connState,
		Handler: refusalClose(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Token") != "" {
				markAuthed(r)
			}
			if r.URL.Path == "/x" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			w.Write([]byte("ok"))
		}))}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	dial := func() (net.Conn, *bufio.Reader) {
		c, err := net.Dial("tcp4", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c, bufio.NewReader(c)
	}
	get := func(c net.Conn, br *bufio.Reader, path, hdr string) (*http.Response, error) {
		c.SetDeadline(time.Now().Add(time.Second))
		if _, err := c.Write([]byte("GET " + path + " HTTP/1.1\r\nHost: x\r\n" + hdr + "\r\n")); err != nil {
			return nil, err
		}
		resp, err := http.ReadResponse(br, nil)
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		return resp, err
	}

	// pings every 50 ms without a token: cut off around unauthLife, well before 4×
	c, br := dial()
	start := time.Now()
	for {
		if _, err := get(c, br, "/", ""); err != nil {
			break
		}
		if time.Since(start) > 4*unauthLife {
			t.Fatal("unauthenticated pinging connection kept past its lifetime")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if d := time.Since(start); d < unauthLife-20*time.Millisecond {
		t.Errorf("closed after %v, before unauthLife", d)
	}

	// an unauthenticated refusal closes the connection at once
	c, br = dial()
	resp, err := get(c, br, "/x", "")
	if err != nil || resp.StatusCode != 403 || !resp.Close {
		t.Fatalf("refusal: %v %v", resp, err)
	}
	if _, err := get(c, br, "/", ""); err == nil {
		t.Error("connection kept after an unauthenticated refusal")
	}

	// authenticated: refusals keep the connection, and it outlives unauthLife
	c, br = dial()
	for i := 0; i < 5; i++ {
		resp, err := get(c, br, "/x", "X-Token: 1\r\n")
		if err != nil || resp.StatusCode != 403 || resp.Close {
			t.Fatalf("authenticated refusal %d: %v %v", i, resp, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Bluetooth: at most maxUnauth connections that haven't authenticated are open at once — bonded but unpaired
// devices can't fill every slot — and authenticating gives the slot back.
func TestIdleGuardCapsUnauthenticated(t *testing.T) {
	g := &idleGuard{maxUnauth: 2}
	srv := &http.Server{ConnContext: g.connContext(viaBT), ConnState: g.connState,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Token") != "" {
				markAuthed(r)
			}
			w.Write([]byte("ok"))
		})}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	dial := func() net.Conn {
		c, err := net.Dial("tcp4", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	get := func(c net.Conn, hdr string) error {
		c.SetDeadline(time.Now().Add(time.Second))
		if _, err := c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n" + hdr + "\r\n")); err != nil {
			return err
		}
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}
	waitUnauth := func(n int64) {
		for i := 0; g.unauth.Load() != n; i++ {
			if i > 200 {
				t.Fatalf("unauth = %d, want %d", g.unauth.Load(), n)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	a, b := dial(), dial()
	waitUnauth(2)
	if err := get(dial(), ""); err == nil {
		t.Fatal("a third unauthenticated connection was served")
	}
	if err := get(a, "X-Token: 1\r\n"); err != nil { // authenticates: its slot is free again
		t.Fatal(err)
	}
	waitUnauth(1)
	if err := get(dial(), ""); err != nil {
		t.Fatalf("connection after one authenticated: %v", err)
	}
	b.Close()
	if err := get(a, ""); err != nil { // authenticated stays usable
		t.Fatal(err)
	}
}

// fakePC feeds discovery packets and records the answers.
type fakePC struct {
	net.PacketConn
	in  []*net.UDPAddr
	out []string
}

func (f *fakePC) ReadFrom(b []byte) (int, net.Addr, error) {
	if len(f.in) == 0 {
		return 0, nil, net.ErrClosed
	}
	from := f.in[0]
	f.in = f.in[1:]
	return copy(b, `{"orbit":"discover","v":1}`), from, nil
}

func (f *fakePC) WriteTo(b []byte, to net.Addr) (int, error) {
	f.out = append(f.out, to.String())
	return len(b), nil
}

// S3: with two adapters (trusted Wi-Fi, untrusted cable) the listener and discovery serve the trusted one only;
// the legacy "Ethernet" entry becomes the wired network's profile name.
func TestLANServesTrustedAdaptersOnly(t *testing.T) {
	var mu sync.Mutex
	var bound []string
	nets := []platform.LANNet{lanNet("Home", "wifi", "192.168.1.20/24"), lanNet("Network 3", "ethernet", "10.0.0.5/8")}
	e := newEnv(t, func(o *Options, _ *registry.Options) {
		o.LANNets = lanNets(&mu, &nets)
		o.LANFirewall = func(int) error { return nil }
		o.Listen = func(_, addr string) (net.Listener, error) {
			bound = append(bound, addr)
			return net.Listen("tcp4", "127.0.0.1:0")
		}
	})
	defer e.srv.stopAlt(context.Background())
	e.cfg.Update(func(c *config.Config) error {
		c.LAN = config.LAN{Enabled: true, Port: 17803, Networks: []string{"Home"}}
		return nil
	})
	e.srv.syncAlt()
	ci := e.srv.connectInfo()
	if ci == nil || ci.LAN == nil || strings.Join(ci.LAN.IPs, ",") != "192.168.1.20" || strings.Join(bound, ",") != "192.168.1.20:17803" {
		t.Fatalf("connect %+v, bound %v", ci, bound)
	}
	pc := &fakePC{in: []*net.UDPAddr{{IP: net.IPv4(10, 0, 0, 9), Port: 5000}, {IP: net.IPv4(192, 168, 1, 30), Port: 5000},
		{IP: net.IPv4(192, 168, 2, 30), Port: 5000}}}
	e.srv.discovery(pc, 17803)
	if strings.Join(pc.out, ",") != "192.168.1.30:5000" {
		t.Fatalf("discovery answered %v", pc.out)
	}
	// the user's old "Ethernet" entry: the cable's network is trusted by name from now on, the Wi-Fi isn't
	e.cfg.Update(func(c *config.Config) error { c.LAN.Networks = []string{"Ethernet"}; return nil })
	bound = nil
	e.srv.syncAlt()
	if got := e.cfg.Get().LAN.Networks; strings.Join(got, ",") != "Network 3" {
		t.Fatalf("migrated %q", got)
	}
	if ci := e.srv.connectInfo(); ci == nil || strings.Join(ci.LAN.IPs, ",") != "10.0.0.5" || strings.Join(bound, ",") != "10.0.0.5:17803" {
		t.Fatalf("after migration %+v, bound %v", ci, bound)
	}
	mu.Lock()
	nets = []platform.LANNet{lanNet("Network 4", "ethernet", "10.0.0.5/8")} // another cable: not trusted
	mu.Unlock()
	e.srv.syncAlt()
	if lanInfo(e) != nil || e.srv.alt.lanErr != "not on a trusted network" {
		t.Fatalf("other wired network: %+v %q", e.srv.connectInfo(), e.srv.alt.lanErr)
	}
}

// The "Ethernet" migration is computed inside the config update: a network trusted between the LAN check's
// snapshot and its write is kept. Wired networks keyed on their GUID (no gateway, generic profile) are never
// migrated onto, and "Unidentified network" can't be trusted.
func TestEthernetMigrationKeepsConcurrentTrust(t *testing.T) {
	var e *env
	var mu sync.Mutex
	edit := false
	nets := []platform.LANNet{lanNet("Network 3", "ethernet", "10.0.0.5/8")}
	e = newEnv(t, func(o *Options, _ *registry.Options) {
		o.LANNets = func() []platform.LANNet {
			mu.Lock()
			defer mu.Unlock()
			if edit { // the user clicks "Trust this network" while the check runs
				edit = false
				e.cfg.Update(func(c *config.Config) error { c.LAN.Networks = append(c.LAN.Networks, "Cafe"); return nil })
			}
			return slices.Clone(nets)
		}
		o.LANFirewall = func(int) error { return nil }
		o.Listen = func(string, string) (net.Listener, error) { return net.Listen("tcp4", "127.0.0.1:0") }
	})
	defer e.srv.stopAlt(context.Background())
	e.cfg.Update(func(c *config.Config) error {
		c.LAN = config.LAN{Enabled: true, Port: 17805, Networks: []string{"Ethernet"}}
		return nil
	})
	mu.Lock()
	edit = true
	mu.Unlock()
	e.srv.syncAlt()
	if got := e.cfg.Get().LAN.Networks; strings.Join(got, ",") != "Cafe,Network 3" {
		t.Fatalf("networks after migration: %q", got)
	}

	guid := "Ethernet {6A3F0C2E-1B1D-4E8B-9C55-0123456789AB}"
	for _, name := range []string{guid, "Unidentified network"} {
		if got, ok := migrateEthernet([]string{"Ethernet"}, []platform.LANNet{{Name: name, Type: "ethernet"}}); ok ||
			strings.Join(got, ",") != "Ethernet" {
			t.Errorf("migrated onto %q: %q", name, got)
		}
	}
	if TrustedNetwork([]string{"Unidentified network"}, "Unidentified network") || !TrustedNetwork([]string{guid}, guid) {
		t.Error("TrustedNetwork generic / GUID")
	}
	if w := e.req("PUT", "/api/config", local, testKey, `{"lan":{"enabled":true,"port":17805,"networks":["unidentified network"]}}`); w.Code != 400 {
		t.Errorf("trusting the generic name: %d %s", w.Code, w.Body)
	}
}

// B8: quitting while Windows shows the firewall prompt must not leave a listener behind.
func TestLANNotStartedAfterQuit(t *testing.T) {
	var e *env
	listens := 0
	e = newEnv(t, func(o *Options, _ *registry.Options) {
		o.LANNets = func() []platform.LANNet { return []platform.LANNet{lanNet("Home", "wifi", "192.168.1.20/24")} }
		o.LANFirewall = func(int) error { e.srv.stopAlt(context.Background()); return nil } // the user quits during the UAC prompt
		o.Listen = func(string, string) (net.Listener, error) { listens++; return net.Listen("tcp4", "127.0.0.1:0") }
	})
	e.cfg.Update(func(c *config.Config) error {
		c.LAN = config.LAN{Enabled: true, Port: 17804, AnyNetwork: true}
		return nil
	})
	e.srv.syncAlt()
	if listens != 0 || lanInfo(e) != nil {
		t.Fatalf("listens=%d connect=%+v", listens, e.srv.connectInfo())
	}
}

// failListener's Accept fails (as Windows accept errors do, never "temporary") once released.
type failListener struct{ release chan struct{} }

func (l *failListener) Accept() (net.Conn, error) { <-l.release; return nil, errors.New("WSAENETDOWN") }
func (l *failListener) Close() error              { return nil }
func (l *failListener) Addr() net.Addr            { return platform.BTAddr("00:00:00:00:00:00") }

// B3, S6: when the Bluetooth server stops on an accept error, the next sync listens again; requests have
// deadlines.
func TestBTRelistensAfterAcceptError(t *testing.T) {
	var mu sync.Mutex
	var lns []*failListener
	e := newEnv(t, func(o *Options, _ *registry.Options) {
		o.ListenRFCOMM = func(string, string) (net.Listener, error) {
			mu.Lock()
			defer mu.Unlock()
			l := &failListener{release: make(chan struct{})}
			lns = append(lns, l)
			return l, nil
		}
		o.LANNets = func() []platform.LANNet { return nil }
	})
	defer e.srv.stopAlt(context.Background())
	e.cfg.Update(func(c *config.Config) error { c.Bluetooth.Enabled = true; return nil })
	e.srv.syncAlt()
	e.srv.alt.mu.Lock()
	bt := e.srv.alt.bt
	e.srv.alt.mu.Unlock()
	if bt == nil || bt.ReadTimeout != btRead || bt.WriteTimeout != btWrite || bt.IdleTimeout == 0 {
		t.Fatalf("bt server %+v", bt)
	}
	close(lns[0].release)
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		e.srv.alt.mu.Lock()
		gone := e.srv.alt.bt == nil
		e.srv.alt.mu.Unlock()
		if gone {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("dead Bluetooth server still listed")
		}
	}
	e.srv.syncAlt()
	mu.Lock()
	n := len(lns)
	mu.Unlock()
	if n != 2 || e.srv.connectInfo() == nil || e.srv.connectInfo().BT == nil {
		t.Fatalf("listens=%d connect=%+v", n, e.srv.connectInfo())
	}
	close(lns[1].release)
}

// ---- notifications --------------------------------------------------------------------------------------

// S2: a huge notification is capped (rune-safe) and the one-time-code search stays fast.
func TestHugeNotification(t *testing.T) {
	e := newEnv(t, nil)
	big := strings.Repeat("é code 1234 ", 200_000) // 2.6 MB: many keywords × many digit runs
	start := time.Now()
	if code := otpCode(big); code != "1234" {
		t.Errorf("otpCode = %q", code)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("otpCode took %v", d)
	}
	start = time.Now()
	otpCode(strings.Repeat("code 1 ", 400_000) + strings.Repeat("9", 1<<20))
	if d := time.Since(start); d > time.Second {
		t.Errorf("otpCode took %v", d)
	}
	it := e.srv.addFeed(model.Msg{From: "android-1", Time: t0()}, model.NotificationBody{Key: "k", App: big, Title: big, Text: big})
	if len(it.Title) > maxFeedText || len(it.Text) > maxFeedText || len(it.App) > maxFeedApp ||
		!utf8.ValidString(it.Title) || !utf8.ValidString(it.Text) || !utf8.ValidString(it.App) || len(it.Title) < maxFeedText-4 {
		t.Fatalf("not capped: %d %d %d", len(it.Title), len(it.Text), len(it.App))
	}
	if it := e.srv.addFeed(model.Msg{From: "android-1", Time: t0()}, model.NotificationBody{Key: "k2", Pkg: big}); len(it.Pkg) > maxFeedKey ||
		!utf8.ValidString(it.Pkg) {
		t.Fatalf("pkg not capped: %d", len(it.Pkg))
	}
	// an oversized key is refused outright (it is the feed's handle, not display text)
	for _, key := range []string{strings.Repeat("k", maxFeedKey+1), strings.Repeat("k", maxFeedKey)} {
		raw, _ := json.Marshal(model.NotificationBody{Key: key, Title: "t"})
		e.srv.handle(model.Msg{ID: "n-" + fmt.Sprint(len(key)), Type: model.MsgNotification, From: "android-1", Time: t0(), Body: raw})
	}
	e.srv.feedMu.Lock()
	keys := map[int]bool{}
	for _, it := range e.srv.feed {
		keys[len(it.Key)] = true
	}
	e.srv.feedMu.Unlock()
	if keys[maxFeedKey+1] || !keys[maxFeedKey] {
		t.Errorf("feed key lengths: %v", keys)
	}
	if afterCurrency("pay ₹ ") != true || afterCurrency("for Rs. ") != true || afterCurrency("Mrs. ") || afterCurrency("") {
		t.Error("afterCurrency")
	}
}

// ---- media ------------------------------------------------------------------------------------------------

// B4: a track whose art wasn't there on the first read is asked again a few times, not cached empty forever.
func TestMediaArtRetried(t *testing.T) {
	now := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	f := &fakeMedia{info: &platform.MediaInfo{AUMID: "Spotify.exe", App: "Spotify", Title: "Song", State: model.MediaPaused}}
	useFakeMedia(t, f)
	e := newEnv(t, func(o *Options, _ *registry.Options) { o.Now = func() time.Time { return now } })
	read := func() *model.Media {
		now = now.Add(5 * time.Second)
		return e.srv.nowPlaying()
	}
	for range 6 {
		if m := read(); m == nil || m.Art != "" {
			t.Fatalf("media %+v", m)
		}
	}
	key := f.info.Key()
	eq(t, "no art: bounded retries", f.keys, []string{"", "", "", "", key, key})
	// a new track whose art shows up on the second read
	f.keys, f.info.Title = nil, "Song 2"
	read()
	f.info.Art = "data:image/jpeg;base64,AAAA"
	if m := read(); m == nil || m.Art == "" {
		t.Fatalf("art not picked up: %+v", m)
	}
	if m := read(); m == nil || m.Art == "" {
		t.Fatalf("art not cached: %+v", m)
	}
	eq(t, "art found", f.keys, []string{key, "", f.info.Key()})
}

// ---- updates ----------------------------------------------------------------------------------------------
