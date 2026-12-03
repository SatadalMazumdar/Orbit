// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"io"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"orbit/internal/config"
)

// Unsaved screenshots don't pile up in memory: only the newest maxHeldShots keep their bytes for Copy.
func TestUnsavedShotsBounded(t *testing.T) {
	e := newShotEnv(t)
	e.req("PUT", "/api/phone/screenshots", local, "session", `{"save":false,"clipboard":false}`)
	png := testPNG(t)
	for range maxHeldShots + 3 {
		if w := e.shot("x.png", png); w.Code != 200 {
			t.Fatalf("shot: %d %s", w.Code, w.Body)
		}
	}
	shotsHeld.mu.Lock()
	n, ids := len(shotsHeld.data), len(shotsHeld.ids)
	shotsHeld.mu.Unlock()
	if n > maxHeldShots || ids > maxHeldShots {
		t.Fatalf("%d held (%d ids), want ≤ %d", n, ids, maxHeldShots)
	}
	cards := e.srv.Cards()
	var shots []string
	for _, c := range cards {
		if strings.HasPrefix(c.ID, "shot:") {
			shots = append(shots, c.ID)
		}
	}
	if len(shots) < 2 {
		t.Fatalf("cards: %d", len(shots))
	}
	e.srv.cardClicked(shots[0], "copy") // the oldest: its bytes were dropped
	e.srv.cardClicked(shots[len(shots)-1], "copy")
	e.mu.Lock()
	clips := len(e.clips)
	e.mu.Unlock()
	if clips != 1 {
		t.Errorf("copies: %d, want 1 (newest only)", clips)
	}
}

// slowBody hands out one byte per tick.
type slowBody struct {
	data []byte
	tick time.Duration
}

func (b *slowBody) Read(p []byte) (int, error) {
	if len(b.data) == 0 {
		return 0, io.EOF
	}
	time.Sleep(b.tick)
	p[0] = b.data[0]
	b.data = b.data[1:]
	return 1, nil
}

// A trickling upload is cut once it falls below the minimum rate, and frees its slot.
func TestSlowShotCut(t *testing.T) {
	e := newShotEnv(t)
	oldG, oldR := shotGrace, shotMinRate
	shotGrace, shotMinRate = 100*time.Millisecond, 1<<20
	t.Cleanup(func() { shotGrace, shotMinRate = oldG, oldR })
	png := testPNG(t)
	r := e.phoneReq("POST", "/api/phone/screenshot", &slowBody{data: bytes.Clone(png), tick: 20 * time.Millisecond})
	r.Header.Set(nameHeader, "slow.png")
	w := httptest.NewRecorder()
	start := time.Now()
	e.srv.Handler().ServeHTTP(w, r)
	if w.Code != 408 || time.Since(start) > 5*time.Second {
		t.Fatalf("slow upload: %d %s after %v", w.Code, w.Body, time.Since(start))
	}
	if len(shotSem) != 0 {
		t.Errorf("slot still held: %d", len(shotSem))
	}
	shotGrace, shotMinRate = oldG, oldR
	if w := e.shot("ok.png", png); w.Code != 200 {
		t.Errorf("normal upload after: %d %s", w.Code, w.Body)
	}
}

func TestScreenshotsFolderLocalOnly(t *testing.T) {
	bad := []string{`\\server\share\shots`, `//server/share/shots`, `\\?\UNC\server\share`, `\\.\PhysicalDrive0`, `\\?\C:\x`}
	if runtime.GOOS == "windows" {
		bad = append(bad, `C:\shots:stream`, `\shots`)
	}
	for _, f := range bad {
		if config.ValidScreenshotsFolder(f) {
			t.Errorf("%q accepted", f)
		}
	}
	good := `/home/me/Pictures`
	if runtime.GOOS == "windows" {
		good = `C:\Users\me\Pictures\Orbit Screenshots`
	}
	if !config.ValidScreenshotsFolder(good) {
		t.Errorf("%q refused", good)
	}
	e := newShotEnv(t)
	if w := e.req("PUT", "/api/phone/screenshots", local, "session", `{"folder":"\\\\server\\share"}`); w.Code != 400 {
		t.Errorf("PUT UNC: %d %s", w.Code, w.Body)
	}
}
