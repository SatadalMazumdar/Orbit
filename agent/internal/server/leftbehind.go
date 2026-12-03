// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"orbit/internal/model"
	"orbit/internal/platform"
)

// Left-behind alerts on every device (docs/PROTOCOL.md 32): a phone that notices something left behind sends
// `left_behind` to "*"; every PC shows it big (the dashboard window full screen over a sticky island card) and
// beeps until it is dismissed on any device — "It's with me / I know where" — or snoozed everywhere.

const (
	lbSnoozeFor  = time.Hour
	lbSnoozeMax  = 24 * time.Hour
	lbBeepFor    = 3 * time.Minute // the card stays; only the sound stops
	lbKeep       = 6 * time.Hour   // an alert nobody answered goes by itself
	lbMaxAlerts  = 16
	lbCardPrefix = "lb:"
)

// startAlertBeep / stopAlertBeep: tests replace them.
var (
	startAlertBeep = platform.StartAlertBeep
	stopAlertBeep  = platform.StopAlertBeep
)

type lbAlert struct {
	model.LeftBehindAlertBody
	Seen time.Time `json:"seen"` // when this PC heard of it
}

type lbState struct {
	mu        sync.Mutex
	alerts    map[string]lbAlert
	gone      map[string]time.Time // dismissed ids (an echo of the alert doesn't bring it back)
	snooze    time.Time
	beepStop  func() bool
	beepEpoch int
}

var lbOf sync.Map // *Server → *lbState

func (s *Server) lb() *lbState {
	v, _ := lbOf.LoadOrStore(s, &lbState{alerts: map[string]lbAlert{}, gone: map[string]time.Time{}})
	return v.(*lbState)
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/left-behind", s.localOnly(s.getLeftBehind))
		s.mux.Handle("POST /api/left-behind", s.localOnly(s.postLeftBehind))
	})
	snapshotParts = append(snapshotParts, func(s *Server, r *http.Request, snap map[string]any) {
		if p := peerOf(r); p != nil && p.Local {
			snap["leftBehind"] = s.leftBehindView()
		}
	})
}

// leftBehindView is {"alerts":[…newest first],"snoozeUntil"?}.
func (s *Server) leftBehindView() map[string]any {
	st := s.lb()
	st.mu.Lock()
	defer st.mu.Unlock()
	s.lbPruneLocked()
	list := slices.Collect(maps.Values(st.alerts))
	slices.SortFunc(list, func(a, b lbAlert) int { return b.At.Compare(a.At) })
	out := map[string]any{"alerts": list}
	if st.snooze.After(s.now()) {
		out["snoozeUntil"] = st.snooze
	}
	return out
}

func (s *Server) lbPruneLocked() {
	st, now := s.lb(), s.now()
	for id, a := range st.alerts {
		if now.Sub(a.Seen) > lbKeep {
			delete(st.alerts, id)
			s.HideCard(lbCardPrefix + id)
		}
	}
	for id, t := range st.gone {
		if now.Sub(t) > 2*lbKeep {
			delete(st.gone, id)
		}
	}
}

// onLeftBehindMsg: a `left_behind` from another device (msg.go).
func (s *Server) onLeftBehindMsg(m model.Msg) {
	var b model.LeftBehindAlertBody
	if json.Unmarshal(m.Body, &b) != nil || m.From == s.cfg.ID() || b.ID == "" || len(b.ID) > 128 {
		return
	}
	b.At = notAhead(b.At, s.now())
	if b.On {
		b.Owner = cmp.Or(b.Owner, m.From)
		b.OwnerName = cmp.Or(b.OwnerName, s.senderName(m))
		b.Item, b.Place, b.OwnerName = cleanLabel(b.Item, 80), cleanLabel(b.Place, 160), cleanLabel(b.OwnerName, 80)
		if b.Item == "" {
			return
		}
		s.raiseLeftBehind(b)
		return
	}
	b.By = cmp.Or(cleanLabel(b.By, 80), s.senderName(m))
	s.clearLeftBehind(b)
}

