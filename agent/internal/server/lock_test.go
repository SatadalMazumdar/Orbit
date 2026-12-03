// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/platform"
)

func TestPINHash(t *testing.T) {
	h, err := hashPIN("246813", 1000)
	if err != nil || !strings.HasPrefix(h, "pbkdf2-sha256-v2$1000$") || strings.Count(h, "$") != 3 || legacyHash(h) {
		t.Fatalf("hash %q %v", h, err)
	}
	if !verifyPIN("246813", h) || verifyPIN("246814", h) || verifyPIN("", h) {
		t.Fatal("verify")
	}
	if h2, _ := hashPIN("246813", 1000); h2 == h {
		t.Fatal("salt must be random")
	}
	// Hashes written by older versions still verify, and are recognised as legacy.
	old := strings.Replace(h, pinPrefix+"$", legacyPrefix+"$", 1)
	if !verifyPIN("246813", old) || !legacyHash(old) {
		t.Fatal("legacy hash")
	}
	for _, bad := range []string{"", "x", "pbkdf2-sha256$0$AAAA$AAAA", "sha1$1000$AAAA$AAAAAAAAAAAAAAAAAAAAAA", strings.Replace(h, "$1000$", "$abc$", 1)} {
		if verifyPIN("246813", bad) {
			t.Errorf("accepted malformed %q", bad)
		}
	}
}

func TestPINRules(t *testing.T) {
	for p, want := range map[string]bool{"123456": true, "1234567890123456": true, "1234": false, "12345": false,
		"12345678901234567": false, "12a456": false, "١٢٣٤٥٦": false, "": false} {
		if validPIN(p) != want {
			t.Errorf("validPIN(%q) != %v", p, want)
		}
	}
	for p, want := range map[string]bool{"1234": true, "123": false, "123456": true, "12a4": false} {
		if pinShaped(p) != want {
			t.Errorf("pinShaped(%q) != %v", p, want)
		}
	}
	for n, want := range map[int]time.Duration{0: 0, 1: 0, 2: 0, 3: 30 * time.Second, 4: time.Minute, 5: 2 * time.Minute,
		9: 32 * time.Minute, 10: time.Hour, 50: time.Hour} {
		if got := backoff(n); got != want {
			t.Errorf("backoff(%d) = %v, want %v", n, got, want)
		}
	}
}

// lockFeat is a feature server with a config file on disk (lock.json lives next to it).
func lockFeat(t *testing.T, now *time.Time, hello *bool, helloOK *bool) *feat {
	t.Helper()
	old := pinIter
	pinIter = 1000
	t.Cleanup(func() { pinIter = old })
	f := newFeat(t, func(o *Options) {
		o.Now = func() time.Time { return *now }
		o.HelloAvailable = func() bool { return *hello }
		o.VerifyUser = func(string) (bool, error) {
			if !*hello {
				return false, platform.ErrUnsupported
			}
			return *helloOK, nil
		}
	})
	path := filepath.Join(t.TempDir(), "config.json")
	store, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.cfg, f.srv.cfg = store, store
	return f
}

