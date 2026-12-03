// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
)

// Focus (docs/PROTOCOL.md 25.3): one switch for every device. Each device applies a "focus" message to itself and
// remembers what it changed (this PC: its media, its DND where Orbit can switch it), so ending focus puts back
// exactly that. While focus is on, only the allowed apps' mirrored notifications and the allowed calls reach this
// PC ("Allowed during focus": config.FocusPrefs, carried in the message so every PC filters alike).

const (
	focusMaxLength = 4 * time.Hour   // focus ends by itself this long after it started if no "off" arrives
	repeatWindow   = 3 * time.Minute // a second call from the same number within this gets through
	focusSMS       = "sms"           // the phones' text messages in focus.allowApps
)

type focusState struct {
	on     bool
	device string // who started it
	since  time.Time
	timer  string // its timer
	at     time.Time
	policy focusPolicy
	dnd    bool // this PC switched its DND on for it
	media  bool // this PC paused its media for it
}

// focusPolicy is what still reaches this PC during focus.
type focusPolicy struct {
	apps   []string // packages whose mirrored notifications show
	calls  string   // all | starred | none
	repeat bool     // a second call from the same number within repeatWindow gets through
}

// ringSeen is an incoming call this PC heard of.
type ringSeen struct {
	phone, call, digits string
	at                  time.Time
}

func policyOf(f config.FocusPrefs) focusPolicy {
	return focusPolicy{apps: slices.Clone(f.AllowApps), calls: f.CallPolicy(), repeat: f.Repeat()}
}

// policyFrom is a focus message's policy (this PC's own settings for what it leaves out).
func policyFrom(b model.FocusBody, own config.FocusPrefs) focusPolicy {
	p := policyOf(own)
	if b.Calls != "" {
		p.calls = config.FocusPrefs{Calls: b.Calls}.CallPolicy()
	}
	if b.RepeatCallers != nil {
		p.repeat = *b.RepeatCallers
	}
	if b.AllowApps != nil {
		p.apps = slices.DeleteFunc(slices.Clone(b.AllowApps), func(a string) bool { return !config.ValidFocusApp(a) })
		p.apps = p.apps[:min(len(p.apps), config.MaxFocusApps)]
	}
	return p
}

// allowsApp: an app's notifications show during focus.
func (p focusPolicy) allowsApp(pkg string) bool { return pkg != "" && slices.Contains(p.apps, pkg) }

// allowsCall: a call from number (starred: a starred contact) pops up during focus — every call, starred
// contacts, or none; and with repeat, anyone calling again within repeatWindow (earlier: the calls heard before).
func (p focusPolicy) allowsCall(number string, starred bool, earlier []ringSeen, now time.Time) bool {
	switch p.calls {
	case model.FocusCallsAll:
		return true
	case model.FocusCallsStarred:
		if starred {
			return true
		}
	}
	d := digitsOf(number)
	return p.repeat && d != "" && slices.ContainsFunc(earlier, func(r ringSeen) bool {
		return now.Sub(r.at) <= repeatWindow && !r.at.After(now) && sameDigits(r.digits, d)
	})
}

// focusView is GET /api/focus's "focus".
func (s *Server) focusView() map[string]any {
	st := s.p25()
	st.mu.Lock()
	defer st.mu.Unlock()
	f := st.focus
	if !f.on {
		return map[string]any{"on": false}
	}
	return map[string]any{"on": true, "device": f.device, "since": f.since, "timer": f.timer}
}

// focusOn: focus is on (and its policy).
func (s *Server) focusOn() (bool, focusPolicy) {
	st := s.p25()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.focus.on, st.focus.policy
}

// focusLetsApp: a mirrored notification of pkg may toast now (always, outside focus). It also remembers the app
// for Settings → Focus.
func (s *Server) focusLetsApp(pkg, app string) bool {
	st := s.p25()
	st.mu.Lock()
	if pkg != "" && config.ValidFocusApp(pkg) && (len(st.apps) < 200 || st.apps[pkg] != "") {
		if st.apps == nil {
			st.apps = map[string]string{}
		}
		st.apps[pkg] = cmp.Or(cleanLabel(app, 48), st.apps[pkg], pkg)
	}
	on, p := st.focus.on, st.focus.policy
	st.mu.Unlock()
	return !on || p.allowsApp(pkg)
}

