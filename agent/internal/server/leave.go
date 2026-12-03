// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// Leave prep: "I'm leaving now / in 30" (palette, quick launcher, Home and island shortcuts) or a calendar event
// that looks like leaving (a trip, a flight, "Leave for…") starts a plan. Before the time the island shows
// "Leaving in N min" with what is still to do (devices below the battery level that aren't charging, the user's
// own checklist); at the time it says "You are leaving" here and on every paired device. A phone that leaves home
// while a plan is on says it too.
//
//	GET  /api/leave → leaveView
//	POST /api/leave {"in": minutes, "title"?} | {"now": true} | {"cancel": true} | {"done": id, "on": bool} | {"snooze": minutes}
//	PUT  /api/leave/prefs config.LeavePrefs → leaveView

const (
	leaveCardID   = "leave"
	leaveMaxIn    = 24 * 60          // minutes ahead a plan may start
	leaveKeep     = 15 * time.Minute // the plan stays this long after the time
	leaveRefresh  = time.Minute      // the prep card's text is rebuilt this often (batteries change)
	leaveMaxItems = 20
)

type leavePlan struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Title  string    `json:"title"`
	Source string    `json:"source"` // manual | calendar | home
}

type leaveItem struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Kind   string `json:"kind"` // battery | custom
	Done   bool   `json:"done"`
	Device string `json:"device,omitempty"`
	Level  int    `json:"level,omitempty"`
}

type leaveState struct {
	mu      sync.Mutex
	plan    *leavePlan
	done    map[string]bool
	stage   string          // "" | prep | go (what was announced to the phones)
	skipped map[string]bool // calendar event keys the user cancelled
	stop    func() bool
	calStop func() bool
}

var leaveOf sync.Map

func (s *Server) leaveSt() *leaveState {
	v, _ := leaveOf.LoadOrStore(s, &leaveState{})
	return v.(*leaveState)
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/leave", s.localOnly(s.getLeave))
		s.mux.Handle("POST /api/leave", s.localOnly(s.postLeave))
		s.mux.Handle("PUT /api/leave/prefs", s.localOnly(s.putLeavePrefs))
	})
}

