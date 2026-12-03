// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"orbit/internal/model"
	"orbit/internal/registry"
	"orbit/internal/tailscale"
)

func TestClipRel(t *testing.T) {
	for in, want := range map[string]string{"a.txt": "a.txt", "Dir/b.txt": filepath.Join("Dir", "b.txt"), "x/CON.txt": filepath.Join("x", "_CON.txt")} {
		if got, ok := clipRel(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "../x", "a/../../x", "/abs", "a//b", "."} {
		if _, ok := clipRel(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

// PROTOCOL 20.7: copy files on this PC, paste in the viewer → they are uploaded and pasted there; copy files there
// → a pull puts them on this PC's clipboard; what we put there doesn't come back.
func TestScreenClipPushPull(t *testing.T) {
	src := t.TempDir()
	os.MkdirAll(filepath.Join(src, "Photos", "trip"), 0o700)
	os.WriteFile(filepath.Join(src, "notes.txt"), []byte("hello"), 0o600)
	os.WriteFile(filepath.Join(src, "Photos", "trip", "a.jpg"), []byte("jpegdata"), 0o600)
	staging := t.TempDir()
	var mu sync.Mutex
	var seq uint32 = 1
	localFiles := []string{filepath.Join(src, "notes.txt"), filepath.Join(src, "Photos")}
	var setLocal []string
	old := []any{clipSeq, clipFiles, setClipFiles, clipImage, clipDir}
	t.Cleanup(func() {
		clipSeq, clipFiles, setClipFiles = old[0].(func() uint32), old[1].(func() ([]string, error)), old[2].(func([]string) error)
		clipImage, clipDir = old[3].(func() ([]byte, error)), old[4].(func() string)
	})
	clipSeq = func() uint32 { mu.Lock(); defer mu.Unlock(); return seq }
	clipFiles = func() ([]string, error) { mu.Lock(); defer mu.Unlock(); return localFiles, nil }
	setClipFiles = func(p []string) error { mu.Lock(); defer mu.Unlock(); setLocal, localFiles = p, p; seq++; return nil }
	clipImage = func() ([]byte, error) { return nil, nil }
	clipDir = func() string { return staging }

	// the other PC: records uploads, serves its own clipboard
	got := map[string]string{}
	var put []string
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/ping":
			json.NewEncoder(w).Encode(model.Ping{App: "orbit", ID: "lap1", Name: "Laptop"})
		case "/api/status":
			json.NewEncoder(w).Encode(model.Status{ID: "lap1", Name: "Laptop"})
		case "/api/screen/clip/file":
			if r.Method == http.MethodPost {
				b, _ := io.ReadAll(r.Body)
				got[q.Get("rel")] = string(b)
				w.Write([]byte(`{"ok":true}`))
				return
			}
			if q.Get("seq") != "77" {
				http.Error(w, `{"error":"gone"}`, 404)
				return
			}
			w.Write([]byte([]string{"report body", "chart"}[must(strconv.Atoi(q.Get("i")))]))
		case "/api/screen/clip/put":
			var in struct{ Roots []string }
			json.NewDecoder(r.Body).Decode(&in)
			put = in.Roots
			w.Write([]byte(`{"ok":true}`))
		case "/api/screen/clip":
			json.NewEncoder(w).Encode(clipInfoBody{Seq: 77, Kind: "files", Total: 16,
				Files: []clipEntry{{Rel: "report.docx", Size: 11}, {Rel: "Charts/q3.png", Size: 5}}})
		default:
			http.NotFound(w, r)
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

	w := e.req("POST", "/api/devices/lap1/screen/clip/push?session=s1", local, testKey, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"kind":"files"`) {
		t.Fatalf("push %d %s", w.Code, w.Body)
	}
	if got["notes.txt"] != "hello" || got["Photos/trip/a.jpg"] != "jpegdata" || !slices.Equal(put, []string{"notes.txt", "Photos"}) {
		t.Fatalf("uploaded %v put %v", got, put)
	}

	w = e.req("POST", "/api/devices/lap1/screen/clip/pull?session=s1", local, testKey, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"kind":"files"`) || len(setLocal) != 2 {
		t.Fatalf("pull %d %s set %v", w.Code, w.Body, setLocal)
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(setLocal[1]), "Charts", "q3.png")); string(b) != "chart" {
		t.Fatalf("pulled file %q", b)
	}
	// nothing new there: no second download; what we pulled isn't pushed back
	if w = e.req("POST", "/api/devices/lap1/screen/clip/pull?session=s1", local, testKey, ""); !strings.Contains(w.Body.String(), `"kind":"same"`) {
		t.Fatalf("second pull %s", w.Body)
	}
	if w = e.req("POST", "/api/devices/lap1/screen/clip/push?session=s1", local, testKey, ""); !strings.Contains(w.Body.String(), `"kind":"own"`) {
		t.Fatalf("push back %s", w.Body)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
