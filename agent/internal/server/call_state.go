// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"net/http"
	"slices"
	"sync"
	"time"

	"orbit/internal/auth"
	"orbit/internal/model"
)

// The v3 call state machine (docs/V3-API.md 4, docs/REDESIGN.md 6). Every call has one owner — s.calls.op —
// and its state is derived from the entry calls.go keeps:
//
//	ringing ──answer──▶ answering ──phone offhook──▶ active
//	   └──decline / answered elsewhere / missed──▶ ended
//	active ──idle──▶ ended (published once, then gone from "calls")
//
// callsChanged runs after every change: it publishes "call" for each call whose view changed (and "ended" for
// each call that went), "calls" when the list changed, pauses / resumes media and refreshes the call island.

// v3 call states.
const (
	stateRinging   = "ringing"
	stateAnswering = "answering"
	stateActive    = "active"
	stateEnded     = "ended"
)

// Call is one call on the v3 event stream (docs/V3-API.md 4). Its audio is always on the phone.
type Call struct {
	PhoneID   string    `json:"phoneId"`
	PhoneName string    `json:"phoneName"`
	CallID    string    `json:"callId,omitempty"`
	Name      string    `json:"name,omitempty"`
	Number    string    `json:"number,omitempty"`
	Incoming  bool      `json:"incoming"`
	State     string    `json:"state"`
	Since     time.Time `json:"since"`
}

// publishedCall is what the stream was told last about a phone's call.
type publishedCall struct {
	e *callEntry
	c Call
}

func init() {
	snapshotParts = append(snapshotParts, func(s *Server, r *http.Request, snap map[string]any) {
		if s.moduleOn("calls") && callViewer(peerOf(r)) {
			snap["calls"] = s.v3Calls()
		}
	})
	extraRoutes = append(extraRoutes, func(s *Server) {
		if s.opt.CallPopup != nil { // the Windows app: the call island replaces the popup and takes tel: links
			s.registerIsland()
		}
	})
}

// callViewer: who may see calls (numbers, names) — like GET /api/calls: the local session and PCs with the
// telephony permission.
func callViewer(p *auth.Peer) bool {
	return p != nil && (p.Local || auth.IsPC(p.Kind)) && p.Can(auth.PermTelephony) == auth.Allow
}

// state is e's v3 state (calls.mu held).
func (e *callEntry) state() string {
	switch {
	case e.info.State == model.CallRinging && !e.answered:
		return stateRinging
	case e.info.State == model.CallRinging:
		return stateAnswering
	}
	return stateActive
}

// callView is e as the stream shows it (calls.mu held).
func (s *Server) callView(e *callEntry) Call {
	return Call{PhoneID: e.info.PhoneID, PhoneName: e.info.PhoneName, CallID: e.info.CallID, Name: e.info.Name,
		Number: e.info.Number, Incoming: e.info.Incoming, State: e.state(), Since: e.info.Since}
}

// views snapshots every call's view with its entry.
func (s *Server) views() map[string]publishedCall {
	out := map[string]publishedCall{}
	s.calls.mu.Lock()
	for id, e := range s.calls.m {
		out[id] = publishedCall{e, s.callView(e)}
	}
	s.calls.mu.Unlock()
	for id, p := range out { // the contacts cache names numbers the phone didn't (its own lock)
		if p.c.Name == "" && p.c.Number != "" {
			p.c.Name = s.cts.name(p.c.PhoneID, p.c.Number)
			out[id] = p
		}
	}
	return out
}

func sortCalls(m map[string]publishedCall) []Call {
	calls := make([]Call, 0, len(m))
	for _, p := range m {
		calls = append(calls, p.c)
	}
	slices.SortFunc(calls, func(a, b Call) int { return cmp.Or(a.Since.Compare(b.Since), cmp.Compare(a.PhoneID, b.PhoneID)) })
	return calls
}

// v3Calls lists the current calls, oldest first.
func (s *Server) v3Calls() []Call { return sortCalls(s.views()) }

// callsChanged publishes what changed, pauses or resumes media, and refreshes the call island (or the v2 popup).
func (s *Server) callsChanged() {
	s.publishCalls()
	if s.islandOn() {
		s.refreshIslandLater()
	} else if s.opt.OnCalls != nil {
		go s.opt.OnCalls()
	}
}

