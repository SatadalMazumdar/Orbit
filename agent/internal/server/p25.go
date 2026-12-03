// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"orbit/internal/auth"
	"orbit/internal/model"
)

// Calendar on the island, timers & Pomodoro, focus (docs/PROTOCOL.md 25): timers.go, calendar.go, focus.go.
// Everything is in memory (the two settings live in config: island.meetings*, focus).

// p25State is the three features' state on one Server.
type p25State struct {
	mu sync.Mutex
	// timers (timers.go)
	timers   map[string]*model.Timer
	gone     map[string]time.Time // stopped timers: id → the stop's at (an older update doesn't bring them back)
	hidden   map[string]string    // timer id → the card it had when × hid it (it comes back when that changes)
	tick     func() bool          // stops the next phase-end timer
	noticeAt map[string]string    // timer id → the last phase end noticed ("phase/state")
	// calendar (calendar.go)
	cal      map[string]calBox    // phone id → its events
	reminded map[string]string    // event key → the card shown ("soon" / "now")
	snoozed  map[string]time.Time // event key → back then
	calStop  func() bool
	// focus (focus.go)
	focus   focusState
	rings   []ringSeen        // incoming calls of the last few minutes (repeat callers)
	quiet   map[string]string // phone id → the call id kept off this PC during focus
	apps    map[string]string // package → app name, from mirrored notifications
	endStop func() bool
}

var p25Of sync.Map // *Server → *p25State

func (s *Server) p25() *p25State {
	v, _ := p25Of.LoadOrStore(s, &p25State{})
	return v.(*p25State)
}

// islandRunning: this app runs a media island (StartMediaIsland), so cards can show.
var islandRunning atomic.Bool

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/timers", s.localOnly(s.getTimers))
		s.mux.Handle("POST /api/timers", s.localOnly(s.postTimer))
		s.mux.Handle("POST /api/timers/{id}", s.localOnly(s.postTimerAction))
		s.mux.Handle("DELETE /api/timers/{id}", s.localOnly(s.deleteTimer))
		s.mux.Handle("GET /api/calendar", s.localOnly(s.getCalendar))
		// a paired phone starts / ends focus everywhere through any PC (permission media, like the focus message)
		s.mux.Handle("GET /api/focus", s.dev(auth.PermMedia, s.getFocus))
		s.mux.Handle("POST /api/focus", s.dev(auth.PermMedia, s.postFocus))
		s.mux.Handle("GET /api/focus/apps", s.localOnly(s.getFocusApps))
	})
	snapshotParts = append(snapshotParts, func(s *Server, r *http.Request, snap map[string]any) {
		if p := peerOf(r); p == nil || !p.Local {
			return // the dashboard on this PC only
		}
		snap["timers"] = s.timerList()
		snap["focus"] = s.focusView()
		snap["calendar"] = s.calendarView()
	})
}

// onP25Msg handles calendar_sync, timer and focus messages (msg.go); false = not one of them.
func (s *Server) onP25Msg(m model.Msg) bool {
	switch m.Type {
	case model.MsgCalendarSync:
		s.onCalendarSync(m)
	case model.MsgTimer:
		s.onTimerMsg(m)
	case model.MsgFocus:
		s.onFocusMsg(m)
	default:
		return false
	}
	return true
}

// notAhead keeps a message's at from running ahead of this PC's clock (≤ now + 2 s, the skew SYNC 3 allows; zero =
// now). Unlike clampTime it leaves old times old: an old change must keep losing to newer ones.
func notAhead(at, now time.Time) time.Time {
	if at.IsZero() {
		return now
	}
	if lim := now.Add(2 * time.Second); at.After(lim) {
		return lim
	}
	return at.UTC()
}
