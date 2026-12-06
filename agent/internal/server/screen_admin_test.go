// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"orbit/internal/config"
	"orbit/internal/platform"
	"orbit/internal/screenhelper"
)

// fakeAdmin is the elevated helper: dialing serves the protocol over a pipe with screen (in-process).
type fakeAdmin struct {
	mu          sync.Mutex
	installed   bool
	installErr  error
	installs    int
	uninstalls  int
	dialErr     error
	screen      *fakeScreen
	unsupported bool
}

func (a *fakeAdmin) Supported() bool { return !a.unsupported }
func (a *fakeAdmin) Installed() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.installed }
func (a *fakeAdmin) Install() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.installs++
	if a.installErr != nil {
		return a.installErr
	}
	a.installed = true
	return nil
}
func (a *fakeAdmin) Uninstall() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.uninstalls++
	a.installed = false
	return nil
}
func (a *fakeAdmin) Dial() (io.ReadWriteCloser, error) {
	a.mu.Lock()
	err := a.dialErr
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}
	c, h := net.Pipe()
	go func() { screenhelper.Serve(h, a.screen); h.Close() }()
	return c, nil
}

func adminViewOf(t *testing.T, body []byte) adminView {
	t.Helper()
	var v adminView
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("view %s: %v", body, err)
	}
	return v
}

func TestScreenAdminAPI(t *testing.T) {
	// not Windows: unsupported, and turning it on says so
	f := newFeat(t, func(o *Options) { o.Admin = &fakeAdmin{unsupported: true} })
	if v := adminViewOf(t, as(localPeer, f.srv.screenAdminGet, "GET", "/api/screen/admin", "", nil).Body.Bytes()); v.Supported || v.Installed || v.On {
		t.Fatalf("unsupported view: %+v", v)
	}
	if v := adminViewOf(t, as(localPeer, f.srv.screenAdminPut, "PUT", "/api/screen/admin", `{"on":true}`, nil).Body.Bytes()); v.On || v.Error == "" {
		t.Fatalf("unsupported on: %+v", v)
	}

	// declined UAC prompt: stays off, with Windows' answer
	a := &fakeAdmin{installErr: platform.ErrScreenAdminDeclined}
	f = newFeat(t, func(o *Options) { o.Admin = a })
	v := adminViewOf(t, as(localPeer, f.srv.screenAdminPut, "PUT", "/api/screen/admin", `{"on":true}`, nil).Body.Bytes())
	if v.On || v.Installed || !strings.Contains(v.Error, "Windows didn't allow it") || f.cfg.Get().ScreenAdmin {
		t.Fatalf("declined: %+v (config %v)", v, f.cfg.Get().ScreenAdmin)
	}

	// accepted: set up once, on; then off and on again without another prompt
	a.installErr = nil
	if v := adminViewOf(t, as(localPeer, f.srv.screenAdminPut, "PUT", "/api/screen/admin", `{"on":true}`, nil).Body.Bytes()); !v.On || !v.Installed || v.Error != "" {
		t.Fatalf("on: %+v", v)
	}
	if v := adminViewOf(t, as(localPeer, f.srv.screenAdminPut, "PUT", "/api/screen/admin", `{"on":false}`, nil).Body.Bytes()); v.On || !v.Installed {
		t.Fatalf("off: %+v", v)
	}
	as(localPeer, f.srv.screenAdminPut, "PUT", "/api/screen/admin", `{"on":true}`, nil)
	if a.installs != 2 || !f.cfg.Get().ScreenAdmin {
		t.Fatalf("installs %d (want 2: one declined, one accepted), config %v", a.installs, f.cfg.Get().ScreenAdmin)
	}
	if w := as(localPeer, f.srv.screenAdminPut, "PUT", "/api/screen/admin", `{}`, nil); w.Code != 400 {
		t.Fatalf("no on: %d", w.Code)
	}

	// remove: off and uninstalled
	if v := adminViewOf(t, as(localPeer, f.srv.screenAdminDelete, "DELETE", "/api/screen/admin", "", nil).Body.Bytes()); v.On || v.Installed || a.uninstalls != 1 {
		t.Fatalf("delete: %+v, %d uninstalls", v, a.uninstalls)
	}
}

// adminFeat is a PC with admin mode on and a session for the phone; it returns the session token.
func adminFeat(t *testing.T, a *fakeAdmin) (*feat, *fakeScreen, string) {
	t.Helper()
	stubBanner(t)
	stubConsent(t, true)
	normal := &fakeScreen{}
	f := newFeat(t, func(o *Options) { o.Screen, o.Admin = normal, a })
	f.cfg.Update(func(c *config.Config) error { c.ScreenAdmin = true; return nil })
	w := as(phonePeer, f.srv.screenSession, "POST", "/api/screen/session", `{"monitor":0,"control":true}`, nil)
	var out struct {
		Session string
		Admin   bool
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || !out.Admin {
		t.Fatalf("session: %d %s", w.Code, w.Body)
	}
	return f, normal, out.Session
}

func inputs(s *fakeScreen) int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.inputs) }

