// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/platform"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func testJPEG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSniffImage(t *testing.T) {
	for in, want := range map[string]string{
		string(testPNG(t)):                 "png",
		string(testJPEG(t)):                "jpg",
		"RIFF\x10\x00\x00\x00WEBPVP8 ":     "webp",
		"RIFF\x10\x00\x00\x00WAVEfmt ":     "",
		"GIF89a......":                     "",
		"<svg xmlns='http://www.w3.org/'>": "",
		"MZ\x90\x00 an exe named .png":     "",
		"\x89PNG":                          "",
		"":                                 "",
	} {
		if got := sniffImage([]byte(in)); got != want {
			t.Errorf("%q: %q, want %q", in[:min(len(in), 12)], got, want)
		}
	}
}

func TestShotName(t *testing.T) {
	now := time.Date(2026, 11, 5, 9, 8, 7, 0, time.Local)
	for _, c := range []struct{ raw, ext, want string }{
		{"Screenshot_20261105-090807.png", "png", "Screenshot_20261105-090807.png"},
		{"Screenshot%20one.jpg", "png", "Screenshot one.png"}, // the bytes decide the extension
		{"../../Windows/System32/evil.exe", "png", "evil.png"},
		{`..\..\evil.png`, "jpg", "evil.jpg"},
		{"%2e%2e%2f%2e%2e%2fx.png", "png", "x.png"},
		{"con.png", "png", "_con.png"},
		{"a‮gnp.exe", "png", "agnp.png"},
		{"shot.png:Zone.Identifier", "webp", "shot.pngZone.webp"},
		{"", "png", "Screenshot 2026-11-05 09.08.07.png"},
		{"...", "jpg", "Screenshot 2026-11-05 09.08.07.jpg"},
		{"/", "png", "Screenshot 2026-11-05 09.08.07.png"},
	} {
		got := shotName(c.raw, c.ext, now)
		if got != c.want {
			t.Errorf("%q: %q, want %q", c.raw, got, c.want)
		}
		if strings.ContainsAny(got, `/\:`) {
			t.Errorf("%q: %q has a separator", c.raw, got)
		}
	}
}

type shotEnv struct {
	*linkEnv
	dir     string
	pics    string
	mu      sync.Mutex
	clips   [][]byte
	cards   []platform.IslandCard
	opened  []string
	clipErr error
}

func newShotEnv(t *testing.T) *shotEnv {
	t.Helper()
	e := &shotEnv{linkEnv: newLinkEnv(t), dir: t.TempDir(), pics: t.TempDir()}
	marked := new([]string)
	stubDisk(t, 100<<30, marked)
	oldC, oldO, oldP, oldS := shotClipboard, shotOpen, shotPictures, islandCardsSet
	shotClipboard = func(b []byte) error {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.clips = append(e.clips, b)
		return e.clipErr
	}
	shotOpen = func(p string) error { e.mu.Lock(); e.opened = append(e.opened, p); e.mu.Unlock(); return nil }
	shotPictures = func() string { return e.pics }
	islandCardsSet = func(c []platform.IslandCard) { e.mu.Lock(); e.cards = c; e.mu.Unlock() }
	t.Cleanup(func() { shotClipboard, shotOpen, shotPictures, islandCardsSet = oldC, oldO, oldP, oldS })
	return e
}

func (e *shotEnv) shot(name string, body []byte) *httptest.ResponseRecorder {
	r := e.phoneReq("POST", "/api/phone/screenshot", bytes.NewReader(body))
	r.Header.Set(nameHeader, name)
	w := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(w, r)
	return w
}

