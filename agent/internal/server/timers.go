// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// Timers and Pomodoro (docs/PROTOCOL.md 25.2): the same timers on every device. A change made anywhere goes to
// everyone as a "timer" message (newest at wins); a running timer rolls through its phases by itself on every
// device (rollTimer), so a phase end needs no message. Here: the API, the island cards and the notifications.

const (
	maxTimers       = 10
	timerMaxMinutes = 600
	timerMaxAdd     = 60
	timerKeepDone   = 10 * time.Minute // a done timer is forgotten this long after it ended
	timerDoneCard   = 2 * time.Minute  // "Time's up" stays on the island this long
	timerLate       = time.Minute      // a phase end noticed later than this (a late message) is not announced
	pomoMinutes     = 25
	pomoBreak       = 5 * time.Minute
	pomoLong        = 15 * time.Minute
	pomoRounds      = 4
)

var errNoTimer = errors.New("unknown timer")

// timerPhases is how many phases t has: a Pomodoro's 4 focus rounds with their breaks, a timer's one.
func timerPhases(t model.Timer) int {
	if t.Pomodoro {
		return 2 * pomoRounds
	}
	return 1
}

// timerPhaseLen is how long phase lasts: focus (or the timer) minutes, a break 5 min, the last one 15.
func timerPhaseLen(t model.Timer, phase int) time.Duration {
	switch {
	case !t.Pomodoro || phase%2 == 0:
		return time.Duration(t.Minutes) * time.Minute
	case phase == 2*pomoRounds-1:
		return pomoLong
	}
	return pomoBreak
}

// rollTimer advances a running timer to now: each passed end starts the next phase at that end, or after the
// last one the timer is done. ended is the last end it passed (zero: none).
func rollTimer(t model.Timer, now time.Time) (model.Timer, time.Time) {
	var ended time.Time
	for t.State == model.TimerRunning && !t.Ends.IsZero() && !now.Before(t.Ends) {
		ended = t.Ends
		if t.Phase+1 < timerPhases(t) {
			t.Phase++
			t.Ends = t.Ends.Add(timerPhaseLen(t, t.Phase))
		} else {
			t.State = model.TimerDone
		}
	}
	return t, ended
}

// timerTitle names t's phase: the label (or "Timer"); a Pomodoro's "Focus 2/4 · label", "Break 2/4", "Long break".
func timerTitle(t model.Timer) string {
	if !t.Pomodoro {
		return cmp.Or(t.Label, "Timer")
	}
	switch {
	case t.Phase%2 == 0:
		s := fmt.Sprintf("Focus %d/%d", t.Phase/2+1, pomoRounds)
		if t.Label != "" {
			s += " · " + t.Label
		}
		return s
	case t.Phase == 2*pomoRounds-1:
		return "Long break"
	}
	return fmt.Sprintf("Break %d/%d", t.Phase/2+1, pomoRounds)
}

// timerLeft is what is left of t's phase at now.
func timerLeft(t model.Timer, now time.Time) time.Duration {
	switch t.State {
	case model.TimerPaused:
		return time.Duration(t.Left) * time.Millisecond
	case model.TimerRunning:
		return max(t.Ends.Sub(now), 0)
	}
	return 0
}

// clockLeft is d as "12:30" or "1:02:03" (seconds rounded up).
func clockLeft(d time.Duration) string {
	sec := int64((max(d, 0) + time.Second - 1) / time.Second)
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

// cleanTimer checks a timer from a message and tidies it; false = drop it.
func cleanTimer(t *model.Timer) bool {
	if !validID(t.ID) || len(t.ID) > 64 || t.At.IsZero() || t.Minutes < 1 || t.Minutes > timerMaxMinutes ||
		t.Phase < 0 || t.Phase >= timerPhases(*t) {
		return false
	}
	switch t.State {
	case model.TimerRunning, model.TimerDone:
		if t.Ends.IsZero() {
			return false
		}
		t.Left = 0
	case model.TimerPaused:
		if t.Left < 0 || t.Left > int64(timerPhaseLen(*t, t.Phase)/time.Millisecond)+int64(24*time.Hour/time.Millisecond) {
			return false
		}
		t.Ends = time.Time{}
	default:
		return false
	}
	t.Label = cleanLabel(t.Label, 48)
	if len(t.By) > 128 {
		t.By = ""
	}
	return true
}

// ---- the store --------------------------------------------------------------------------------------------

// timerList is every timer rolled to now, oldest first.
func (s *Server) timerList() []model.Timer {
	st := s.p25()
	now := s.now()
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make([]model.Timer, 0, len(st.timers))
	for _, t := range st.timers {
		r, _ := rollTimer(*t, now)
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b model.Timer) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.ID, b.ID)) })
	return out
}

