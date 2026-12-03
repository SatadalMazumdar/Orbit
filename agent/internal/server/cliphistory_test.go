// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
)

func texts(items []ClipItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Text
	}
	return out
}

// The history keeps the newest 50, dedupes (an equal clip moves up and keeps its pin), keeps up to 10 pins
// beyond the 50 and refuses blank or oversized clips.
func TestClipListRules(t *testing.T) {
	var l clipList
	for i := range 60 {
		l.add(ClipItem{Text: fmt.Sprintf("clip %d", i)})
	}
	if len(l.items) != clipHistMax || l.items[0].Text != "clip 59" || l.items[49].Text != "clip 10" {
		t.Fatalf("cap: %d items, first %q last %q", len(l.items), l.items[0].Text, l.items[len(l.items)-1].Text)
	}
	id := l.items[5].ID // "clip 54"
	l.add(ClipItem{Text: "clip 54", FromName: "Pixel"})
	if len(l.items) != clipHistMax || l.items[0].Text != "clip 54" || l.items[0].ID != id || l.items[0].FromName != "Pixel" {
		t.Fatalf("dedupe: %+v", l.items[0])
	}
	if l.add(ClipItem{Text: "  \n"}) || l.add(ClipItem{Text: strings.Repeat("x", clipItemMax+1)}) || !l.add(ClipItem{Text: strings.Repeat("x", clipItemMax)}) {
		t.Fatal("blank or oversized clip handling")
	}

	// Pin 10 of them; the 11th is refused; pins survive 50 newer clips.
	for i := range clipPinMax {
		if _, found, err := l.pin(l.items[i].ID, true); !found || err != nil {
			t.Fatalf("pin %d: %v %v", i, found, err)
		}
	}
	if _, _, err := l.pin(l.items[clipPinMax].ID, true); !errors.Is(err, errPinsFull) {
		t.Fatalf("11th pin: %v", err)
	}
	pinned := texts(l.find(""))[:clipPinMax]
	for i := range 60 {
		l.add(ClipItem{Text: fmt.Sprintf("new %d", i)})
	}
	if len(l.items) != clipHistMax+clipPinMax || l.pins() != clipPinMax {
		t.Fatalf("after 60 more: %d items, %d pins", len(l.items), l.pins())
	}
	got := l.find("")
	if strings.Join(texts(got[:clipPinMax]), "|") != strings.Join(pinned, "|") || got[clipPinMax].Text != "new 59" {
		t.Fatalf("find order: pins %v, then %q", texts(got[:clipPinMax]), got[clipPinMax].Text)
	}
	// A pinned clip copied again keeps its pin.
	l.add(ClipItem{Text: pinned[3]})
	if it := l.items[0]; it.Text != pinned[3] || !it.Pinned {
		t.Fatalf("re-added pin %+v", it)
	}
	// Unpinning puts it back under the cap of 50 (it is the newest, so it stays; the oldest other goes).
	if it, _, _ := l.pin(l.items[0].ID, false); it.Pinned || l.pins() != clipPinMax-1 || len(l.items) != clipHistMax+clipPinMax-1 {
		t.Fatalf("unpin: %d items, %d pins", len(l.items), l.pins())
	}
	// Search: text or device name, case-insensitive.
	l.add(ClipItem{Text: "Meeting at NOON", FromName: "Laptop"})
	if f := l.find("noon"); len(f) != 1 || len(l.find("laptop")) != 1 || len(l.find("zzz")) != 0 {
		t.Fatalf("find: %v", texts(f))
	}
	l.clear(false)
	if len(l.items) != clipPinMax-1 || l.pins() != clipPinMax-1 {
		t.Fatalf("clear kept %d", len(l.items))
	}
	if !l.remove(l.items[0].ID) || l.remove("nope") {
		t.Fatal("remove")
	}
	l.clear(true)
	if len(l.items) != 0 {
		t.Fatal("clear all")
	}
}

