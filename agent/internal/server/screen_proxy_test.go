// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bufio"
	"context"
	"encoding/json"
	"image"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/model"
	"orbit/internal/registry"
	"orbit/internal/tailscale"
)

// A proxied screen op relays the other PC's body as JSON whatever Content-Type it claims (a hostile PC can't get HTML
// rendered on this origin); only the stream keeps its frame type. Every /api/ response is nosniff + sandboxed, the dashboard isn't.
func TestScreenProxyContentType(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ping":
			json.NewEncoder(w).Encode(model.Ping{App: "orbit", ID: "lap1", Name: "Laptop"})
		case "/api/status":
			json.NewEncoder(w).Encode(model.Status{ID: "lap1", Name: "Laptop"})
		case "/api/screen/info":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<script>alert(1)</script>`))
		case "/api/screen/stream":
			if r.URL.Query().Get("evil") != "" {
				w.Header().Set("Content-Type", "image/svg+xml")
			} else if r.URL.Query().Get("fmt") == "h264" {
				w.Header().Set("Content-Type", videoType)
			} else {
				w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
			}
			w.Write([]byte("--frame\r\n"))
		}
	}))
	t.Cleanup(remote.Close)
	_, ps, _ := net.SplitHostPort(remote.Listener.Addr().String())
	port, _ := strconv.Atoi(ps)
	e := newEnv(t, func(_ *Options, r *registry.Options) {
		r.AgentPort = port
		r.Tailscale = func(context.Context) (*tailscale.Status, error) {
			return &tailscale.Status{Peers: []tailscale.Node{{ID: "lap", HostName: "laptop", IPs: []string{"127.0.0.1"}, IPv4: "127.0.0.1", Online: true}}}, nil
		}
	})
	e.pairAgent(t, "lap1", "127.0.0.1", port, "lap-token-0123456789abcdefghijklmnopqrstuv")
	e.reg.RefreshNow(context.Background())

	for path, want := range map[string]string{
		"/api/devices/lap1/screen/info":            "application/json; charset=utf-8",
		"/api/devices/lap1/screen/stream":          "multipart/x-mixed-replace; boundary=frame",
		"/api/devices/lap1/screen/stream?evil=1":   "application/octet-stream",
		"/api/devices/lap1/screen/stream?fmt=h264": videoType,
		"/api/devices/nope/screen/info":            "application/json; charset=utf-8",
	} {
		w := e.req("GET", path, local, testKey, "")
		if strings.Contains(path, "lap1") && w.Code != 200 {
			t.Errorf("%s: not proxied: %d %s", path, w.Code, w.Body)
		}
		h := w.Header()
		if got := h.Get("Content-Type"); got != want {
			t.Errorf("%s: Content-Type %q, want %q (code %d)", path, got, want, w.Code)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != apiCSP {
			t.Errorf("%s: missing nosniff/CSP: %v", path, h)
		}
	}
	// The dashboard page itself must not be sandboxed.
	if w := e.req("GET", "/", local, "", ""); strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("dashboard sandboxed: %v", w.Header())
	}
}

// Input to another PC goes into one streamed POST per session (its pipe), answered at once here; a PC without the
// pipe gets plain POSTs. The pipe ends with the stream.
func TestScreenProxyInputPipe(t *testing.T) {
	lines := make(chan string, 16)
	var plain, pipes atomic.Int32
	pipeCap := true
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ping":
			json.NewEncoder(w).Encode(model.Ping{App: "orbit", ID: "lap1", Name: "Laptop"})
		case "/api/status":
			json.NewEncoder(w).Encode(model.Status{ID: "lap1", Name: "Laptop"})
		case "/api/screen/info":
			json.NewEncoder(w).Encode(map[string]any{"enabled": true, "monitors": []any{}, "pipe": pipeCap})
		case "/api/screen/stream":
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/api/screen/input":
			if r.URL.Query().Get("pipe") != "1" {
				plain.Add(1)
				io.Copy(io.Discard, r.Body)
				w.Write([]byte(`{"ok":true}`))
				return
			}
			pipes.Add(1)
			http.NewResponseController(w).EnableFullDuplex()
			w.Write([]byte(`{"ok":true,"pipe":true}`))
			w.(http.Flusher).Flush()
			sc := bufio.NewScanner(r.Body)
			for sc.Scan() {
				lines <- sc.Text()
			}
		}
	}))
	t.Cleanup(remote.Close)
	_, ps, _ := net.SplitHostPort(remote.Listener.Addr().String())
	port, _ := strconv.Atoi(ps)
	e := newEnv(t, func(_ *Options, r *registry.Options) {
		r.AgentPort = port
		r.Tailscale = func(context.Context) (*tailscale.Status, error) {
			return &tailscale.Status{Peers: []tailscale.Node{{ID: "lap", HostName: "laptop", IPs: []string{"127.0.0.1"}, IPv4: "127.0.0.1", Online: true}}}, nil
		}
	})
	e.pairAgent(t, "lap1", "127.0.0.1", port, "lap-token-0123456789abcdefghijklmnopqrstuv")
	e.reg.RefreshNow(context.Background())
	t.Cleanup(func() { e.srv.endRemoteSession("lap1", "s1") }) // before the remote closes: its handler waits for the pipe

	if w := e.req("GET", "/api/devices/lap1/screen/info", local, testKey, ""); w.Code != 200 {
		t.Fatalf("info: %d", w.Code)
	}
	send := func(body string) int {
		return e.req("POST", "/api/devices/lap1/screen/input?session=s1", local, testKey, body).Code
	}
	for i, body := range []string{`{"events":[{"t":"move","x":0.5,"y":0.5}]}`, "{\"events\":\n [{\"t\":\"text\",\"s\":\"a\\nb\"}]}"} {
		if c := send(body); c != 200 {
			t.Fatalf("send %d: %d", i, c)
		}
		select {
		case l := <-lines:
			if strings.ContainsRune(l, '\n') || !strings.HasPrefix(l, `{"events":[`) {
				t.Fatalf("line %q", l)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("line not delivered")
		}
	}
	if pipes.Load() != 1 || plain.Load() != 0 {
		t.Fatalf("pipes %d plain %d", pipes.Load(), plain.Load())
	}
	if c := send(`{"events":`); c != 502 && c != 400 {
		t.Fatalf("bad JSON: %d", c)
	}
	// The stream ending closes the pipe; the next input opens a new one.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		r := httptest.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:47800/api/devices/lap1/screen/stream?session=s1", nil)
		r.RemoteAddr = local
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: e.session()})
		e.srv.Handler().ServeHTTP(httptest.NewRecorder(), r)
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done
	if c := send(`{"events":[{"t":"idr"}]}`); c != 200 {
		t.Fatalf("after the stream: %d", c)
	}
	<-lines
	if pipes.Load() != 2 {
		t.Fatalf("pipes %d, want a new one", pipes.Load())
	}
	// An agent without the pipe: plain POSTs.
	pipeCap = false
	e.req("GET", "/api/devices/lap1/screen/info", local, testKey, "")
	if c := send(`{"events":[{"t":"click"}]}`); c != 200 || plain.Load() != 1 {
		t.Fatalf("plain: %d, %d", c, plain.Load())
	}
}

// The whole PC-to-PC path: this PC's dashboard → its proxy → the other PC's agent (fake capture and encoder):
// screen info, a session, the H.264 stream keeping its type, the window list and input through the pipe.
func TestScreenProxyVideoEndToEnd(t *testing.T) {
	stubBanner(t)
	stubConsent(t, true)
	oldKeep := videoKeep
	videoKeep = 50 * time.Millisecond
	t.Cleanup(func() { videoKeep = oldKeep })
	fv := &fakeVideo{fakeScreen: &fakeScreen{}, win: image.Rect(10, 8, 42, 40)}
	other := newFeat(t, func(o *Options) { o.Screen = fv })
	peer := &auth.Peer{DeviceID: "desk1", Name: "Desk", Kind: "pc", Perms: allAllow()}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(auth.WithPeer(r.Context(), peer))
		switch r.URL.Path {
		case "/api/ping":
			json.NewEncoder(w).Encode(model.Ping{App: "orbit", ID: "lap1", Name: "Laptop"})
		case "/api/status":
			json.NewEncoder(w).Encode(model.Status{ID: "lap1", Name: "Laptop"})
		case "/api/screen/info":
			other.srv.screenInfo(w, r)
		case "/api/screen/session":
			other.srv.screenSession(w, r)
		case "/api/screen/stream":
			other.srv.screenStream(w, r)
		case "/api/screen/input":
			other.srv.screenInput(w, r)
		case "/api/screen/windows":
			other.srv.screenWindows(w, r)
		}
	}))
	t.Cleanup(remote.Close)
	_, ps, _ := net.SplitHostPort(remote.Listener.Addr().String())
	port, _ := strconv.Atoi(ps)
	e := newEnv(t, func(_ *Options, r *registry.Options) {
		r.AgentPort = port
		r.Tailscale = func(context.Context) (*tailscale.Status, error) {
			return &tailscale.Status{Peers: []tailscale.Node{{ID: "lap", HostName: "laptop", IPs: []string{"127.0.0.1"}, IPv4: "127.0.0.1", Online: true}}}, nil
		}
	})
	e.pairAgent(t, "lap1", "127.0.0.1", port, "lap-token-0123456789abcdefghijklmnopqrstuv")
	e.reg.RefreshNow(context.Background())
	dash := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = local
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: e.session()})
		e.srv.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(dash.Close)
	call := func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, dash.URL+path, strings.NewReader(body))
		req.Host = "127.0.0.1:47800"
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if c, b := call("GET", "/api/devices/lap1/screen/info", ""); c != 200 || !strings.Contains(b, `"video":["h264"]`) {
		t.Fatalf("info %d %s", c, b)
	}
	c, b := call("POST", "/api/devices/lap1/screen/session", `{"monitor":0,"control":true}`)
	var sess struct{ Session string }
	json.Unmarshal([]byte(b), &sess)
	if c != 200 || sess.Session == "" {
		t.Fatalf("session %d %s", c, b)
	}
	t.Cleanup(func() { e.srv.endRemoteSession("lap1", sess.Session) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", dash.URL+"/api/devices/lap1/screen/stream?fmt=h264&session="+sess.Session, nil)
	req.Host = "127.0.0.1:47800"
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != videoType {
		t.Fatalf("stream %v %v", resp, err)
	}
	recs := readRecs(resp.Body)
	if r := <-recs; r.typ != recConfig {
		t.Fatalf("first record %d", r.typ)
	}
	nextRec(t, recs, recFrame)
	if c, b := call("GET", "/api/devices/lap1/screen/windows?session="+sess.Session, ""); c != 200 || !strings.Contains(b, `"id":"abc"`) {
		t.Fatalf("windows %d %s", c, b)
	}
	if c, b := call("POST", "/api/devices/lap1/screen/input?session="+sess.Session, `{"events":[{"t":"target","window":"abc","area":"full"},{"t":"move","x":0.5,"y":0.5},{"t":"click"}]}`); c != 200 {
		t.Fatalf("input %d %s", c, b)
	}
	if tg := nextRec(t, recs, recConfig).json(t)["target"].(map[string]any); tg["window"] != "abc" {
		t.Fatalf("target %v", tg)
	}
	waitUntil(t, func() bool {
		fv.fakeScreen.mu.Lock()
		defer fv.fakeScreen.mu.Unlock()
		return len(fv.fakeScreen.inputs) == 1
	})
}