func TestScreenshotUpload(t *testing.T) {
	e := newShotEnv(t)
	pngData := testPNG(t)

	// defaults: saved into Pictures\Orbit Screenshots, copied, a card with Open / Copy
	w := e.shot("Screenshot_1.png", pngData)
	var out struct {
		OK        bool
		Saved     string
		Clipboard bool
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || !out.OK || out.Saved != "Screenshot_1.png" || !out.Clipboard {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	saved := filepath.Join(e.pics, "Orbit Screenshots", "Screenshot_1.png")
	if b, err := os.ReadFile(saved); err != nil || !bytes.Equal(b, pngData) {
		t.Fatalf("saved: %v", err)
	}
	e.mu.Lock()
	if len(e.clips) != 1 || !bytes.Equal(e.clips[0], pngData) {
		t.Fatalf("clipboard %d", len(e.clips))
	}
	cards := e.srv.Cards()
	e.mu.Unlock()
	if len(cards) != 1 || cards[0].Title != "Screenshot from Dev ph1" || cards[0].Kind != "info" || len(cards[0].Buttons) != 3 || cards[0].Buttons[0].ID != "copy" { // Copy, Open, Show (PROTOCOL 31.4)
		t.Fatalf("cards %+v", cards)
	}
	e.srv.cardClicked(cards[0].ID, "open")
	e.mu.Lock()
	if len(e.opened) != 1 || e.opened[0] != saved {
		t.Fatalf("opened %v", e.opened)
	}
	e.mu.Unlock()

	// the same name again: "(1)"; a JPEG is converted to PNG for the clipboard
	if w := e.shot("Screenshot_1.jpg", testJPEG(t)); w.Code != 200 || !strings.Contains(w.Body.String(), `"saved":"Screenshot_1.jpg"`) {
		t.Fatalf("jpeg: %d %s", w.Code, w.Body)
	}
	if w := e.shot("Screenshot_1.png", pngData); !strings.Contains(w.Body.String(), `"saved":"Screenshot_1 (1).png"`) {
		t.Fatalf("second: %s", w.Body)
	}
	e.mu.Lock()
	if n := len(e.clips); n != 3 || sniffImage(e.clips[1]) != "png" {
		t.Fatalf("jpeg clip: %d", n)
	}
	e.mu.Unlock()

	// WebP: saved, never on the clipboard
	webp := []byte("RIFF\x10\x00\x00\x00WEBPVP8 \x00\x00\x00\x00")
	if w := e.shot("x.webp", webp); w.Code != 200 || !strings.Contains(w.Body.String(), `"clipboard":false`) {
		t.Fatalf("webp: %d %s", w.Code, w.Body)
	}

	// the bytes decide, not the name
	if w := e.shot("evil.png", []byte("MZ\x90\x00 not an image")); w.Code != 415 {
		t.Fatalf("not an image: %d", w.Code)
	}

	// no clipboard permission → saved but not copied
	e.setPerm("ph1", auth.PermClipboard, auth.Deny)
	if w := e.shot("c.png", pngData); !strings.Contains(w.Body.String(), `"clipboard":false`) {
		t.Fatalf("clipboard without permission: %s", w.Body)
	}
	e.setPerm("ph1", auth.PermClipboard, auth.Allow)

	// files denied → 403
	e.setPerm("ph1", auth.PermFiles, auth.Deny)
	if w := e.shot("d.png", pngData); w.Code != 403 {
		t.Fatalf("files denied: %d", w.Code)
	}
	e.setPerm("ph1", auth.PermFiles, auth.Allow)

	// too large (by Content-Length, and by the bytes)
	r := e.phoneReq("POST", "/api/phone/screenshot", bytes.NewReader(pngData))
	r.ContentLength = maxShot + 1
	w = httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatalf("content-length: %d", w.Code)
	}
	huge := append(bytes.Clone(pngData), make([]byte, maxShot)...)
	if w := e.shot("big.png", huge); w.Code != 413 {
		t.Fatalf("huge: %d", w.Code)
	}

	// over the quota: 1 GB per device in 2 h
	q := e.srv.quota()
	for {
		q.mu.Lock()
		left, _ := q.left("ph1", true, time.Now())
		q.mu.Unlock()
		if left <= 0 {
			break
		}
		n := min(left, maxFile)
		res, aerr := q.reserve("ph1", true, e.dir, n, time.Now())
		if aerr != nil {
			t.Fatal(aerr.msg)
		}
		res.settle(n)
	}
	if w := e.shot("q.png", pngData); w.Code != 429 {
		t.Fatalf("over quota: %d %s", w.Code, w.Body)
	}
}

// A screenshots folder that can't be created (Pictures on a drive that is gone) doesn't lose the screenshot: it
// lands next to the received files.
func TestScreenshotFolderFallback(t *testing.T) {
	e := newShotEnv(t)
	// A file where the Pictures folder should be: nothing can be created under it.
	if err := os.RemoveAll(e.pics); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.pics, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := e.shot("Screenshot_9.png", testPNG(t))
	if w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(e.srv.filesDir(), "Screenshot_9.png")); err != nil {
		t.Fatalf("not saved with the received files: %v", err)
	}
}

func TestScreenshotSettings(t *testing.T) {
	e := newShotEnv(t)
	get := func() shotsView {
		var v shotsView
		json.Unmarshal(e.req("GET", "/api/phone/screenshots", local, "session", "").Body.Bytes(), &v)
		return v
	}
	def := filepath.Join(e.pics, "Orbit Screenshots")
	if v := get(); !v.On || !v.Clipboard || !v.Save || v.Folder != def || v.DefaultFolder != def {
		t.Fatalf("defaults %+v", v)
	}
	for _, bad := range []string{`"relative/dir"`, `"C:"`, `"\u0001/x"`} {
		if w := e.req("PUT", "/api/phone/screenshots", local, "session", `{"folder":`+bad+`}`); w.Code != 400 {
			t.Errorf("folder %s: %d", bad, w.Code)
		}
	}
	mine := e.dir
	body, _ := json.Marshal(map[string]any{"folder": mine, "clipboard": false})
	if w := e.req("PUT", "/api/phone/screenshots", local, "session", string(body)); w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	if v := get(); v.Folder != mine || v.Clipboard || !v.On || !v.Save {
		t.Fatalf("after put %+v", v)
	}
	if w := e.shot("a.png", testPNG(t)); !strings.Contains(w.Body.String(), `"clipboard":false`) {
		t.Fatalf("clipboard off: %s", w.Body)
	}
	if _, err := os.Stat(filepath.Join(mine, "a.png")); err != nil {
		t.Fatalf("not in the chosen folder: %v", err)
	}
	// not saved: clipboard and card only; Copy works from memory
	e.req("PUT", "/api/phone/screenshots", local, "session", `{"save":false,"clipboard":true}`)
	if w := e.shot("b.png", testPNG(t)); !strings.Contains(w.Body.String(), `"saved":""`) || !strings.Contains(w.Body.String(), `"clipboard":true`) {
		t.Fatalf("not saved: %s", w.Body)
	}
	if _, err := os.Stat(filepath.Join(mine, "b.png")); err == nil {
		t.Fatal("saved although save is off")
	}
	cards := e.srv.Cards()
	last := cards[len(cards)-1]
	e.srv.cardClicked(last.ID, "copy")
	e.mu.Lock()
	n := len(e.clips)
	e.mu.Unlock()
	if n != 2 {
		t.Fatalf("copy from memory: %d clips", n)
	}
	// "" = back to the default; off → 409
	e.req("PUT", "/api/phone/screenshots", local, "session", `{"folder":"","on":false}`)
	if v := get(); v.Folder != def || v.On {
		t.Fatalf("reset %+v", v)
	}
	if w := e.shot("c.png", testPNG(t)); w.Code != 409 {
		t.Fatalf("off: %d", w.Code)
	}
}