// What gets into the history: this PC's copies (not private ones, not our own writes) and clips received from
// paired devices; nothing with the setting off, and turning it off forgets everything.
func TestClipHistoryRecording(t *testing.T) {
	f := newFeat(t, nil)
	stubConsent(t, true)
	copyLocal := func(text string, private bool) {
		f.desk.mu.Lock()
		f.desk.snap, f.desk.priv = text, private
		f.desk.mu.Unlock()
		f.srv.clipboardChanged()
		f.clock.fire()
	}
	hist := func() []ClipItem {
		h := f.srv.clips()
		h.mu.Lock()
		defer h.mu.Unlock()
		return append([]ClipItem(nil), h.list.items...)
	}
	copyLocal("password", true)
	copyLocal("hello", false)
	f.srv.receiveClip(model.ClipboardBody{Text: "from phone\n", Auto: true}, "phone1", "Pixel")
	copyLocal("from phone", false) // the listener sees our own write of the received clip
	f.srv.share(model.ShareBody{Kind: "text", Text: "shared text"}, "lap1", "", "Laptop")
	got := hist()
	if strings.Join(texts(got), "|") != "shared text|from phone|hello" {
		t.Fatalf("history %q", texts(got))
	}
	if got[1].From != "phone1" || got[1].FromName != "Pixel" || got[2].From != "self1" || got[2].FromName != "Desk" {
		t.Fatalf("sources %+v", got)
	}

	// History only (sync off): our own copy from the history isn't added again; a new local copy is.
	f.cfg.Update(func(c *config.Config) error { c.ClipboardSync = false; return nil })
	w := reqWithID(f, f.srv.copyClip, "x")
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown clip: %d", w.Code)
	}
	r := reqWithID(f, f.srv.copyClip, got[2].ID)
	if r.Code != http.StatusOK || f.desk.clip != "hello" {
		t.Fatalf("copy: %d %q", r.Code, f.desk.clip)
	}
	copyLocal("hello", false)
	if h := hist(); h[0].Text != "shared text" {
		t.Fatalf("copied clip re-recorded: %q", texts(h))
	}
	copyLocal("typed", false)
	if h := hist(); h[0].Text != "typed" || h[0].From != "self1" {
		t.Fatalf("local copy with sync off: %q", texts(h))
	}

	// Off: nothing recorded, everything forgotten.
	w = as(localPeer, f.srv.putClipSettings, "PUT", "/api/clips/settings", `{"history":false}`, nil)
	if w.Code != http.StatusOK || !f.cfg.Get().ClipHistoryOff || len(hist()) != 0 {
		t.Fatalf("off: %d %d", w.Code, len(hist()))
	}
	copyLocal("secret plan", false)
	f.srv.receiveClip(model.ClipboardBody{Text: "x"}, "phone1", "Pixel")
	if len(hist()) != 0 {
		t.Fatal("recorded with history off")
	}
}

// reqWithID runs a /api/clips/{id}/… handler with the path value set.
func reqWithID(f *feat, h http.HandlerFunc, id string) *httptest.ResponseRecorder {
	return asPath(localPeer, h, "POST", "/api/clips/"+id+"/copy", "", map[string]string{"id": id})
}

// asPath is as with path values (what the mux sets from the route's {…}).
func asPath(p *auth.Peer, h http.HandlerFunc, method, target, body string, vals map[string]string) *httptest.ResponseRecorder {
	return as(p, func(w http.ResponseWriter, r *http.Request) {
		for k, v := range vals {
			r.SetPathValue(k, v)
		}
		h(w, r)
	}, method, target, body, nil)
}

type rot13Vault struct{ calls int }

// A stand-in for DPAPI: reversible, keyed, and the plain text never shows.
func (v *rot13Vault) Protect(b []byte) ([]byte, error) {
	v.calls++
	out := append([]byte("VLT1"), b...)
	for i := 4; i < len(out); i++ {
		out[i] ^= 0x5a
	}
	return out, nil
}
func (v *rot13Vault) Unprotect(b []byte) ([]byte, error) {
	if !bytes.HasPrefix(b, []byte("VLT1")) {
		return nil, errors.New("not ours")
	}
	out := append([]byte(nil), b[4:]...)
	for i := range out {
		out[i] ^= 0x5a
	}
	return out, nil
}