// putTimerLocked stores t, making room (the oldest done timer goes first, else the oldest). Caller holds st.mu.
func (st *p25State) putTimerLocked(t model.Timer) {
	if st.timers == nil {
		st.timers = map[string]*model.Timer{}
	}
	delete(st.gone, t.ID)
	st.timers[t.ID] = &t
	for len(st.timers) > maxTimers {
		var drop *model.Timer
		for _, o := range st.timers {
			if o.ID == t.ID {
				continue
			}
			if drop == nil || dropsFirst(o, drop) {
				drop = o
			}
		}
		delete(st.timers, drop.ID)
	}
}

// dropsFirst: a goes before b when there are too many timers — done ones first, then the oldest.
func dropsFirst(a, b *model.Timer) bool {
	if ad, bd := a.State == model.TimerDone, b.State == model.TimerDone; ad != bd {
		return ad
	}
	return a.At.Before(b.At)
}

// removeTimerLocked forgets id as of at (a stop). Caller holds st.mu.
func (st *p25State) removeTimerLocked(id string, at time.Time) {
	delete(st.timers, id)
	if st.gone == nil {
		st.gone = map[string]time.Time{}
	}
	if g, ok := st.gone[id]; !ok || at.After(g) {
		st.gone[id] = at
	}
	for k, g := range st.gone { // a stop older than a day can't lose to anything any more
		if at.Sub(g) > 24*time.Hour {
			delete(st.gone, k)
		}
	}
}

// startTimer starts a timer (or a Pomodoro) here and tells every device.
func (s *Server) startTimer(label string, minutes int, pomodoro, focus bool) model.Timer {
	now := s.now()
	t := model.Timer{ID: config.RandomHex(8), Label: cleanLabel(label, 48), Minutes: minutes, Pomodoro: pomodoro,
		State: model.TimerRunning, By: s.cfg.ID(), At: now, Focus: focus}
	t.Ends = now.Add(timerPhaseLen(t, 0))
	st := s.p25()
	st.mu.Lock()
	st.putTimerLocked(t)
	st.mu.Unlock()
	s.sendTimer(t)
	s.timersChanged()
	return t
}

// sendTimer tells every device about a change made here.
func (s *Server) sendTimer(t model.Timer) {
	s.send(s.newMsg(model.MsgTimer, model.MsgToAll, t))
}

// timerAction pauses, resumes, lengthens (add: minutes) or stops a timer here, and tells every device.
func (s *Server) timerAction(id, action string, minutes int) (model.Timer, error) {
	st := s.p25()
	now := s.now()
	st.mu.Lock()
	p := st.timers[id]
	if p == nil {
		st.mu.Unlock()
		return model.Timer{}, errNoTimer
	}
	t, _ := rollTimer(*p, now)
	switch action {
	case "pause":
		if t.State != model.TimerRunning {
			st.mu.Unlock()
			return t, nil
		}
		t.Left, t.Ends, t.State = max(t.Ends.Sub(now), 0).Milliseconds(), time.Time{}, model.TimerPaused
	case "resume":
		if t.State != model.TimerPaused {
			st.mu.Unlock()
			return t, nil
		}
		t.Ends, t.Left, t.State = now.Add(time.Duration(t.Left)*time.Millisecond), 0, model.TimerRunning
	case "add":
		d := time.Duration(cmp.Or(minutes, 5)) * time.Minute
		switch t.State {
		case model.TimerRunning:
			t.Ends = t.Ends.Add(d)
		case model.TimerPaused:
			t.Left += d.Milliseconds()
		case model.TimerDone:
			t.State, t.Ends = model.TimerRunning, now.Add(d)
		}
	case "stop":
		st.removeTimerLocked(id, now)
		st.mu.Unlock()
		s.send(s.newMsg(model.MsgTimer, model.MsgToAll, model.Timer{ID: id, State: model.TimerStopped, At: now}))
		s.timersChanged()
		s.focusTimerGone(t)
		return t, nil
	default:
		st.mu.Unlock()
		return t, errors.New("unknown action")
	}
	t.At = now
	st.putTimerLocked(t)
	st.mu.Unlock()
	s.sendTimer(t)
	s.timersChanged()
	return t, nil
}

