// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"image"
	"io"
	"net/http"
	"sync"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/platform"
	"orbit/internal/screenhelper"
)

// Admin mode for screen sharing (PROTOCOL 48.4): control sessions see and control this screen through Orbit's
// elevated screen helper (Windows: a SYSTEM task set up once after the user's UAC consent), so elevated windows
// and UAC prompts on the secure desktop work from a phone. Off by default; only control sessions use it; the
// one-time setup only ever starts on this PC. When the helper is unavailable or stops, sessions fall back to the
// normal capture and input (logged).

// AdminHelper is the elevated screen helper; tests replace it.
type AdminHelper interface {
	Supported() bool
	Installed() bool
	Install() error   // the one-time setup (Windows' UAC prompt on this PC); blocks until answered
	Uninstall() error // through a UAC prompt too
	Dial() (io.ReadWriteCloser, error)
}

type platformAdmin struct{}

func (platformAdmin) Supported() bool  { return platform.ScreenAdminSupported() }
func (platformAdmin) Installed() bool  { return platform.ScreenAdminInstalled() }
func (platformAdmin) Install() error   { return platform.InstallScreenAdmin() }
func (platformAdmin) Uninstall() error { return platform.UninstallScreenAdmin() }

// Dial connects to the running helper, or starts it (the task) and waits for it.
func (platformAdmin) Dial() (io.ReadWriteCloser, error) {
	if c, err := platform.DialScreenAdmin(200 * time.Millisecond); err == nil {
		return c, nil
	}
	if err := platform.StartScreenAdmin(); err != nil {
		return nil, err
	}
	return platform.DialScreenAdmin(10 * time.Second)
}

type noAdmin struct{}

func (noAdmin) Supported() bool                   { return false }
func (noAdmin) Installed() bool                   { return false }
func (noAdmin) Install() error                    { return platform.ErrScreenAdminUnsupported }
func (noAdmin) Uninstall() error                  { return platform.ErrScreenAdminUnsupported }
func (noAdmin) Dial() (io.ReadWriteCloser, error) { return nil, platform.ErrScreenAdminUnsupported }

const (
	adminInstallWait = 60 * time.Second // PUT waits this long for the UAC prompt to be answered
	adminWarnEvery   = 30 * time.Second
)

type adminState struct {
	mu         sync.Mutex
	installing bool
	lastErr    string
	input      *screenhelper.Client // the input connection (captures dial their own)
	warned     time.Time
}

var adminStates sync.Map // *Server → *adminState

func (s *Server) admin() *adminState {
	v, _ := adminStates.LoadOrStore(s, &adminState{})
	return v.(*adminState)
}

func (s *Server) adminHelper() AdminHelper {
	if s.opt.Demo || s.opt.Admin == nil {
		return noAdmin{}
	}
	return s.opt.Admin
}

// adminReady: admin mode is on and the helper is set up (new control sessions start in admin mode).
func (s *Server) adminReady() bool {
	return s.cfg.Get().ScreenAdmin && s.adminHelper().Installed()
}

// screenFor is the screen a session uses: the helper's in admin mode, else the normal one.
func (s *Server) screenFor(admin bool) Screen {
	if admin && !s.opt.Demo {
		return &adminScreen{s: s}
	}
	return s.opt.Screen
}

// adminFallback logs (now and then) that admin mode fell back to the normal screen.
func (s *Server) adminFallback(err error) {
	st := s.admin()
	st.mu.Lock()
	st.lastErr = err.Error()
	warn := time.Since(st.warned) > adminWarnEvery
	if warn {
		st.warned = time.Now()
	}
	st.mu.Unlock()
	if warn {
		logf("screen: admin helper unavailable (%v): back to normal screen sharing", err)
	}
}

func (s *Server) dialAdmin() (*screenhelper.Client, error) {
	rw, err := s.adminHelper().Dial()
	if err != nil {
		return nil, err
	}
	return screenhelper.NewClient(rw)
}

// adminScreen proxies capture and input to the helper; anything it can't do goes to the normal screen.
type adminScreen struct{ s *Server }

func (a *adminScreen) Monitors() ([]platform.Monitor, error) { return a.s.opt.Screen.Monitors() }

func (a *adminScreen) Open(m platform.Monitor, scale float64) (platform.Grabber, error) {
	c, err := a.s.dialAdmin()
	if err == nil {
		if err = c.Open(m, scale); err == nil {
			return &adminGrabber{a: a, c: c, m: m, scale: scale}, nil
		}
		c.Close()
	}
	a.s.adminFallback(err)
	return a.s.opt.Screen.Open(m, scale)
}

func (a *adminScreen) Input(m platform.Monitor, evs []platform.InputEvent) error {
	st := a.s.admin()
	st.mu.Lock()
	c := st.input
	st.mu.Unlock()
	if c == nil || c.Broken() {
		nc, err := a.s.dialAdmin()
		if err != nil {
			a.s.adminFallback(err)
			return a.s.opt.Screen.Input(m, evs)
		}
		st.mu.Lock()
		if st.input != nil {
			st.input.Close()
		}
		st.input, c = nc, nc
		st.mu.Unlock()
	}
	err := c.Input(m, evs)
	if errors.Is(err, screenhelper.ErrGone) {
		a.s.adminFallback(err)
		return a.s.opt.Screen.Input(m, evs)
	}
	return err
}