// The history file is the vault's output (never plain text), round-trips with pins, and a damaged file starts
// a new history.
func TestClipHistoryEncrypted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, clipFile)
	vault := &rot13Vault{}
	old := clipStorage
	clipStorage = func(*Server) (string, clipVault) { return path, vault }
	t.Cleanup(func() { clipStorage = old })

	f := newFeat(t, nil)
	f.srv.recordClip("top secret clip", "phone1", "Pixel")
	f.srv.recordClip("second", "self1", "Desk")
	h := f.srv.clips()
	h.mu.Lock()
	id := h.list.items[1].ID
	h.mu.Unlock()
	if w := asPath(localPeer, f.srv.pinClip, "POST", "/api/clips/"+id+"/pin", `{"pinned":true}`, map[string]string{"id": id}); w.Code != http.StatusOK {
		t.Fatalf("pin %d", w.Code)
	}
	f.clock.fire() // the debounced save
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("top secret")) || !bytes.HasPrefix(data, []byte("VLT1")) {
		t.Fatalf("file %q %v", data, err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm()&0o077 != 0 {
		t.Fatalf("file mode %v", st.Mode())
	}
	items, err := openClips(data, vault)
	if err != nil || len(items) != 2 || items[0].Text != "second" || items[1].Text != "top secret clip" || !items[1].Pinned || items[1].FromName != "Pixel" {
		t.Fatalf("round trip %+v %v", items, err)
	}

	// Another server (a restart) reads it back.
	g := newFeat(t, nil)
	w := as(localPeer, g.srv.getClips, "GET", "/api/clips?q=SECRET", "", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"top secret clip"`) || strings.Contains(w.Body.String(), `"second"`) {
		t.Fatalf("restart: %s", w.Body)
	}

	// Damaged or foreign: ignored.
	os.WriteFile(path, []byte("garbage"), 0o600)
	k := newFeat(t, nil)
	if w := as(localPeer, k.srv.getClips, "GET", "/api/clips", "", nil); !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatalf("damaged file: %s", w.Body)
	}
	// Clearing everything deletes the file.
	f.srv.forgetClips()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file left after forget: %v", err)
	}
}

// The local endpoints: list with long clips capped, pin limits, send by id, delete and clear.
func TestClipEndpoints(t *testing.T) {
	f := newFeat(t, nil)
	f.srv.recordClip(strings.Repeat("é", clipListText), "phone1", "Pixel") // 2× the list cap in bytes
	for i := range clipPinMax + 1 {
		f.srv.recordClip(fmt.Sprintf("c%d", i), "self1", "Desk")
	}
	w := as(localPeer, f.srv.getClips, "GET", "/api/clips", "", nil)
	if !strings.Contains(w.Body.String(), `"truncated":true`) || !strings.Contains(w.Body.String(), `"on":true`) ||
		!strings.Contains(w.Body.String(), `"self":true`) {
		t.Fatalf("list %s", w.Body.String()[:200])
	}
	h := f.srv.clips()
	h.mu.Lock()
	ids := []string{}
	for _, it := range h.list.items {
		ids = append(ids, it.ID)
	}
	h.mu.Unlock()
	pin := func(id, body string) int {
		return asPath(localPeer, f.srv.pinClip, "POST", "/api/clips/"+id+"/pin", body, map[string]string{"id": id}).Code
	}
	for i := range clipPinMax {
		if c := pin(ids[i], ""); c != http.StatusOK {
			t.Fatalf("pin %d: %d", i, c)
		}
	}
	if c := pin(ids[clipPinMax], ""); c != http.StatusConflict {
		t.Fatalf("11th pin: %d", c)
	}
	if c := pin(ids[0], `{"pinned":false}`); c != http.StatusOK || pin("nope", "") != http.StatusNotFound {
		t.Fatalf("unpin: %d", c)
	}
	// Send by id: a clipboard Msg to a known device; unknown devices refused.
	if c := asPath(localPeer, f.srv.sendClip, "POST", "/api/clips/x/send", `{"to":"ghost"}`, map[string]string{"id": ids[1]}).Code; c != http.StatusNotFound {
		t.Fatalf("send to unknown: %d", c)
	}
	if c := asPath(localPeer, f.srv.sendClip, "POST", "/api/clips/x/send", `{"to":"*"}`, map[string]string{"id": ids[1]}).Code; c != http.StatusOK {
		t.Fatalf("send to all: %d", c)
	}
	if c := asPath(localPeer, f.srv.deleteClip, "DELETE", "/api/clips/x", "", map[string]string{"id": ids[1]}).Code; c != http.StatusOK {
		t.Fatalf("delete: %d", c)
	}
	as(localPeer, f.srv.clearClips, "DELETE", "/api/clips", "", nil)
	h.mu.Lock()
	n, pins := len(h.list.items), h.list.pins()
	h.mu.Unlock()
	if n != pins || pins != clipPinMax-2 {
		t.Fatalf("clear: %d items %d pins", n, pins)
	}
	as(localPeer, f.srv.clearClips, "DELETE", "/api/clips?pinned=1", "", nil)
	if w := as(localPeer, f.srv.getClips, "GET", "/api/clips", "", nil); !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatalf("clear all: %s", w.Body)
	}
}

// History only: copying again something sent while sync was on still moves it to the top.
func TestClipHistoryRecopy(t *testing.T) {
	f := newFeat(t, nil)
	copyLocal := func(text string) {
		f.desk.mu.Lock()
		f.desk.snap = text
		f.desk.mu.Unlock()
		f.srv.clipboardChanged()
		f.clock.fire()
	}
	copyLocal("A") // sync on: sent and kept
	f.cfg.Update(func(c *config.Config) error { c.ClipboardSync = false; return nil })
	copyLocal("B")
	copyLocal("A")
	h := f.srv.clips()
	h.mu.Lock()
	got := texts(h.list.items)
	h.mu.Unlock()
	if strings.Join(got, "|") != "A|B" {
		t.Fatalf("history %q", got)
	}
}