// publishCalls diffs the calls against what the stream was told last.
func (s *Server) publishCalls() {
	s.calls.pubMu.Lock()
	defer s.calls.pubMu.Unlock()
	cur := s.views()
	listChanged := false
	now := s.now()
	for id, p := range s.calls.pub {
		if n, ok := cur[id]; ok && n.e == p.e {
			continue
		}
		ended := p.c
		ended.State = stateEnded
		logf("call: %s: ended after %v", ended.PhoneName, now.Sub(ended.Since).Round(time.Second))
		s.publishCall("call", ended)
		listChanged = true
	}
	ids := make([]string, 0, len(cur))
	for id := range cur {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		n := cur[id]
		p, ok := s.calls.pub[id]
		if !ok || p.e != n.e {
			listChanged = true
		} else if p.c == n.c {
			continue
		}
		s.publishCall("call", n.c)
	}
	if listChanged {
		s.publishCall("calls", map[string][]Call{"calls": sortCalls(cur)})
	}
	was, is := inProgress(s.calls.pub), inProgress(cur)
	s.calls.pub = cur
	switch {
	case is && !was:
		s.pauseMedia()
	case !is && was:
		s.resumeMedia()
	}
}

// publishCall sends a call event to the subscribers that may see calls (callViewer, like GET /api/calls).
func (s *Server) publishCall(typ string, data any) {
	s.events.publishWith(typ, func(sub *eventSub) (any, bool) { return data, callViewer(sub.peer) })
}

// inProgress: some call was answered (here, on the phone or elsewhere) or placed.
func inProgress(m map[string]publishedCall) bool {
	for _, p := range m {
		if p.c.State != stateRinging {
			return true
		}
	}
	return false
}

// ---- media ---------------------------------------------------------------------------------------------

// callMedia remembers what Orbit paused for a call, so only that is resumed. Pause and resume run one at a
// time, in order, off the call lock (the media session is WinRT and may take a moment).
type callMedia struct {
	mu      sync.Mutex
	queue   []func()
	running bool
	paused  string // AUMID of the session Orbit paused ("" = none)
}

func (m *callMedia) do(f func()) {
	m.mu.Lock()
	m.queue = append(m.queue, f)
	if !m.running {
		m.running = true
		go m.run()
	}
	m.mu.Unlock()
}

func (m *callMedia) run() {
	for {
		m.mu.Lock()
		if len(m.queue) == 0 {
			m.running = false
			m.mu.Unlock()
			return
		}
		f := m.queue[0]
		m.queue = m.queue[1:]
		m.mu.Unlock()
		f()
	}
}

// idle reports whether no pause/resume is queued or running (tests).
func (m *callMedia) idle() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.running && len(m.queue) == 0
}

// pauseMedia pauses this PC's media when it is playing and remembers it (a call started).
func (s *Server) pauseMedia() {
	if s.opt.Demo {
		return
	}
	m := &s.calls.media
	m.do(func() {
		info, err := mediaNow(s.mediaArtKey())
		if err != nil || info == nil || info.State != model.MediaPlaying {
			return
		}
		s.markOrbitMedia()
		if err := mediaDo(model.MediaPause, 0); err != nil {
			logf("call: pausing media: %v", err)
			return
		}
		logf("call: paused %s for the call", cmp.Or(info.App, "media"))
		m.paused = cmp.Or(info.AUMID, "?")
	})
}

// resumeMedia plays again what pauseMedia paused — only when that same app is still the paused session (the
// last call ended).
func (s *Server) resumeMedia() {
	if s.opt.Demo {
		return
	}
	m := &s.calls.media
	m.do(func() {
		paused := m.paused
		m.paused = ""
		if paused == "" {
			return
		}
		info, err := mediaNow(s.mediaArtKey())
		if err != nil || info == nil || info.State != model.MediaPaused || cmp.Or(info.AUMID, "?") != paused {
			logf("call: not resuming media (it changed during the call)")
			return
		}
		s.markOrbitMedia() // a resume is never a play-start other devices follow (docs/SYNC.md 3)
		if err := mediaDo(model.MediaPlay, 0); err != nil {
			logf("call: resuming media: %v", err)
			return
		}
		logf("call: resumed %s", cmp.Or(info.App, "media"))
	})
}

// mediaArtKey is the track whose art the media cache has, so reading the session doesn't read the art again.
func (s *Server) mediaArtKey() string {
	s.media.mu.Lock()
	defer s.media.mu.Unlock()
	return s.media.artKey
}
