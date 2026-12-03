// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orbit/internal/auth"
)

// echoPort is a raw TCP echo server on 127.0.0.1 (a non-HTTP shared port).
func echoPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// openBridge shares port on b and opens it on a; it returns a's local address.
func openBridge(t *testing.T, a, b *env, id string, port int) string {
	t.Helper()
	if w := b.req("PUT", "/api/devflow", local, "session", fmt.Sprintf(`{"bridgePorts":[%d]}`, port)); w.Code != 200 {
		t.Fatalf("share: %d %s", w.Code, w.Body)
	}
	b.setPerm("peer1", auth.PermBridge, auth.Allow)
	if w := a.req("POST", "/api/devices/"+id+"/bridge", local, "session", fmt.Sprintf(`{"port":%d}`, port)); w.Code != 200 {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	t.Cleanup(func() { a.srv.closeBridge(id, port) })
	for _, br := range a.srv.openBridges(id) {
		if br.Port == port {
			return fmt.Sprintf("127.0.0.1:%d", br.Local)
		}
	}
	t.Fatal("bridge not listed")
	return ""
}

// echoes dials addr, writes a line and reads it back.
func echoes(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, "hello\n")
	buf := make([]byte, 6)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hello\n" {
		t.Fatalf("echo: %q %v", buf, err)
	}
	return c
}

// ended reports whether c is closed (EOF / reset) within a few seconds.
func ended(c net.Conn) bool {
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, err := c.Read(make([]byte, 1))
	return err != nil && !isTimeout(err)
}

// A DNS-rebound name (a web page on evil.example resolving to 127.0.0.1) can't use a bridged port; localhost can,
// and a non-HTTP protocol passes untouched.
func TestBridgeRefusesRebinding(t *testing.T) {
	var hits atomic.Int32
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, "secret")
	}))
	t.Cleanup(app.Close)
	appPort := app.Listener.Addr().(*net.TCPAddr).Port
	a, b, id := twoPCs(t)
	addr := openBridge(t, a, b, id, appPort)
	_, lp, _ := net.SplitHostPort(addr)
	get := func(host string, wait bool) string {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(10 * time.Second))
		if wait { // a preconnected socket: the request comes after the tunnel opened
			time.Sleep(1500 * time.Millisecond)
		}
		fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", host)
		data, _ := io.ReadAll(c)
		return string(data)
	}
	for _, wait := range []bool{false, true} {
		for _, h := range []string{"evil.example:" + lp, "127.0.0.1.nip.io:" + lp, ""} {
			if got := get(h, wait); strings.Contains(got, "secret") {
				t.Errorf("Host %q (wait %v) got through: %q", h, wait, got)
			}
		}
		for _, h := range []string{"localhost:" + lp, "127.0.0.1:" + lp, "app.localhost:" + lp, "[::1]:" + lp} {
			if got := get(h, wait); !strings.Contains(got, "secret") {
				t.Errorf("Host %q (wait %v) refused: %q", h, wait, got)
			}
		}
	}
	if got := get("evil.example", false); !strings.Contains(got, "421") {
		t.Errorf("want a 421, got %q", got)
	}
	if n := hits.Load(); n != 8 {
		t.Errorf("app reached %d times, want 8", n)
	}
	echoes(t, openBridge(t, a, b, id, echoPort(t)))
}

// Open pipes end when the port is unshared, when the PC loses the bridge permission, and after bridgeIdle.
func TestBridgePipesEnd(t *testing.T) {
	a, b, id := twoPCs(t)
	port := echoPort(t)
	addr := openBridge(t, a, b, id, port)

	c := echoes(t, addr)
	b.setPerm("peer1", auth.PermFiles, auth.Deny) // unrelated
	c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, "again\n")
	if _, err := io.ReadFull(c, make([]byte, 6)); err != nil {
		t.Fatalf("pipe ended on an unrelated change: %v", err)
	}
	if w := b.req("PUT", "/api/devflow", local, "session", `{"bridgePorts":[]}`); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if !ended(c) {
		t.Error("pipe survived unsharing")
	}

	if w := b.req("PUT", "/api/devflow", local, "session", fmt.Sprintf(`{"bridgePorts":[%d]}`, port)); w.Code != 200 {
		t.Fatal(w.Code)
	}
	c = echoes(t, addr)
	b.setPerm("peer1", auth.PermBridge, auth.Deny)
	if !ended(c) {
		t.Error("pipe survived revocation")
	}

	b.setPerm("peer1", auth.PermBridge, auth.Allow)
	old := bridgeIdle
	bridgeIdle = 300 * time.Millisecond
	t.Cleanup(func() { bridgeIdle = old })
	c = echoes(t, addr)
	if !ended(c) {
		t.Error("idle pipe survived")
	}
}

func TestBridgePeerCap(t *testing.T) {
	sp := &sharedPipes{m: map[*sharedPipe]bool{}}
	for range maxPeerPipes {
		if sp.add("pc1", 3000) == nil {
			t.Fatal("refused under the cap")
		}
	}
	if sp.add("pc1", 3001) != nil {
		t.Error("over the cap")
	}
	p := sp.add("pc2", 3000)
	if p == nil {
		t.Fatal("another PC refused")
	}
	sp.remove(p)
	if n := sp.cutWhere(func(d string, _ int) bool { return d == "pc1" }); n != 0 || len(sp.m) != 0 {
		t.Errorf("cut %d (none attached), left %d", n, len(sp.m))
	}
}

// flakyListener fails Accept with a non-closed error a few times before handing out connections.
type flakyListener struct {
	net.Listener
	fails atomic.Int32
}

func (l *flakyListener) Accept() (net.Conn, error) {
	if l.fails.Add(-1) >= 0 {
		return nil, errors.New("accept: too many open files")
	}
	return l.Listener.Accept()
}

func TestServeBridgeRetriesAccept(t *testing.T) {
	f := newEnv(t, nil)
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln := &flakyListener{Listener: inner}
	ln.fails.Store(3)
	b := &bridge{info: bridgeInfo{Device: "nobody", Name: "Nobody"}, ln: ln, conns: map[io.Closer]bool{}}
	done := make(chan struct{})
	go func() { f.srv.serveBridge(b); close(done) }()
	c, err := net.Dial("tcp", inner.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	io.WriteString(c, "x")
	if !ended(c) { // accepted after the errors, then closed (no such device)
		t.Error("connection not served after temporary Accept errors")
	}
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	ln.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Error("serveBridge didn't stop on close")
	}
}