// dashReq calls h as the local dashboard window (session cookie sess).
func dashReq(h http.HandlerFunc, body, sess string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "http://127.0.0.1:47800/api/app/unlock", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Content-Type", "application/json")
	if sess != "" {
		r.Header.Set("Cookie", sessionCookie+"="+sess)
	}
	r = r.WithContext(auth.WithPeer(r.Context(), localPeer))
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestPINLockAndBackoff(t *testing.T) {
	now := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	hello, helloOK := false, false
	f := lockFeat(t, &now, &hello, &helloOK)
	put := func(body string) *httptest.ResponseRecorder {
		return as(localPeer, f.srv.putLock, "PUT", "/api/app/lock", body, nil)
	}
	unlock := func(body string) *httptest.ResponseRecorder {
		return dashReq(f.srv.unlock, body, "s1")
	}

	// New PINs need 6–16 digits.
	for _, bad := range []string{`{"mode":"pin","pin":"1234"}`, `{"mode":"pin","pin":"12345"}`, `{"mode":"pin"}`, `{"mode":"x"}`} {
		if w := put(bad); w.Code != 400 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	if w := put(`{"mode":"pin","pin":"482915"}`); w.Code != 200 || !f.cfg.Get().Locked() {
		t.Fatalf("set PIN: %d %s", w.Code, w.Body)
	}
	if w := unlock(`{"pin":"482915"}`); w.Code != 200 || strings.Contains(w.Body.String(), `"mustChangePin":true`) {
		t.Fatalf("unlock: %d %s", w.Code, w.Body)
	}

	// 3 free tries, then 30 s, 60 s, … — refused while waiting, even with the right PIN.
	for i := 1; i <= 3; i++ {
		w := unlock(`{"pin":"000000"}`)
		if (i < 3 && w.Code != 401) || (i == 3 && w.Code != 429) {
			t.Fatalf("wrong PIN %d: %d %s", i, w.Code, w.Body)
		}
	}
	if w := unlock(`{"pin":"482915"}`); w.Code != 429 || !strings.Contains(errText(w), "30 s") {
		t.Fatalf("during the wait: %d %s", w.Code, w.Body)
	}
	now = now.Add(31 * time.Second)
	if w := unlock(`{"pin":"111111"}`); w.Code != 429 || !strings.Contains(errText(w), "60 s") {
		t.Fatalf("4th wrong PIN: %d %s", w.Code, w.Body)
	}

	// The counter survives a restart (a fresh server on the same config folder).
	f2 := newFeat(t, func(o *Options) { o.Now = func() time.Time { return now }; o.Config = f.cfg })
	w := dashReq(f2.srv.unlock, `{"pin":"482915"}`, "s1")
	if w.Code != 429 {
		t.Fatalf("after restart: %d %s", w.Code, w.Body)
	}
	now = now.Add(61 * time.Second)
	if w := unlock(`{"pin":"482915"}`); w.Code != 200 {
		t.Fatalf("after the wait: %d %s", w.Code, w.Body)
	}
	if w := unlock(`{"pin":"000000"}`); w.Code != 401 {
		t.Fatalf("counter not reset by success: %d", w.Code)
	}

	// A 4-digit PIN from an older version still unlocks once, then must be replaced.
	h, _ := hashPIN("2468", 1000)
	legacy := strings.Replace(h, pinPrefix+"$", legacyPrefix+"$", 1)
	f.cfg.Update(func(c *config.Config) error { c.Lock = config.Lock{Mode: config.LockPIN, PinHash: legacy}; return nil })
	if w := unlock(`{"pin":"2468"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"mustChangePin":true`) || !f.srv.LockState() {
		t.Fatalf("legacy PIN: %d %s", w.Code, w.Body)
	}
	if w := put(`{"mode":"pin"}`); w.Code != 400 || !strings.Contains(errText(w), "6 digits") {
		t.Fatalf("keeping a short PIN: %d %s", w.Code, w.Body)
	}
	if w := put(`{"mode":"pin","pin":"97531086"}`); w.Code != 200 || f.srv.LockState() || legacyHash(f.cfg.Get().Lock.PinHash) {
		t.Fatalf("re-set: %d %s", w.Code, w.Body)
	}
	if w := put(`{"mode":"pin"}`); w.Code != 200 {
		t.Fatalf("keeping a good PIN: %d %s", w.Code, w.Body)
	}
}

func TestHelloLock(t *testing.T) {
	now := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	hello, helloOK := true, true
	f := lockFeat(t, &now, &hello, &helloOK)
	if w := as(localPeer, f.srv.putLock, "PUT", "/api/app/lock", `{"mode":"hello","pin":"482915"}`, nil); w.Code != 200 {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	call := dashReq
	challenge := func(sess string) string {
		w := call(f.srv.helloChallenge, `{}`, sess)
		if w.Code != 200 {
			t.Fatalf("challenge: %d %s", w.Code, w.Body)
		}
		return strings.Split(w.Body.String(), `"`)[3]
	}
	unlock := func(body, sess string) *httptest.ResponseRecorder {
		return call(f.srv.unlock, body, sess)
	}

	// While Hello works, the PIN is refused.
	if w := unlock(`{"pin":"482915"}`, "s1"); w.Code != 409 {
		t.Fatalf("PIN with Hello available: %d %s", w.Code, w.Body)
	}
	// Hello needs a nonce issued to the same session, used once, within 60 s.
	if w := unlock(`{"hello":true}`, "s1"); w.Code != 403 {
		t.Fatalf("hello without nonce: %d", w.Code)
	}
	n := challenge("s1")
	if w := unlock(`{"hello":true,"nonce":"`+n+`"}`, "s2"); w.Code != 403 {
		t.Fatalf("nonce from another session: %d", w.Code)
	}
	n = challenge("s1")
	if w := unlock(`{"hello":true,"nonce":"`+n+`"}`, "s1"); w.Code != 200 {
		t.Fatalf("hello: %d %s", w.Code, w.Body)
	}
	if w := unlock(`{"hello":true,"nonce":"`+n+`"}`, "s1"); w.Code != 403 {
		t.Fatalf("nonce reused: %d", w.Code)
	}
	n = challenge("s1")
	now = now.Add(61 * time.Second)
	if w := unlock(`{"hello":true,"nonce":"`+n+`"}`, "s1"); w.Code != 403 {
		t.Fatalf("expired nonce: %d", w.Code)
	}
	if w := call(f.srv.helloChallenge, `{}`, ""); w.Code != 401 {
		t.Fatalf("challenge without a session: %d", w.Code)
	}
	// Hello gone (no camera / PIN removed): the PIN works again.
	hello = false
	if w := unlock(`{"pin":"482915"}`, "s1"); w.Code != 200 {
		t.Fatalf("PIN without Hello: %d %s", w.Code, w.Body)
	}
	// A remote peer can never use these routes.
	r := httptest.NewRequest("POST", "http://127.0.0.1:47800/api/app/unlock", strings.NewReader(`{"pin":"482915"}`))
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.srv.unlock(w, r.WithContext(auth.WithPeer(r.Context(), phonePeer)))
	if w.Code != 403 {
		t.Fatalf("remote peer: %d", w.Code)
	}
}
