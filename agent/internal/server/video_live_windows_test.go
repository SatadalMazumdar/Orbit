// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package server

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"orbit/internal/auth"
)

// TestVideoLive runs the real video stream on this desktop (DXGI capture, the Media Foundation encoder, the pipe)
// and reports what a viewer would get: ORBIT_PROBE=1 server.test.exe -test.run VideoLive -test.v. With
// ORBIT_PROBE_DIR the raw stream is saved as live.ov. ORBIT_PROBE_WINDOW=<part of a title> also shares that window
// for a few seconds (it comes to the front; it isn't resized).
func TestVideoLive(t *testing.T) {
	if os.Getenv("ORBIT_PROBE") != "1" {
		t.Skip("ORBIT_PROBE not set")
	}
	// The exe's manifest makes it per-monitor-v2 DPI aware (DuplicateOutput1 needs that); a test binary has none.
	windows.NewLazySystemDLL("user32.dll").NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(3))
	stubBanner(t)
	stubConsent(t, true)
	f := newFeat(t, func(o *Options) { o.Screen = platformScreen{} })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(auth.WithPeer(r.Context(), phonePeer))
		switch r.URL.Path {
		case "/api/screen/stream":
			f.srv.screenStream(w, r)
		case "/api/screen/input":
			f.srv.screenInput(w, r)
		case "/api/screen/windows":
			f.srv.screenWindows(w, r)
		}
	}))
	defer srv.Close()
	w := as(phonePeer, f.srv.screenSession, "POST", "/api/screen/session", `{"monitor":0,"control":true}`, nil)
	var out struct{ Session string }
	json.Unmarshal(w.Body.Bytes(), &out)
	tok := out.Session

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/screen/stream?fmt=h264&fps=60&kbps=8000&session="+tok, nil)
	t0 := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("stream: %v %v %s", resp.StatusCode, err, b)
	}
	var body io.Reader = resp.Body
	if dir := os.Getenv("ORBIT_PROBE_DIR"); dir != "" {
		dump, err := os.Create(filepath.Join(dir, "live.ov"))
		if err == nil {
			defer dump.Close()
			body = io.TeeReader(resp.Body, dump)
		}
	}
	pr, pw := io.Pipe()
	preq, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/api/screen/input?pipe=1&session="+tok, pr)
	go func() {
		if r, err := http.DefaultClient.Do(preq); err == nil {
			io.Copy(io.Discard, r.Body)
		}
	}()
	send := func(evs string) { pw.Write([]byte(`{"events":[` + evs + `]}` + "\n")) }

	type stat struct{ frames, keys, bytes, cursors, configs int }
	var st stat
	window := os.Getenv("ORBIT_PROBE_WINDOW")
	switched := false
	deadline := time.Now().Add(6 * time.Second)
	if window != "" {
		deadline = deadline.Add(4 * time.Second)
	}
	var h [8]byte
	for time.Now().Before(deadline) {
		if _, err := io.ReadFull(body, h[:]); err != nil {
			t.Fatalf("read: %v", err)
		}
		b := make([]byte, binary.BigEndian.Uint32(h[4:]))
		if _, err := io.ReadFull(body, b); err != nil {
			t.Fatalf("read: %v", err)
		}
		switch h[2] {
		case recConfig:
			st.configs++
			t.Logf("%5d ms config %s", time.Since(t0).Milliseconds(), b)
		case recFrame:
			ms := binary.BigEndian.Uint32(b)
			if st.frames == 0 {
				t.Logf("%5d ms first frame (%d bytes, key %v)", time.Since(t0).Milliseconds(), len(b)-4, h[3]&1 == 1)
			}
			st.frames++
			st.bytes += len(b)
			if h[3]&1 == 1 {
				st.keys++
			}
			send(`{"t":"ack","ms":` + jsonNum(ms) + `}`)
		case recCursor:
			st.cursors++
			if st.cursors <= 3 {
				t.Logf("cursor %s", truncate(string(b), 120))
			}
		case recInfo:
			t.Logf("%5d ms info %s", time.Since(t0).Milliseconds(), b)
		}
		if window != "" && !switched && time.Since(t0) > 5*time.Second {
			switched = true
			r, _ := http.Get(srv.URL + "/api/screen/windows?session=" + tok)
			var wl struct {
				Windows []windowJSON `json:"windows"`
			}
			json.NewDecoder(r.Body).Decode(&wl)
			r.Body.Close()
			for _, wi := range wl.Windows {
				t.Logf("window %s %q (%s) %d×%d icon %d B", wi.ID, wi.Title, wi.App, wi.W, wi.H, len(wi.Icon))
			}
			for _, wi := range wl.Windows {
				if strings.Contains(strings.ToLower(wi.Title), strings.ToLower(window)) {
					t.Logf("sharing %q", wi.Title)
					send(`{"t":"target","window":"` + wi.ID + `","area":"full"}`)
					break
				}
			}
		}
	}
	el := time.Since(t0).Seconds()
	t.Logf("%d frames (%d key) in %.1f s = %.1f fps, %.0f kbps, %d cursor records, %d configs", st.frames, st.keys, el,
		float64(st.frames)/el, float64(st.bytes)*8/1000/el, st.cursors, st.configs)
	if st.frames == 0 || st.configs == 0 {
		t.Fatal("no video")
	}
}

func jsonNum(v uint32) string { b, _ := json.Marshal(v); return string(b) }

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
