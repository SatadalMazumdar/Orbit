// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"orbit/internal/config"
	"orbit/internal/platform"
)

// Privacy mode and pausing Orbit (PROTOCOL 48).
//
// Privacy mode keeps personal content off this PC's screen and out of the event stream: phone notifications don't
// pop up, one-time codes and order cards stay off the island, and mirrored notifications aren't sent to the
// dashboard or other subscribers (they still land in the feed, so nothing is lost). It's on while the user turns it
// on by hand, and by itself while this screen is shared — in a meeting app or browser (platform.ScreenShareApp) or
// with a paired device through Orbit — unless privacy.autoOff.
//
// A pause turns Orbit off for a while: nothing pops up or rings, no message goes out or comes in, and paired
// devices can't reach or control this PC (503 with "paused"). The dashboard on this PC keeps working, to resume.

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/privacy", s.localOnly(s.getPrivacy))
		s.mux.Handle("PUT /api/privacy", s.localOnly(s.putPrivacy))
		s.mux.Handle("PUT /api/pause", s.localOnly(s.putPause))
		s.mux.Handle("DELETE /api/pause", s.localOnly(s.deletePause))
	})
}

// Swapped by tests.
var (
	shareDetect = platform.ScreenShareApp // the app sharing this screen now ("" = none)
	privacyTick = 3 * time.Second
)

type privacyState struct {
	mu      sync.Mutex
	sharing string      // the app sharing this screen at the last look ("" = none)
	last    privacyView // the view published last
}

var privacyOf sync.Map // *Server → *privacyState

func (s *Server) priv() *privacyState {
	v, _ := privacyOf.LoadOrStore(s, &privacyState{})
	return v.(*privacyState)
}

type privacyView struct {
	On          bool       `json:"on"`          // privacy mode is on now
	Manual      bool       `json:"manual"`      // turned on by hand
	Auto        bool       `json:"auto"`        // turns on by itself while this screen is shared
	Sharing     bool       `json:"sharing"`     // this screen is shared now
	SharingWith string     `json:"sharingWith"` // with what ("Zoom", "a phone through Orbit"), "" when unknown or not shared
	Paused      bool       `json:"paused"`
	PausedUntil *time.Time `json:"pausedUntil"`
}

// sharingWith: what this screen is shared with now — a paired device's screen session, else the app the last look
// found; "" = not shared.
func (s *Server) sharingWith() string {
	s.screenMu.Lock()
	name := ""
	for _, ss := range s.ext().screen.byHash {
		if !ss.local && ss.streaming {
			name = ss.name
			break
		}
	}
	s.screenMu.Unlock()
	if name != "" {
		return name + " through Orbit"
	}
	st := s.priv()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.sharing
}

func (s *Server) privacyView() privacyView {
	p := s.cfg.Get().Privacy
	with := s.sharingWith()
	v := privacyView{Manual: p.On, Auto: !p.AutoOff, Sharing: with != "", SharingWith: with}
	v.On = v.Manual || v.Auto && v.Sharing
	if p.Paused(s.opt.Now()) {
		v.Paused, v.PausedUntil = true, p.PausedUntil
	}
	return v
}

// privacyOn: privacy mode is on now.
func (s *Server) privacyOn() bool { return s.privacyView().On }

// paused: Orbit is paused now.
func (s *Server) paused() bool { return s.cfg.Get().Privacy.Paused(s.opt.Now()) }

// publishPrivacy tells the dashboard when the view changed (and logs the changes that matter).
func (s *Server) publishPrivacy() {
	v := s.privacyView()
	st := s.priv()
	st.mu.Lock()
	old := st.last
	changed := v.On != old.On || v.Manual != old.Manual || v.Auto != old.Auto || v.SharingWith != old.SharingWith ||
		v.Paused != old.Paused || !timeEq(v.PausedUntil, old.PausedUntil)
	st.last = v
	st.mu.Unlock()
	if !changed {
		return
	}
	if v.On != old.On {
		why := "turned on"
		if !v.Manual && v.Sharing {
			why = "this screen is shared with " + v.SharingWith
		}
		if v.On {
			logf("privacy mode on (%s)", why)
		} else {
			logf("privacy mode off")
		}
	}
	if v.Paused != old.Paused {
		if v.Paused {
			logf("Orbit paused until %s", v.PausedUntil.Local().Format("15:04"))
		} else {
			logf("Orbit resumed")
		}
	}
	s.events.PublishLocal("privacy", v)
}