// adminGrabber captures through the helper; when the helper goes away it carries on with the normal capture.
type adminGrabber struct {
	a     *adminScreen
	c     *screenhelper.Client
	m     platform.Monitor
	scale float64
	local platform.Grabber // the fallback, once the helper is gone
	hide  bool
}

func (g *adminGrabber) fallback(err error) error {
	g.a.s.adminFallback(err)
	g.c.Close()
	lg, oerr := g.a.s.opt.Screen.Open(g.m, g.scale)
	if oerr != nil {
		return oerr
	}
	if h, ok := lg.(platform.CursorHider); ok {
		h.HideCursor(g.hide)
	}
	g.local = lg
	return nil
}

func (g *adminGrabber) GrabRaw() (platform.Frame, error) {
	if g.local == nil {
		f, err := g.c.GrabRaw()
		if err == nil || !errors.Is(err, screenhelper.ErrGone) && !errors.Is(err, screenhelper.ErrProtocol) {
			return f, err
		}
		if err := g.fallback(err); err != nil {
			return platform.Frame{}, err
		}
	}
	if rg, ok := g.local.(platform.RawGrabber); ok {
		return rg.GrabRaw()
	}
	img, err := g.local.Grab()
	if err != nil {
		return platform.Frame{}, err
	}
	return platform.Frame{Pix: img.Pix, Stride: img.Stride, W: img.Rect.Dx(), H: img.Rect.Dy()}, nil
}

func (g *adminGrabber) Grab() (*image.RGBA, error) {
	if g.local == nil {
		img, err := g.c.Grab()
		if err == nil || !errors.Is(err, screenhelper.ErrGone) && !errors.Is(err, screenhelper.ErrProtocol) {
			return img, err
		}
		if err := g.fallback(err); err != nil {
			return nil, err
		}
	}
	return g.local.Grab()
}

func (g *adminGrabber) HideCursor(hide bool) {
	g.hide = hide
	if g.local != nil {
		if h, ok := g.local.(platform.CursorHider); ok {
			h.HideCursor(hide)
		}
		return
	}
	g.c.HideCursor(hide)
}

// Reopen captures another monitor layout through the same screen (recheck in tiles.go).
func (g *adminGrabber) Reopen(m platform.Monitor, scale float64) (platform.Grabber, error) {
	ng, err := g.a.Open(m, scale)
	if err == nil {
		if h, ok := ng.(platform.CursorHider); ok && g.hide {
			h.HideCursor(true)
		}
	}
	return ng, err
}

func (g *adminGrabber) Close() {
	if g.local != nil {
		g.local.Close()
	}
	g.c.Close()
}

var (
	_ platform.RawGrabber  = (*adminGrabber)(nil)
	_ platform.CursorHider = (*adminGrabber)(nil)
)

// reopener is a Grabber that re-opens itself through the screen it came from.
type reopener interface {
	Reopen(m platform.Monitor, scale float64) (platform.Grabber, error)
}

// ---- API ---------------------------------------------------------------------------------------------------

type adminView struct {
	Supported bool   `json:"supported"`
	Installed bool   `json:"installed"`
	On        bool   `json:"on"`
	Error     string `json:"error,omitempty"`
}

func (s *Server) adminView(errMsg string) adminView {
	h := s.adminHelper()
	v := adminView{Supported: h.Supported()}
	if v.Supported {
		v.Installed = h.Installed()
		v.On = v.Installed && s.cfg.Get().ScreenAdmin
	}
	v.Error = errMsg
	return v
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/screen/admin", s.localOnly(s.screenAdminGet))
		s.mux.Handle("PUT /api/screen/admin", s.localOnly(s.screenAdminPut))
		s.mux.Handle("DELETE /api/screen/admin", s.localOnly(s.screenAdminDelete))
		s.mux.Handle("POST /api/screen/admin/session", s.devSoft(auth.PermScreenControl, s.screenAdminSession))
		s.cfg.Watch(s.adminConfig)
	})
}

// screenAdminGet: GET /api/screen/admin → {"supported","installed","on","error"?}.
func (s *Server) screenAdminGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.adminView(""))
}

func (s *Server) setScreenAdmin(on bool) error {
	_, err := s.cfg.Update(func(c *config.Config) error { c.ScreenAdmin = on; return nil })
	return err
}

