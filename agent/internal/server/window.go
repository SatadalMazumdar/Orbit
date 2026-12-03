// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"orbit/internal/platform"
)

// The dashboard window grows while it shows another PC's screen (RustDesk-like) and goes back afterwards.
// Local session only.

// setWindowView sets the native window's mode; tests replace it.
var setWindowView = platform.SetWindowView

// openPopout / closePopout show and close the pop-out window; tests replace them.
var (
	openPopout  = platform.OpenPopout
	closePopout = platform.ClosePopout
)

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("POST /api/app/window", s.localOnly(s.appWindow))
		s.mux.Handle("POST /api/app/intent", s.localOnly(s.appIntent))
		s.mux.Handle("POST /api/app/popout", s.localOnly(s.appPopout))
	})
}

// appWindow: POST /api/app/window {"mode":"screen"|"normal"|"full"|"app","title"?,"w"?,"h"?} → {"ok":true,"native"}
// (PROTOCOL 20.6); native false = the page goes full screen itself.
func (s *Server) appWindow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Mode  string `json:"mode"`
		Title string `json:"title"`
		W     int    `json:"w"`
		H     int    `json:"h"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch in.Mode {
	case "screen", "normal", "full", "app":
	default:
		writeErr(w, http.StatusBadRequest, `mode must be "screen", "normal", "full" or "app"`)
		return
	}
	if len(in.Title) > 256 {
		in.Title = in.Title[:256]
	}
	native := setWindowView(platform.WindowView{Mode: in.Mode, Title: cleanTitle(in.Title), W: min(max(in.W, 0), 16384), H: min(max(in.H, 0), 16384)})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "native": native})
}

// appPopout: POST /api/app/popout (local dashboard) — the screen viewer in a window of its own, so the Orbit window
// stays usable during a session (PROTOCOL 20.6):
//
//	{"kind":"screen"|"mirror","device","session"?} → {"ok":true,"native"}: opens it (replacing one showing) at a fresh
//	  launch URL whose fragment says what to show; native false = no pop-out here (the page keeps the viewer). The
//	  token opens the pop-out unlocked (the caller is), so the app lock doesn't ask again there. session: the screen
//	  session the Orbit window let go of (POST …/screen/release): the pop-out streams on it, so the other PC doesn't ask
//	  its user again.
//	{"close":true} → closes it (the viewer there was closed).
//	{"show":"orbit"} → brings the Orbit window up (from the pop-out).
func (s *Server) appPopout(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind    string `json:"kind"`
		Device  string `json:"device"`
		Session string `json:"session"`
		Close   bool   `json:"close"`
		Show    string `json:"show"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch {
	case in.Close:
		closePopout()
	case in.Show == "orbit":
		if s.opt.OnShow != nil {
			s.opt.OnShow()
		}
	default:
		if in.Kind != "screen" && in.Kind != "mirror" {
			writeErr(w, http.StatusBadRequest, `kind must be "screen" or "mirror"`)
			return
		}
		if in.Device == "" || len(in.Device) > 128 {
			writeErr(w, http.StatusBadRequest, "device required")
			return
		}
		if len(in.Session) > 128 || strings.ContainsFunc(in.Session, func(r rune) bool { return !tokenChar(r) }) {
			writeErr(w, http.StatusBadRequest, "bad session")
			return
		}
		// localOnly let the caller in, so its session is unlocked; the new window shares the cookie jar, so its
		// session replaces the caller's cookie there too: it must not come up locked.
		u := s.launchURL(s.checkSession(r) == sessionOK) + "&pop=" + in.Kind + "&dev=" + url.QueryEscape(in.Device)
		if in.Session != "" {
			u += "&ses=" + in.Session
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "native": openPopout(u)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// tokenChar: a character of a token (auth.NewToken: base64url).
func tokenChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_'
}

// cleanTitle drops control characters from a window title.
func cleanTitle(t string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, t)
}

// intent is what the window shows next: the tray's "Notifications" and a notification toast click set it, then show
// the window; the page reads (and clears) it when it starts or gets the focus. It expires so a late read can't
// surprise anyone.
type intent struct {
	mu   sync.Mutex
	open string
	at   time.Time
}

const intentTTL = time.Minute

// ShowNotifications shows the window with the notification centre open.
func (s *Server) ShowNotifications() {
	s.WantNotifications()
	if s.opt.OnShow != nil {
		s.opt.OnShow()
	}
}

// WantNotifications makes the window open the notification centre when it shows next (the tray flyout).
func (s *Server) WantNotifications() { s.want(IntentNotifs) }

// want leaves an intent for the window's next read (shell.go: Show).
func (s *Server) want(open string) {
	s.intent.mu.Lock()
	s.intent.open, s.intent.at = open, s.now()
	s.intent.mu.Unlock()
}

// appIntent: POST /api/app/intent → {"open":"notifs"|"screen"|"device:<id>"|""}, once.
func (s *Server) appIntent(w http.ResponseWriter, r *http.Request) {
	s.intent.mu.Lock()
	open := s.intent.open
	if s.now().Sub(s.intent.at) > intentTTL {
		open = ""
	}
	s.intent.open = ""
	s.intent.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"open": open})
}