// focusHoldsCall decides whether a phone's call stays off this PC (no island, no toast) during focus, and
// remembers incoming calls for "repeat callers". A held call stays held until it ends.
func (s *Server) focusHoldsCall(phone string, b model.CallBody) bool {
	st := s.p25()
	now := s.now()
	st.mu.Lock()
	defer st.mu.Unlock()
	if b.State == model.CallIdle {
		delete(st.quiet, phone)
		return false
	}
	if id, ok := st.quiet[phone]; ok && (id == b.CallID || b.CallID == "") {
		return true
	}
	if !b.Incoming || b.State != model.CallRinging {
		return false
	}
	st.rings = slices.DeleteFunc(st.rings, func(r ringSeen) bool { return now.Sub(r.at) > repeatWindow })
	earlier := slices.DeleteFunc(slices.Clone(st.rings), func(r ringSeen) bool { return r.phone == phone && r.call == b.CallID })
	if !slices.ContainsFunc(st.rings, func(r ringSeen) bool { return r.phone == phone && r.call == b.CallID }) {
		st.rings = append(st.rings, ringSeen{phone: phone, call: b.CallID, digits: digitsOf(b.Number), at: now})
	}
	if !st.focus.on {
		return false
	}
	starred := b.Starred || s.contactStarred(phone, b.Number)
	if st.focus.policy.allowsCall(b.Number, starred, earlier, now) {
		return false
	}
	if st.quiet == nil {
		st.quiet = map[string]string{}
	}
	st.quiet[phone] = b.CallID
	logf("focus: kept a call off this PC")
	return true
}

// focusHidesCall: phone's current call is held off this PC (call_island.go).
func (s *Server) focusHidesCall(phone string) bool {
	st := s.p25()
	st.mu.Lock()
	defer st.mu.Unlock()
	_, ok := st.quiet[phone]
	return ok
}

// contactStarred: number is a starred contact in phone's synced contacts.
func (s *Server) contactStarred(phone, number string) bool {
	d := digitsOf(number)
	if d == "" {
		return false
	}
	s.cts.mu.Lock()
	defer s.cts.mu.Unlock()
	b := s.cts.m[phone]
	if b == nil {
		return false
	}
	for i, ds := range b.digits {
		if b.contacts[i].Starred && slices.ContainsFunc(ds, func(x string) bool { return sameDigits(x, d) }) {
			return true
		}
	}
	return false
}

// ---- on / off ---------------------------------------------------------------------------------------------

// startFocus turns focus on everywhere with a timer (a Pomodoro, else minutes).
func (s *Server) startFocus(minutes int, pomodoro bool) {
	if on, _ := s.focusOn(); on {
		return
	}
	label := ""
	if !pomodoro {
		label = "Focus"
	}
	t := s.startTimer(label, minutes, pomodoro, true)
	f := s.cfg.Get().Focus
	rep := f.Repeat()
	b := model.FocusBody{On: true, Device: s.cfg.ID(), Timer: t.ID, At: s.focusAt(), Calls: f.CallPolicy(), RepeatCallers: &rep,
		AllowApps: slices.Clone(f.AllowApps)}
	s.applyFocus(b)
	s.send(s.newMsg(model.MsgFocus, model.MsgToAll, b))
}

// endFocus turns focus off everywhere and stops its timer.
func (s *Server) endFocus() {
	st := s.p25()
	st.mu.Lock()
	on, timer := st.focus.on, st.focus.timer
	st.mu.Unlock()
	if !on {
		return
	}
	b := model.FocusBody{On: false, Device: s.cfg.ID(), Timer: timer, At: s.focusAt()}
	s.applyFocus(b)
	s.send(s.newMsg(model.MsgFocus, model.MsgToAll, b))
	if timer != "" {
		s.timerAction(timer, "stop", 0) // already gone is fine
	}
}

// focusAt is the at of a switch made here: now, but always after the last one (two clicks within a clock tick).
func (s *Server) focusAt() time.Time {
	st := s.p25()
	st.mu.Lock()
	defer st.mu.Unlock()
	if now := s.now(); now.After(st.focus.at) {
		return now
	}
	return st.focus.at.Add(time.Millisecond)
}

// focusTimerGone: a timer was stopped or finished; focus started here on it ends with it.
func (s *Server) focusTimerGone(t model.Timer) {
	st := s.p25()
	st.mu.Lock()
	mine := st.focus.on && st.focus.timer == t.ID && st.focus.device == s.cfg.ID()
	st.mu.Unlock()
	if mine {
		s.endFocus()
	}
}

// onFocusMsg follows another device's focus switch.
func (s *Server) onFocusMsg(m model.Msg) {
	var b model.FocusBody
	if json.Unmarshal(m.Body, &b) != nil || m.From == s.cfg.ID() {
		return
	}
	b.At = notAhead(b.At, s.now())
	b.Device = cmp.Or(b.Device, m.From)
	if len(b.Device) > 128 || len(b.Timer) > 64 {
		return
	}
	s.applyFocus(b)
}