// onTimerMsg takes another device's change: newest at wins; "stopped" removes the timer.
func (s *Server) onTimerMsg(m model.Msg) {
	var t model.Timer
	if json.Unmarshal(m.Body, &t) != nil || !validID(t.ID) || len(t.ID) > 64 {
		return
	}
	now := s.now()
	t.At = notAhead(t.At, now)
	st := s.p25()
	st.mu.Lock()
	if g, ok := st.gone[t.ID]; ok && !t.At.After(g) {
		st.mu.Unlock()
		return
	}
	old := st.timers[t.ID]
	if old != nil && !t.At.After(old.At) {
		st.mu.Unlock()
		return
	}
	if t.State == model.TimerStopped {
		st.removeTimerLocked(t.ID, t.At)
		st.mu.Unlock()
		s.timersChanged()
		if old != nil {
			s.focusTimerGone(*old)
		}
		return
	}
	if !cleanTimer(&t) {
		st.mu.Unlock()
		return
	}
	st.putTimerLocked(t)
	st.mu.Unlock()
	s.timersChanged()
}

// timersChanged rolls the timers to now (announcing phase ends), forgets old done ones, updates the island and
// the dashboard, and wakes up at the next phase end.
func (s *Server) timersChanged() {
	st := s.p25()
	now := s.now()
	var notices, finished []model.Timer
	st.mu.Lock()
	if st.noticeAt == nil {
		st.noticeAt = map[string]string{}
	}
	var next time.Time
	wake := func(t time.Time) {
		if t.After(now) && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	for id, p := range st.timers {
		t, ended := rollTimer(*p, now)
		*p = t
		if t.State == model.TimerDone && now.Sub(t.Ends) >= timerKeepDone {
			delete(st.timers, id)
			delete(st.noticeAt, id)
			delete(st.hidden, id)
			continue
		}
		key := strconv.Itoa(t.Phase) + "/" + t.State
		if !ended.IsZero() && now.Sub(ended) < timerLate && st.noticeAt[id] != key {
			notices = append(notices, t)
			if t.State == model.TimerDone {
				finished = append(finished, t)
			}
		}
		if !ended.IsZero() {
			st.noticeAt[id] = key
		}
		switch t.State {
		case model.TimerRunning:
			wake(t.Ends)
		case model.TimerDone:
			wake(t.Ends.Add(timerKeepDone))
		}
	}
	for id := range st.noticeAt {
		if st.timers[id] == nil {
			delete(st.noticeAt, id)
		}
	}
	if st.tick != nil {
		st.tick()
		st.tick = nil
	}
	if !next.IsZero() {
		st.tick = s.opt.After(next.Sub(now)+20*time.Millisecond, s.timersChanged)
	}
	st.mu.Unlock()
	for _, t := range notices {
		s.timerNotice(t)
	}
	s.timerCards()
	s.pushTimerPill()
	s.events.PublishLocal("timers", map[string]any{"timers": s.timerList()})
	for _, t := range finished {
		s.focusTimerGone(t)
	}
}

// timerNotice announces a phase end with the system's notification sound.
func (s *Server) timerNotice(t model.Timer) {
	title := "Time's up"
	switch {
	case t.State == model.TimerDone:
	case t.Phase%2 == 0:
		title = "Back to focus"
	case t.Phase == 2*pomoRounds-1:
		title = "Long break"
	default:
		title = "Break time"
	}
	text := timerTitle(t)
	if t.State == model.TimerDone {
		text = cmp.Or(t.Label, map[bool]string{true: "Pomodoro done", false: "Timer"}[t.Pomodoro])
	}
	s.notify(platform.Note{Title: title, Text: text})
}

// ---- the island -------------------------------------------------------------------------------------------

const timerCardPrefix = "timer:"

// timerCard is t's island card (docs/SYNC.md 2c) and what identifies its look (× hides it until that changes).
func timerCard(t model.Timer, now time.Time) (platform.IslandCard, string) {
	c := platform.IslandCard{ID: timerCardPrefix + t.ID, Kind: "timer", Icon: "timer", Title: timerTitle(t)}
	key := strconv.Itoa(t.Phase) + "/" + t.State
	switch t.State {
	case model.TimerRunning:
		c.Ends, c.Text = t.Ends, "Ends at "+t.Ends.Local().Format("15:04")
		if t.Pomodoro && t.Phase%2 == 0 {
			c.Accent = "live"
		}
		c.Buttons = []platform.IslandButton{{ID: "pause", Label: "Pause"}, {ID: "add", Label: "+5 min"}, {ID: "stop", Label: "Stop"}}
	case model.TimerPaused:
		c.Text = "Paused · " + clockLeft(timerLeft(t, now)) + " left"
		c.Buttons = []platform.IslandButton{{ID: "resume", Label: "Resume", Primary: true}, {ID: "add", Label: "+5 min"},
			{ID: "stop", Label: "Stop"}}
	case model.TimerDone:
		c.Kind, c.Title, c.Accent, c.Sticky, c.Until = "alert", "Time's up", "warn", true, t.Ends.Add(timerDoneCard)
		c.Text = cmp.Or(t.Label, map[bool]string{true: "Pomodoro done", false: "Timer"}[t.Pomodoro])
		c.Buttons = []platform.IslandButton{{ID: "add", Label: "+5 min"}, {ID: "done", Label: "Done", Primary: true}}
	}
	return c, key
}

// timerCards shows each timer's card on the island (not the ones × hid) and takes the cards of gone timers away.
func (s *Server) timerCards() {
	st := s.p25()
	now := s.now()
	list := s.timerList()
	want := map[string]bool{}
	for _, t := range list {
		c, key := timerCard(t, now)
		st.mu.Lock()
		hid := st.hidden[t.ID] == key
		if !hid {
			delete(st.hidden, t.ID)
		}
		st.mu.Unlock()
		if hid || t.State == model.TimerDone && !now.Before(c.Until) {
			continue
		}
		want[c.ID] = true
		id, done := t.ID, t.State == model.TimerDone
		s.ShowCard(c, func(button string) { s.timerCardClicked(id, key, done, button) })
	}
	for _, c := range s.Cards() {
		if strings.HasPrefix(c.ID, timerCardPrefix) && !want[c.ID] {
			s.HideCard(c.ID)
		}
	}
}

// timerCardClicked runs a timer card's button; × hides a running timer's card until its phase changes, and ends
// a finished one.
func (s *Server) timerCardClicked(id, key string, done bool, button string) {
	switch {
	case button == "" && !done:
		st := s.p25()
		st.mu.Lock()
		if st.hidden == nil {
			st.hidden = map[string]string{}
		}
		st.hidden[id] = key
		st.mu.Unlock()
		return
	case button == "" || button == "done":
		button = "stop"
	}
	if _, err := s.timerAction(id, button, 5); err != nil {
		logf("timer card: %s: %v", button, err)
	}
}

// ---- API --------------------------------------------------------------------------------------------------

func (s *Server) getTimers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"timers": s.timerList()})
}

