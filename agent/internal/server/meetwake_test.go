// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"testing"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
)

func TestMeetingWake(t *testing.T) {
	idle := time.Duration(0)
	f := newFeat(t, func(o *Options) { o.UserIdle = func() time.Duration { return idle } })
	stubCards(t)
	start := f.now.Add(time.Hour)
	events := []model.CalendarEvent{
		{ID: "e1", Title: "Dentist", Start: start, End: start.Add(30 * time.Minute), Busy: true},
		{ID: "e2", Title: "Team standup", Start: start.Add(10 * time.Minute), End: start.Add(25 * time.Minute)},
		{ID: "e3", Title: "Birthday", Start: start, End: start.Add(24 * time.Hour), Busy: true}, // all day: never
		{ID: "e4", Title: "Buy milk", Start: start, End: start.Add(15 * time.Minute)},           // a reminder: never
	}
	body, _ := json.Marshal(model.CalendarSyncBody{Events: events, At: f.now})
	f.srv.onCalendarSync(model.Msg{ID: "c1", Type: model.MsgCalendarSync, From: "phone1", FromName: "Pixel", To: "self1", Time: f.now, Body: body})

	msgs := func() (out []AgentMsg) {
		f.srv.amsg.mu.Lock()
		defer f.srv.amsg.mu.Unlock()
		for _, m := range f.srv.amsg.list {
			out = append(out, *m)
		}
		return out
	}
	at := func(d time.Duration) { f.now = start.Add(d); f.srv.meetWake() }

	at(-31 * time.Minute)
	if n := len(msgs()); n != 0 {
		t.Fatalf("too early: %d messages", n)
	}
	// 30 min before the dentist: a nudge (no call), with I'm ready / Skip.
	at(-30 * time.Minute)
	m := msgs()
	if len(m) != 1 || m[0].Kind != "question" || m[0].Call != "" || m[0].Agent != wakeAgent || len(m[0].Options) != 2 {
		t.Fatalf("nudge %+v", m)
	}
	// 15 min before the standup's start minus 10 = 5 min after the dentist's 15 min mark… first the dentist's call:
	// not confirmed, so a priority call (default rings through DND).
	at(-15 * time.Minute)
	m = msgs()
	if len(m) != 2 || m[1].Call != "priority" || !m[1].Urgent {
		t.Fatalf("call %+v", m)
	}
	// Confirmed now; at 2 min, at the PC: no call.
	if _, err := f.srv.agentSetAnswer(m[1].ID, wakeReady, "Pixel"); err != nil {
		t.Fatal(err)
	}
	// The standup (work: "standup") skips its nudge and is called at its 15 min mark (start-5).
	at(-5 * time.Minute)
	m = msgs()
	if len(m) != 3 || m[2].Call != "priority" || m[2].CallReason != "Work meeting" {
		t.Fatalf("work call %+v", m)
	}
	at(-2 * time.Minute)
	if n := len(msgs()); n != 3 {
		t.Fatalf("called at the PC: %d", n)
	}
	// The standup's 2 min mark, away from the PC: a last call.
	idle = 10 * time.Minute
	at(8 * time.Minute)
	m = msgs()
	if len(m) != 4 || m[3].Call == "" || m[3].CallReason == "" {
		t.Fatalf("last call %+v", m)
	}
	at(9 * time.Minute)
	if n := len(msgs()); n != 4 {
		t.Fatalf("called twice: %d", n)
	}
}

func TestMeetingWakeSettings(t *testing.T) {
	f := newFeat(t, nil)
	stubCards(t)
	w := as(localPeer, f.srv.wakeGet, "GET", "/api/meeting-wake", "", nil)
	var got config.MeetingWake
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Nudge != 30 || got.Call != 15 || got.Last != 2 || !got.Priority || !got.WorkCall {
		t.Fatalf("defaults %s", w.Body)
	}
	w = as(localPeer, f.srv.wakePut, "PUT", "/api/meeting-wake", `{"nudge":45,"call":0,"priority":false,"workWords":[" Sync ","sync",""]}`, nil)
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Nudge != 45 || got.Call != 0 || got.Last != 2 || got.Priority ||
		len(got.WorkWords) != 1 || got.WorkWords[0] != "sync" {
		t.Fatalf("put %d %s", w.Code, w.Body)
	}
	if w = as(localPeer, f.srv.wakePut, "PUT", "/api/meeting-wake", `{"nudge":500}`, nil); w.Code != 400 {
		t.Fatalf("bad minutes accepted: %d", w.Code)
	}
	// Skip stops everything for that meeting; off stops all.
	start := f.now.Add(time.Hour)
	body, _ := json.Marshal(model.CalendarSyncBody{Events: []model.CalendarEvent{{ID: "e1", Title: "Call", Start: start,
		End: start.Add(time.Hour), Busy: true}}, At: f.now})
	f.srv.onCalendarSync(model.Msg{ID: "c1", Type: model.MsgCalendarSync, From: "phone1", To: "self1", Time: f.now, Body: body})
	f.now = start.Add(-45 * time.Minute)
	f.srv.meetWake()
	f.srv.amsg.mu.Lock()
	id := f.srv.amsg.list[len(f.srv.amsg.list)-1].ID
	f.srv.amsg.mu.Unlock()
	if _, err := f.srv.agentSetAnswer(id, wakeSkip, "Pixel"); err != nil {
		t.Fatal(err)
	}
	f.now = start.Add(-2 * time.Minute)
	f.srv.meetWake()
	f.srv.amsg.mu.Lock()
	n := len(f.srv.amsg.list)
	f.srv.amsg.mu.Unlock()
	if n != 1 {
		t.Fatalf("skipped meeting still called: %d", n)
	}
}