// screenAdminPut: PUT /api/screen/admin {"on"} → the view. Turning it on the first time sets the helper up, which
// shows Windows' UAC prompt on this PC and answers once it was answered (at most about a minute: after that the
// setup still turns admin mode on when the prompt is accepted).
func (s *Server) screenAdminPut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On *bool `json:"on"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.On == nil {
		writeErr(w, http.StatusBadRequest, `"on" is required`)
		return
	}
	h := s.adminHelper()
	if !*in.On {
		if err := s.setScreenAdmin(false); err != nil {
			writeJSON(w, http.StatusOK, s.adminView(err.Error()))
			return
		}
		logf("screen: admin mode off")
		writeJSON(w, http.StatusOK, s.adminView(""))
		return
	}
	if !h.Supported() {
		writeJSON(w, http.StatusOK, s.adminView(platform.ErrScreenAdminUnsupported.Error()))
		return
	}
	if !h.Installed() {
		st := s.admin()
		st.mu.Lock()
		busy := st.installing
		st.installing = true
		st.mu.Unlock()
		if busy {
			writeJSON(w, http.StatusOK, s.adminView("Windows' permission prompt is already open on this PC"))
			return
		}
		http.NewResponseController(w).SetWriteDeadline(time.Now().Add(adminInstallWait + 15*time.Second))
		done := make(chan error, 1)
		go func() {
			err := h.Install()
			st.mu.Lock()
			st.installing = false
			st.mu.Unlock()
			if err == nil {
				logf("screen: admin screen helper set up")
				err = s.setScreenAdmin(true)
			} else {
				logf("screen: admin screen helper not set up: %v", err)
			}
			done <- err
		}()
		select {
		case err := <-done:
			if err != nil {
				writeJSON(w, http.StatusOK, s.adminView(adminInstallError(err)))
				return
			}
		case <-time.After(adminInstallWait):
			writeJSON(w, http.StatusOK, s.adminView("Still waiting for Windows' permission prompt on this PC: answer it there"))
			return
		}
	} else if err := s.setScreenAdmin(true); err != nil {
		writeJSON(w, http.StatusOK, s.adminView(err.Error()))
		return
	}
	logf("screen: admin mode on")
	writeJSON(w, http.StatusOK, s.adminView(""))
}

func adminInstallError(err error) string {
	switch {
	case errors.Is(err, platform.ErrScreenAdminDeclined):
		return "Windows didn't allow it: the permission prompt was declined"
	case errors.Is(err, platform.ErrScreenAdminUnsupported):
		return err.Error()
	}
	return "Couldn't set up admin mode: " + err.Error()
}

// screenAdminDelete: DELETE /api/screen/admin → the view: turns admin mode off and removes the helper (Windows asks
// for permission once more).
func (s *Server) screenAdminDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.setScreenAdmin(false); err != nil {
		writeJSON(w, http.StatusOK, s.adminView(err.Error()))
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(adminInstallWait + 15*time.Second))
	st := s.admin()
	st.mu.Lock()
	if st.input != nil {
		st.input.Close()
		st.input = nil
	}
	st.mu.Unlock()
	if err := s.adminHelper().Uninstall(); err != nil {
		msg := err.Error()
		if errors.Is(err, platform.ErrScreenAdminDeclined) {
			msg = "Windows didn't allow it: the permission prompt was declined"
		}
		writeJSON(w, http.StatusOK, s.adminView(msg))
		return
	}
	logf("screen: admin screen helper removed")
	writeJSON(w, http.StatusOK, s.adminView(""))
}

// screenAdminSession: POST /api/screen/admin/session?session=… {"on"} → {"admin"}: a control session switches
// admin mode for itself (only while admin mode is on and set up on this PC). A running stream is handed over, so
// the viewer's next stream captures the other way; input switches at once.
func (s *Server) screenAdminSession(w http.ResponseWriter, r *http.Request) {
	if aerr := s.screenOn(); aerr != nil {
		writeErr(w, aerr.code, aerr.msg)
		return
	}
	var in struct {
		On bool `json:"on"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.On && !s.adminReady() {
		writeErr(w, http.StatusConflict, "Turn on Admin mode once in Orbit on "+s.cfg.Get().Name+" (Settings → Screen sharing)")
		return
	}
	s.screenMu.Lock()
	ss, aerr := s.sessionOf(r)
	if aerr == nil && !ss.control {
		aerr = &apiError{http.StatusForbidden, "this screen session is view-only"}
	}
	if aerr != nil {
		s.screenMu.Unlock()
		writeErr(w, aerr.code, aerr.msg)
		return
	}
	changed := ss.admin != in.On
	ss.admin = in.On
	name := ss.name
	if changed {
		s.handOver(ss) // unlocks while waiting
	}
	s.screenMu.Unlock()
	if changed {
		if in.On {
			logf("screen: admin session started (%s)", name)
		} else {
			logf("screen: admin mode off for a session (%s)", name)
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"admin": in.On})
}

// adminConfig: admin mode turned off ends it for every session (their streams are handed over).
func (s *Server) adminConfig(old, new config.Config) {
	if !old.ScreenAdmin || new.ScreenAdmin {
		return
	}
	s.screenMu.Lock()
	for _, ss := range s.ext().screen.byHash {
		if ss.admin {
			ss.admin = false
			if ss.streaming && ss.stop != nil {
				ss.keep = true
				ss.stop()
			}
		}
	}
	s.screenMu.Unlock()
	st := s.admin()
	st.mu.Lock()
	if st.input != nil {
		st.input.Close()
		st.input = nil
	}
	st.mu.Unlock()
}