// leaveMatch: title (or place) of a calendar event reads like leaving, by the user's keywords (whole words).
func leaveMatch(kws []string, texts ...string) bool {
	norm := func(t string) string {
		return " " + strings.Join(strings.FieldsFunc(strings.ToLower(t), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ") + " "
	}
	for _, t := range texts {
		n := norm(t)
		for _, k := range kws {
			if k = strings.TrimSpace(norm(k)); k != "" && strings.Contains(n, " "+k+" ") {
				return true
			}
		}
	}
	return false
}

// leaveItems is the checklist now: devices low on battery and not charging, then the user's own items.
func (s *Server) leaveItems(p config.LeavePrefs, done map[string]bool) []leaveItem {
	out := []leaveItem{}
	thr := p.BatteryBelow()
	for _, d := range s.reg.Snapshot(false) {
		b := d.Battery
		if b == nil || b.Charging || b.Plugged || b.Level <= 0 || b.Level >= thr || d.Hidden || len(out) == leaveMaxItems {
			continue
		}
		if slices.ContainsFunc(out, func(o leaveItem) bool { return o.Device == d.ID }) {
			continue
		}
		id := "bat:" + d.ID
		out = append(out, leaveItem{ID: id, Kind: "battery", Device: d.ID, Level: b.Level, Done: done[id],
			Text: fmt.Sprintf("Charge %s (%d%%)", cmp.Or(d.Name, "a device"), b.Level)})
	}
	for i, t := range p.List() {
		id := "c:" + strconv.Itoa(i)
		out = append(out, leaveItem{ID: id, Kind: "custom", Text: t, Done: done[id]})
	}
	return out
}

func (s *Server) leaveView() map[string]any {
	st := s.leaveSt()
	p := s.cfg.Get().Leave
	st.mu.Lock()
	var plan *leavePlan
	if st.plan != nil {
		c := *st.plan
		plan = &c
	}
	done := map[string]bool{}
	for k, v := range st.done {
		done[k] = v
	}
	st.mu.Unlock()
	return map[string]any{"plan": plan, "items": s.leaveItems(p, done), "prefs": p.Effective()}
}

func (s *Server) leaveChanged() { s.events.PublishLocal("leave", s.leaveView()) }

func (s *Server) getLeave(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, s.leaveView()) }

func (s *Server) postLeave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		In     *int   `json:"in"`
		Title  string `json:"title"`
		Cancel bool   `json:"cancel"`
		Done   string `json:"done"`
		On     bool   `json:"on"`
		Snooze int    `json:"snooze"`
		Now    bool   `json:"now"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch {
	case in.Cancel:
		s.CancelLeave()
	case in.Now: // the plan that is on moves to now, else a new one
		if !s.LeaveNow() {
			s.StartLeave(0, "")
		}
	case in.Done != "":
		if len(in.Done) > 80 {
			writeErr(w, http.StatusBadRequest, "bad item")
			return
		}
		s.leaveTick(in.Done, in.On)
	case in.Snooze > 0:
		if !s.SnoozeLeave(in.Snooze) {
			writeErr(w, http.StatusConflict, "nothing planned")
			return
		}
	case in.In != nil:
		if *in.In < 0 || *in.In > leaveMaxIn {
			writeErr(w, http.StatusBadRequest, "in: 0–1440 minutes")
			return
		}
		s.StartLeave(*in.In, cleanLabel(in.Title, 80))
	default:
		writeErr(w, http.StatusBadRequest, "in, now, cancel, done or snooze is required")
		return
	}
	writeJSON(w, http.StatusOK, s.leaveView())
}

func (s *Server) putLeavePrefs(w http.ResponseWriter, r *http.Request) {
	var in config.LeavePrefs
	if !decode(w, r, &in) {
		return
	}
	in = in.Clean()
	if _, err := s.cfg.Update(func(c *config.Config) error { c.Leave = in; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.leaveCal()
	s.leaveRun()
	s.leaveChanged()
	writeJSON(w, http.StatusOK, s.leaveView())
}

// StartLeave plans leaving in minutes (0 = now); title "" = "Leaving".
func (s *Server) StartLeave(minutes int, title string) {
	s.startLeave(leavePlan{At: s.now().Add(time.Duration(minutes) * time.Minute), Title: title, Source: "manual"})
}

func (s *Server) startLeave(p leavePlan) {
	p.ID = cmp.Or(p.ID, config.RandomHex(6))
	p.Title = cmp.Or(p.Title, "Leaving")
	st := s.leaveSt()
	st.mu.Lock()
	st.plan, st.done, st.stage = &p, map[string]bool{}, ""
	st.mu.Unlock()
	logf("leave: %s at %s (%s)", p.Title, p.At.Local().Format("15:04"), p.Source)
	s.leaveRun()
	s.leaveChanged()
}

// CancelLeave drops the plan (a calendar one isn't planned again).
func (s *Server) CancelLeave() {
	st := s.leaveSt()
	st.mu.Lock()
	if st.plan != nil && st.plan.Source == "calendar" {
		if st.skipped == nil {
			st.skipped = map[string]bool{}
		}
		st.skipped[st.plan.ID] = true
	}
	st.plan, st.stage = nil, ""
	if st.stop != nil {
		st.stop()
		st.stop = nil
	}
	st.mu.Unlock()
	s.HideCard(leaveCardID)
	s.leaveChanged()
}

// SnoozeLeave moves the time later by minutes.
func (s *Server) SnoozeLeave(minutes int) bool {
	st := s.leaveSt()
	st.mu.Lock()
	if st.plan == nil {
		st.mu.Unlock()
		return false
	}
	base := st.plan.At
	if n := s.now(); base.Before(n) {
		base = n
	}
	st.plan.At = base.Add(time.Duration(min(minutes, 120)) * time.Minute)
	if st.stage == "go" {
		st.stage = "prep"
	}
	st.mu.Unlock()
	s.leaveRun()
	s.leaveChanged()
	return true
}

func (s *Server) leaveTick(id string, on bool) {
	st := s.leaveSt()
	st.mu.Lock()
	if st.done == nil {
		st.done = map[string]bool{}
	}
	if on {
		st.done[id] = true
	} else {
		delete(st.done, id)
	}
	st.mu.Unlock()
	s.leaveRun()
	s.leaveChanged()
}

// leaveRun shows the card for the plan's stage, tells the phones once per stage and wakes up for what is next.
func (s *Server) leaveRun() {
	now := s.now()
	p := s.cfg.Get().Leave
	st := s.leaveSt()
	st.mu.Lock()
	if st.stop != nil {
		st.stop()
		st.stop = nil
	}
	if st.plan == nil {
		st.mu.Unlock()
		return
	}
	plan := *st.plan
	if !now.Before(plan.At.Add(leaveKeep)) {
		st.plan, st.stage = nil, ""
		st.mu.Unlock()
		s.HideCard(leaveCardID)
		s.leaveChanged()
		return
	}
	stage := "prep"
	if !now.Before(plan.At) {
		stage = "go"
	}
	announce := st.stage != stage
	st.stage = stage
	done := map[string]bool{}
	for k, v := range st.done {
		done[k] = v
	}
	next := plan.At.Add(leaveKeep)
	if stage == "prep" {
		next = minTime(plan.At, now.Add(leaveRefresh))
	}
	st.stop = s.opt.After(next.Sub(now)+20*time.Millisecond, s.leaveRun)
	st.mu.Unlock()

	var todo []string
	for _, it := range s.leaveItems(p, done) {
		if !it.Done {
			todo = append(todo, it.Text)
		}
	}
	c := platform.IslandCard{ID: leaveCardID, Kind: "alert", Icon: "map_pin", Sticky: true, Until: plan.At.Add(leaveKeep)}
	if stage == "go" {
		c.Title, c.Accent = "You are leaving", "live"
		if plan.Title != "Leaving" {
			c.Title += " · " + plan.Title
		}
	} else {
		mins := int((plan.At.Sub(now) + time.Minute - 1) / time.Minute)
		c.Title, c.Ends = fmt.Sprintf("%s in %d min", plan.Title, mins), plan.At
		c.Buttons = append(c.Buttons, platform.IslandButton{ID: "now", Label: "Leaving now", Primary: true},
			platform.IslandButton{ID: "later", Label: "+10 min"})
	}
	if len(todo) == 0 {
		c.Text = "All set. Nothing left to do."
	} else {
		c.Text = strings.Join(todo, " · ")
	}
	c.Buttons = append(c.Buttons, platform.IslandButton{ID: "cancel", Label: "Cancel"})

	if s.islandShows(now) {
		s.ShowCard(c, func(button string) {
			switch button {
			case "now":
				s.LeaveNow()
			case "later":
				s.SnoozeLeave(10)
			case "cancel":
				s.CancelLeave()
			}
		})
	} else if announce {
		s.notify(platform.Note{Title: c.Title, Text: c.Text})
	}
	if announce {
		title := c.Title
		if stage == "prep" {
			title = fmt.Sprintf("%s at %s", plan.Title, plan.At.Local().Format("15:04"))
		}
		s.send(s.newMsg(model.MsgAlert, model.MsgToAll, model.AlertBody{Title: title, Text: c.Text, DeviceID: s.cfg.ID()}))
	}
}

// leaveCal plans leaving from the phones' calendars: the first upcoming event that reads like leaving starts a
// plan lead minutes before it (unless a plan is on or it was cancelled), and wakes up for the next one.
func (s *Server) leaveCal() {
	now := s.now()
	p := s.cfg.Get().Leave
	st := s.leaveSt()
	st.mu.Lock()
	if st.calStop != nil {
		st.calStop()
		st.calStop = nil
	}
	busy := st.plan != nil
	skipped := st.skipped
	st.mu.Unlock()
	if p.Off {
		return
	}
	lead := time.Duration(p.LeadMin()) * time.Minute
	kws := p.Words()
	var wake time.Time
	for _, e := range s.calEvents(now) {
		if !e.Start.After(now) || !leaveMatch(kws, e.Title, e.Location) {
			continue
		}
		key := "cal:" + meetingKey(e)
		if skipped[key] {
			continue
		}
		if !now.Before(e.Start.Add(-lead)) {
			if !busy {
				s.startLeave(leavePlan{ID: key, At: e.Start, Title: e.Title, Source: "calendar"})
				busy = true
			}
			continue
		}
		if t := e.Start.Add(-lead); wake.IsZero() || t.Before(wake) {
			wake = t
		}
	}
	if !wake.IsZero() {
		st.mu.Lock()
		st.calStop = s.opt.After(wake.Sub(now)+20*time.Millisecond, s.leaveCal)
		st.mu.Unlock()
	}
}

// LeaveNow moves a plan that is on to now ("You are leaving"); false = none on, or already leaving.
func (s *Server) LeaveNow() bool {
	st := s.leaveSt()
	st.mu.Lock()
	on := st.plan != nil && st.stage != "go"
	if on {
		st.plan.At = s.now()
	}
	st.mu.Unlock()
	if on {
		s.leaveRun()
		s.leaveChanged()
	}
	return on
}

// leaveLeftHome: a phone left home; with a plan on, it's time: "You are leaving".
func (s *Server) leaveLeftHome() { s.LeaveNow() }