func (s *Server) raiseLeftBehind(b model.LeftBehindAlertBody) {
	st := s.lb()
	now := s.now()
	st.mu.Lock()
	if _, gone := st.gone[b.ID]; gone || st.snooze.After(now) {
		st.mu.Unlock()
		return
	}
	_, known := st.alerts[b.ID]
	if !known && len(st.alerts) >= lbMaxAlerts {
		st.mu.Unlock()
		return
	}
	st.alerts[b.ID] = lbAlert{b, now}
	st.mu.Unlock()
	text := cmp.Or(b.Why, "Last seen "+cmp.Or(b.Place, "nearby"))
	if b.OwnerName != "" {
		text += " · noticed by " + b.OwnerName
	}
	id := b.ID
	s.ShowCard(platform.IslandCard{ID: lbCardPrefix + id, Kind: "alert", Icon: "bell", Title: b.Item + " left behind",
		Text: text, Accent: "bad", Sticky: true, Buttons: []platform.IslandButton{
			{ID: "with", Label: "It's with me", Primary: true}, {ID: "snooze", Label: "Snooze all 1 h"}}},
		func(btn string) {
			switch btn {
			case "with":
				s.dismissLeftBehind(id, false, "")
			case "snooze":
				s.dismissLeftBehind("*", true, "")
			}
		})
	if !known {
		logf("left behind: %s (%s)", b.Item, b.OwnerName)
		s.lbBeep()
		if s.opt.OnShow != nil && !s.opt.Demo {
			s.opt.OnShow() // the dashboard window goes full screen with the alert (LeftBehind.svelte)
		}
	}
	s.lbChanged()
}

// lbBeep beeps until every alert is gone or for lbBeepFor.
func (s *Server) lbBeep() {
	if s.opt.Demo {
		return
	}
	st := s.lb()
	st.mu.Lock()
	if st.beepStop != nil {
		st.beepStop()
	}
	st.beepEpoch++
	ep := st.beepEpoch
	st.beepStop = s.opt.After(lbBeepFor, func() {
		st.mu.Lock()
		same := st.beepEpoch == ep
		st.mu.Unlock()
		if same {
			stopAlertBeep()
		}
	})
	st.mu.Unlock()
	startAlertBeep()
}

// clearLeftBehind applies a dismissal (from any device, this one included).
func (s *Server) clearLeftBehind(b model.LeftBehindAlertBody) {
	st := s.lb()
	now := s.now()
	st.mu.Lock()
	var ids []string
	if b.ID == "*" {
		ids = slices.Collect(maps.Keys(st.alerts))
	} else {
		ids = []string{b.ID}
		st.gone[b.ID] = now
	}
	for _, id := range ids {
		delete(st.alerts, id)
		st.gone[id] = now
	}
	if b.SnoozeUntil != nil {
		until := b.SnoozeUntil.UTC()
		if lim := now.Add(lbSnoozeMax); until.After(lim) {
			until = lim
		}
		if until.After(st.snooze) {
			st.snooze = until
		}
	}
	empty := len(st.alerts) == 0
	if empty {
		st.beepEpoch++
		if st.beepStop != nil {
			st.beepStop()
			st.beepStop = nil
		}
	}
	st.mu.Unlock()
	for _, id := range ids {
		s.HideCard(lbCardPrefix + id)
	}
	if empty && !s.opt.Demo {
		stopAlertBeep()
	}
	if len(ids) > 0 || b.SnoozeUntil != nil {
		logf("left behind: dismissed %v by %s", ids, cmp.Or(b.By, "this PC"))
	}
	s.lbChanged()
}

// dismissLeftBehind: this PC's user answered (island card or dashboard): clear here and on every device.
func (s *Server) dismissLeftBehind(id string, snooze bool, by string) {
	b := model.LeftBehindAlertBody{ID: cmp.Or(id, "*"), At: s.now(), By: cmp.Or(by, s.cfg.Get().Name)}
	if snooze {
		u := s.now().Add(lbSnoozeFor).UTC()
		b.SnoozeUntil, b.ID = &u, "*"
	}
	s.clearLeftBehind(b)
	s.send(s.newMsg(model.MsgLeftBehindAlert, model.MsgToAll, b))
}

func (s *Server) lbChanged() {
	s.events.PublishLocal("left_behind", s.leftBehindView())
}

func (s *Server) getLeftBehind(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.leftBehindView())
}

// postLeftBehind: POST /api/left-behind {"id":"<id>"|"*","snooze"?:true} (local): dismiss everywhere / snooze all.
func (s *Server) postLeftBehind(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID     string `json:"id"`
		Snooze bool   `json:"snooze"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.ID) > 128 {
		writeErr(w, http.StatusBadRequest, "id too long")
		return
	}
	s.dismissLeftBehind(in.ID, in.Snooze, "")
	writeJSON(w, http.StatusOK, s.leftBehindView())
}