func timeEq(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

// watchPrivacy looks for screen sharing and the end of a pause every privacyTick.
func (s *Server) watchPrivacy(ctx context.Context) {
	t := time.NewTicker(privacyTick)
	defer t.Stop()
	for {
		app := ""
		if !s.cfg.Get().Privacy.AutoOff {
			app = shareDetect()
		}
		st := s.priv()
		st.mu.Lock()
		st.sharing = app
		st.mu.Unlock()
		s.publishPrivacy()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) getPrivacy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.privacyView())
}

// putPrivacy: {"on":bool,"auto":bool}, either may be left out.
func (s *Server) putPrivacy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On   *bool `json:"on"`
		Auto *bool `json:"auto"`
	}
	if !decode(w, r, &in) {
		return
	}
	if _, err := s.cfg.Update(func(c *config.Config) error {
		if in.On != nil {
			c.Privacy.On = *in.On
			if !*in.On && in.Auto == nil && !c.Privacy.AutoOff && s.sharingWith() != "" {
				c.Privacy.AutoOff = true // off while sharing means off (the switch, like the shortcut)
			}
		}
		if in.Auto != nil {
			c.Privacy.AutoOff = !*in.Auto
		}
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "couldn't save config: "+err.Error())
		return
	}
	if in.Auto != nil && !*in.Auto { // forget what the last look found
		st := s.priv()
		st.mu.Lock()
		st.sharing = ""
		st.mu.Unlock()
	}
	s.publishPrivacy()
	writeJSON(w, http.StatusOK, s.privacyView())
}

// TogglePrivacy turns privacy mode on or off by hand (the Home and island shortcut). Turning it off while this
// screen is shared also turns off the automatic switch, so it stays off.
func (s *Server) TogglePrivacy() error {
	on := !s.privacyOn()
	_, err := s.cfg.Update(func(c *config.Config) error {
		c.Privacy.On = on
		if !on && !c.Privacy.AutoOff && s.sharingWith() != "" {
			c.Privacy.AutoOff = true // off while sharing means off: the user asked for it
		}
		return nil
	})
	s.publishPrivacy()
	return err
}

// putPause: {"hours":1–24} (or {"minutes":n}) pauses Orbit from now.
func (s *Server) putPause(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hours   float64 `json:"hours"`
		Minutes float64 `json:"minutes"`
	}
	if !decode(w, r, &in) {
		return
	}
	d := time.Duration(in.Hours*float64(time.Hour)) + time.Duration(in.Minutes*float64(time.Minute))
	if d < time.Minute || d > config.MaxPause {
		writeErr(w, http.StatusBadRequest, "pause for 1 minute to 24 hours")
		return
	}
	until := s.opt.Now().Add(d).UTC().Truncate(time.Second)
	if _, err := s.cfg.Update(func(c *config.Config) error { c.Privacy.PausedUntil = &until; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, "couldn't save config: "+err.Error())
		return
	}
	s.publishPrivacy()
	writeJSON(w, http.StatusOK, s.privacyView())
}

func (s *Server) deletePause(w http.ResponseWriter, r *http.Request) {
	if _, err := s.cfg.Update(func(c *config.Config) error { c.Privacy.PausedUntil = nil; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, "couldn't save config: "+err.Error())
		return
	}
	s.publishPrivacy()
	writeJSON(w, http.StatusOK, s.privacyView())
}

// refusePaused answers a paired device while Orbit is paused: 503 with when it's back.
func (s *Server) refusePaused(w http.ResponseWriter) {
	c := s.cfg.Get()
	until := c.Privacy.PausedUntil.Local()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", "300")
	w.WriteHeader(http.StatusServiceUnavailable)
	json.NewEncoder(w).Encode(map[string]any{
		"error":  "Orbit is paused on " + nonEmpty(c.Name, "this PC") + " until " + until.Format("3:04 PM") + ".",
		"paused": true, "until": c.Privacy.PausedUntil,
	})
}