// postTimer: POST /api/timers {"label","minutes","pomodoro"} (local).
func (s *Server) postTimer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Label    string `json:"label"`
		Minutes  int    `json:"minutes"`
		Pomodoro bool   `json:"pomodoro"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Pomodoro && in.Minutes == 0 {
		in.Minutes = pomoMinutes
	}
	if in.Minutes < 1 || in.Minutes > timerMaxMinutes {
		writeErr(w, http.StatusBadRequest, "minutes must be 1–600")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"timer": s.startTimer(in.Label, in.Minutes, in.Pomodoro, false)})
}

// postTimerAction: POST /api/timers/{id} {"action":"pause"|"resume"|"add","minutes"} (local).
func (s *Server) postTimerAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action  string `json:"action"`
		Minutes int    `json:"minutes"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch {
	case !slices.Contains([]string{"pause", "resume", "add"}, in.Action):
		writeErr(w, http.StatusBadRequest, `action must be "pause", "resume" or "add"`)
		return
	case in.Action == "add" && (in.Minutes < 0 || in.Minutes > timerMaxAdd):
		writeErr(w, http.StatusBadRequest, "minutes must be 1–60")
		return
	}
	t, err := s.timerAction(r.PathValue("id"), in.Action, in.Minutes)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"timer": t})
}

// deleteTimer: DELETE /api/timers/{id} (local) stops it everywhere.
func (s *Server) deleteTimer(w http.ResponseWriter, r *http.Request) {
	if _, err := s.timerAction(r.PathValue("id"), "stop", 0); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	ok(w)
}