// applyFocus applies a focus switch to this PC (newest at wins): on pauses its media and switches DND on where
// Orbit can, off puts back what on changed.
func (s *Server) applyFocus(b model.FocusBody) {
	st := s.p25()
	st.mu.Lock()
	if !b.At.After(st.focus.at) {
		st.mu.Unlock()
		return
	}
	st.focus.at = b.At
	was := st.focus
	if b.On {
		st.focus.timer, st.focus.policy, st.focus.device = b.Timer, policyFrom(b, s.cfg.Get().Focus), b.Device
		if was.on {
			st.mu.Unlock()
			s.focusChanged()
			return
		}
		st.focus.on, st.focus.since = true, b.At
		if st.endStop != nil {
			st.endStop()
		}
		since := b.At
		st.endStop = s.opt.After(max(since.Add(focusMaxLength).Sub(s.now()), time.Second), func() { s.focusExpired(since) })
		st.mu.Unlock()
		dnd, media := s.focusQuiet()
		st.mu.Lock()
		st.focus.dnd, st.focus.media = dnd, media
		st.mu.Unlock()
		logf("focus: on")
		s.focusChanged()
		return
	}
	if !was.on {
		st.mu.Unlock()
		return
	}
	st.focus = focusState{at: b.At}
	if st.endStop != nil {
		st.endStop()
		st.endStop = nil
	}
	st.mu.Unlock()
	s.focusRestore(was.dnd, was.media)
	logf("focus: off")
	s.focusChanged()
}

// focusExpired ends a focus session that started at since by itself (no "off" arrived within focusMaxLength).
func (s *Server) focusExpired(since time.Time) {
	st := s.p25()
	st.mu.Lock()
	same := st.focus.on && st.focus.since.Equal(since)
	at := st.focus.at
	st.mu.Unlock()
	if same {
		s.applyFocus(model.FocusBody{On: false, At: at.Add(time.Millisecond)})
	}
}

// focusQuiet pauses this PC's media if it plays and switches DND on where Orbit can; it says what it changed.
func (s *Server) focusQuiet() (dnd, media bool) {
	if s.opt.Demo {
		return false, false
	}
	if m := s.nowPlaying(); m != nil && m.State == model.MediaPlaying {
		media = s.runMedia(model.MediaRequest{Action: model.MediaPause}) == nil
	}
	if dndSettable() {
		if cur, ok := dndRead(); ok && !cur && dndSet(true) == nil {
			dnd = true
		}
	}
	return dnd, media
}

// focusRestore puts back what focusQuiet changed.
func (s *Server) focusRestore(dnd, media bool) {
	if dnd {
		if err := dndSet(false); err != nil {
			logf("focus: DND off: %v", err)
		}
	}
	if media {
		if aerr := s.runMedia(model.MediaRequest{Action: model.MediaPlay}); aerr != nil {
			logf("focus: resume media: %s", aerr.msg)
		}
	}
}

func (s *Server) focusChanged() {
	s.events.PublishLocal("focus", map[string]any{"focus": s.focusView()})
	s.pushTimerPill()
}

// ---- API --------------------------------------------------------------------------------------------------

func (s *Server) getFocus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"focus": s.focusView()})
}

// postFocus: POST /api/focus {"on":true,"minutes","pomodoro"} / {"on":false} (local session or a paired device with media).
func (s *Server) postFocus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On       *bool `json:"on"`
		Minutes  int   `json:"minutes"`
		Pomodoro *bool `json:"pomodoro"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch {
	case in.On == nil:
		writeErr(w, http.StatusBadRequest, "on is required")
		return
	case in.Minutes < 0 || in.Minutes > timerMaxMinutes:
		writeErr(w, http.StatusBadRequest, "minutes must be 1–600")
		return
	case *in.On:
		s.startFocus(cmp.Or(in.Minutes, pomoMinutes), in.Pomodoro == nil || *in.Pomodoro)
	default:
		s.endFocus()
	}
	writeJSON(w, http.StatusOK, map[string]any{"focus": s.focusView()})
}

// ToggleFocus is the Home / island shortcut "focus": a 25 min Pomodoro, or the end of the one running.
func (s *Server) ToggleFocus() {
	if on, _ := s.focusOn(); on {
		s.endFocus()
		return
	}
	s.startFocus(pomoMinutes, true)
}

// getFocusApps: GET /api/focus/apps (local) — the apps whose notifications reached this PC (Settings → Focus).
func (s *Server) getFocusApps(w http.ResponseWriter, r *http.Request) {
	type app struct {
		Pkg string `json:"pkg"`
		App string `json:"app"`
	}
	seen := map[string]string{focusSMS: "Text messages"}
	s.feedMu.Lock()
	for _, it := range s.feed {
		if it.Pkg != "" && config.ValidFocusApp(it.Pkg) && seen[it.Pkg] == "" {
			seen[it.Pkg] = cmp.Or(cleanLabel(it.App, 48), it.Pkg)
		}
	}
	s.feedMu.Unlock()
	st := s.p25()
	st.mu.Lock()
	for p, n := range st.apps {
		seen[p] = cmp.Or(seen[p], n)
	}
	st.mu.Unlock()
	out := make([]app, 0, len(seen))
	for p, n := range seen {
		out = append(out, app{p, n})
	}
	slices.SortFunc(out, func(a, b app) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.App), strings.ToLower(b.App)), cmp.Compare(a.Pkg, b.Pkg))
	})
	writeJSON(w, http.StatusOK, map[string]any{"apps": out})
}
