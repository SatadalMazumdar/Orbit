// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"orbit/internal/model"
	"orbit/internal/platform"
)

// Mute while listening (PROTOCOL 29.2 "mute"): a phone listening to this PC can ask for this PC's speakers to be
// muted, so the sound isn't heard twice (PC speakers and phone). The default endpoint is muted only when it wasn't
// already, and unmuted again when the last listening phone lets go (its stream ends any way, it asks for sound
// back, or Orbit quits). A marker file covers a crash in between: the next start unmutes and removes it.

// listenMuteMarker is where "Orbit muted this PC" survives a crash ("" = no marker; tests).
var listenMuteMarker = func() string { return filepath.Join(platform.DataDir(), "listen-muted") }

type endpointMute struct {
	mu      sync.Mutex
	holders map[*activeLink]bool
	did     bool          // Orbit muted the endpoint (it wasn't muted before)
	vc      VolumeControl // the endpoint Orbit muted
}

var speakerMute = &endpointMute{holders: map[*activeLink]bool{}}

// hold mutes the endpoint for l (first holder only reads and mutes); false when it couldn't.
func (m *endpointMute) hold(vc VolumeControl, l *activeLink) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.holders[l] {
		return true
	}
	if len(m.holders) == 0 {
		_, muted, err := vc.Volume()
		if err != nil {
			return false
		}
		if !muted {
			if err := vc.SetMute(true); err != nil {
				return false
			}
			m.did, m.vc = true, vc
			writeMarker(true)
		}
	}
	m.holders[l] = true
	return true
}

// release lets go of l; the last holder unmutes when Orbit did the muting.
func (m *endpointMute) release(l *activeLink) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.holders[l] {
		return
	}
	delete(m.holders, l)
	if len(m.holders) == 0 {
		m.unmuteLocked()
	}
}

// restore drops every holder and unmutes (Orbit quits).
func (m *endpointMute) restore() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.holders)
	m.unmuteLocked()
}

func (m *endpointMute) unmuteLocked() {
	if m.did && m.vc != nil {
		if err := m.vc.SetMute(false); err != nil {
			logf("phone link: unmute speakers: %v", err)
		}
	}
	if m.did {
		writeMarker(false)
	}
	m.did, m.vc = false, nil
}

func writeMarker(on bool) {
	p := listenMuteMarker()
	if p == "" {
		return
	}
	if on {
		_ = os.WriteFile(p, []byte("1"), 0o600)
	} else {
		_ = os.Remove(p)
	}
}

// recoverListenMute: a previous run muted this PC for a listening phone and didn't get to unmute it (crash).
func recoverListenMute(vc VolumeControl) {
	p := listenMuteMarker()
	if p == "" {
		return
	}
	if _, err := os.Stat(p); err != nil {
		return
	}
	if _, muted, err := vc.Volume(); err == nil && muted {
		_ = vc.SetMute(false)
		logf("phone link: unmuted the speakers a previous run muted for a listening phone")
	}
	_ = os.Remove(p)
}

// listenMute holds (on) or releases this PC's speaker mute for the running listen link l; reports whether l holds it.
func (s *Server) listenMute(l *activeLink, on bool) bool {
	h := s.plink()
	if !on || s.opt.Demo || s.opt.Volume == nil {
		speakerMute.release(l)
		h.mu.Lock()
		l.muted = false
		h.mu.Unlock()
		return false
	}
	ok := speakerMute.hold(s.opt.Volume, l)
	h.mu.Lock()
	l.muted = ok
	h.mu.Unlock()
	return ok
}

// postListenMute: POST /api/phone/link/listen/mute {"on":bool} — the listening phone mutes this PC's speakers or
// gives their sound back mid-stream → {"ok":true,"muted":bool}. 409 when this phone isn't listening.
func (s *Server) postListenMute(w http.ResponseWriter, r *http.Request) {
	p := peerOf(r)
	if !linkPhone(p) {
		writeErr(w, http.StatusForbidden, "only paired phones use media links")
		return
	}
	var in struct {
		On bool `json:"on"`
	}
	r.Body = http.MaxBytesReader(baseWriter(w), r.Body, maxLinkReq)
	if !decode(w, r, &in) {
		return
	}
	l, ok := s.plink().running(p.DeviceID, model.LinkListen)
	if !ok {
		writeErr(w, http.StatusConflict, "not listening to "+s.cfg.Name())
		return
	}
	muted := s.listenMute(l, in.On)
	if in.On && !muted {
		writeErr(w, http.StatusConflict, s.cfg.Name()+" couldn't mute its speakers")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "muted": muted})
}