// Admin mode: a control session's capture and input go through the helper; the phone can switch it off for
// its session; the stream info says it's available.
func TestScreenAdminSession(t *testing.T) {
	a := &fakeAdmin{installed: true, screen: &fakeScreen{}}
	f, normal, tok := adminFeat(t, a)
	var info struct{ Admin bool }
	json.Unmarshal(as(phonePeer, f.srv.screenInfo, "GET", "/api/screen/info", "", nil).Body.Bytes(), &info)
	if !info.Admin {
		t.Fatal("info: admin not available")
	}

	cancel, done := openStream(f, phonePeer, tok)
	waitUntil(t, func() bool { return a.screen.opened() == 1 })
	if normal.opened() != 0 {
		t.Fatal("admin stream captured the normal way")
	}
	if w := as(phonePeer, f.srv.screenInput, "POST", "/api/screen/input?session="+tok, `{"events":[{"t":"click"}]}`, nil); w.Code != 200 {
		t.Fatalf("input: %d %s", w.Code, w.Body)
	}
	if inputs(a.screen) != 1 || inputs(normal) != 0 {
		t.Fatalf("input went to helper %d, normal %d", inputs(a.screen), inputs(normal))
	}

	// the phone switches admin mode off for its session (the stream is handed over, the session stays)
	if w := as(phonePeer, f.srv.screenAdminSession, "POST", "/api/screen/admin/session?session="+tok, `{"on":false}`, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"admin":false`) {
		t.Fatalf("admin off: %d %s", w.Code, w.Body)
	}
	<-done
	cancel()
	if f.srv.ScreenSessions() != 1 {
		t.Fatal("switching ended the session")
	}
}

// Switching per session, and admin mode turned off on the PC ending it for running sessions.
func TestScreenAdminSwitch(t *testing.T) {
	a := &fakeAdmin{installed: true, screen: &fakeScreen{}}
	f, normal, tok := adminFeat(t, a)
	cancel, _ := openStream(f, phonePeer, tok)
	defer cancel()
	waitUntil(t, func() bool { return f.streaming(tok) })
	if w := as(phonePeer, f.srv.screenAdminSession, "POST", "/api/screen/admin/session?session="+tok, `{"on":false}`, nil); w.Code != 200 {
		t.Fatalf("admin off: %d %s", w.Code, w.Body)
	}
	if f.streaming(tok) || f.srv.ScreenSessions() != 1 {
		t.Fatal("the stream wasn't handed over (or the session ended)")
	}
	cancel2, _ := openStream(f, phonePeer, tok)
	defer cancel2()
	waitUntil(t, func() bool { return f.streaming(tok) })
	as(phonePeer, f.srv.screenInput, "POST", "/api/screen/input?session="+tok, `{"events":[{"t":"click"}]}`, nil)
	if inputs(normal) != 1 || inputs(a.screen) != 0 {
		t.Fatalf("input: normal %d, helper %d", inputs(normal), inputs(a.screen))
	}
	// on again, then the PC turns admin mode off: back to normal for the session
	if w := as(phonePeer, f.srv.screenAdminSession, "POST", "/api/screen/admin/session?session="+tok, `{"on":true}`, nil); w.Code != 200 {
		t.Fatalf("admin on: %d %s", w.Code, w.Body)
	}
	as(localPeer, f.srv.screenAdminPut, "PUT", "/api/screen/admin", `{"on":false}`, nil)
	f.srv.screenMu.Lock()
	admin := false
	for _, ss := range f.srv.ext().screen.byHash {
		admin = admin || ss.admin
	}
	f.srv.screenMu.Unlock()
	if admin {
		t.Fatal("a session kept admin mode after it was turned off")
	}
	// and the phone can't turn it on
	if w := as(phonePeer, f.srv.screenAdminSession, "POST", "/api/screen/admin/session?session="+tok, `{"on":true}`, nil); w.Code != 409 ||
		!strings.Contains(errText(w), "Turn on Admin mode once in Orbit on Desk") {
		t.Fatalf("admin on while off: %d %s", w.Code, w.Body)
	}
}

// The helper missing (or gone): capture and input fall back to the normal screen.
func TestScreenAdminFallback(t *testing.T) {
	a := &fakeAdmin{installed: true, screen: &fakeScreen{}, dialErr: errors.New("the admin screen helper didn't start")}
	f, normal, tok := adminFeat(t, a)
	cancel, done := openStream(f, phonePeer, tok)
	waitUntil(t, func() bool { return normal.opened() == 1 })
	if w := as(phonePeer, f.srv.screenInput, "POST", "/api/screen/input?session="+tok, `{"events":[{"t":"click"}]}`, nil); w.Code != 200 {
		t.Fatalf("input: %d %s", w.Code, w.Body)
	}
	if inputs(normal) != 1 {
		t.Fatal("input didn't fall back")
	}
	cancel()
	<-done
	if !strings.Contains(f.srv.admin().lastErr, "didn't start") {
		t.Fatalf("last error %q", f.srv.admin().lastErr)
	}

	// a helper that stops mid-stream: the grabber carries on with the normal capture
	s := &adminScreen{s: f.srv}
	a.mu.Lock()
	a.dialErr = nil
	a.mu.Unlock()
	g, err := s.Open(platform.Monitor{Width: 64, Height: 48}, 1)
	if err != nil {
		t.Fatal(err)
	}
	ag := g.(*adminGrabber)
	if _, err := ag.GrabRaw(); err != nil {
		t.Fatal(err)
	}
	ag.c.Close() // the helper's end goes away
	if _, err := ag.GrabRaw(); err != nil || ag.local == nil {
		t.Fatalf("after the helper stopped: %v (fallback %v)", err, ag.local != nil)
	}
	g.Close()
}
