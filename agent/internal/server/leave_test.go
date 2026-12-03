// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"strings"
	"testing"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
)

func TestLeaveMatch(t *testing.T) {
	kws := config.LeavePrefs{}.Words()
	for title, want := range map[string]bool{
		"Flight to Goa": true, "Leave for office": true, "Trip!": true, "head out with Sam": true,
		"Training": false, "Standup": false, "Leaves review": false,
	} {
		if got := leaveMatch(kws, title); got != want {
			t.Errorf("%q: %v, want %v", title, got, want)
		}
	}
}

func TestLeavePrefsClean(t *testing.T) {
	p := config.LeavePrefs{Lead: 999, Battery: 3, Keywords: []string{" gym ", "gym", ""}, Checklist: []string{"", "  "}}.Clean()
	if p.Lead != 180 || p.Battery != 10 || len(p.Keywords) != 1 || p.Keywords[0] != "gym" || len(p.List()) != 0 {
		t.Fatalf("clean %+v", p)
	}
	if e := (config.LeavePrefs{}).Effective(); e.Lead != 30 || e.Battery != 50 || len(e.Checklist) != 3 {
		t.Fatalf("defaults %+v", e)
	}
}

func TestLeaveManualAndCalendar(t *testing.T) {
	e, clk, cards := p25Env(t)
	islandRunning.Store(true)
	t.Cleanup(func() { islandRunning.Store(false) })
	e.cfg.Update(func(c *config.Config) error {
		c.Island.Media = true
		c.MeetingWake = &config.MeetingWake{Off: true, AwayAfter: 5}
		c.Leave = config.LeavePrefs{Checklist: []string{"Keys"}}
		return nil
	})

	// "I'm leaving in 30": a prep card with the checklist, then "You are leaving".
	if err := e.srv.RunHomeShortcut("leave:30"); err != nil {
		t.Fatal(err)
	}
	e.srv.bg.Wait()
	if n := len(ofType(e.inbox(t, "android-1"), model.MsgAlert)); n != 1 {
		t.Fatalf("prep alert: %d", n)
	}
	if len(*cards) != 1 || (*cards)[0].Title != "Leaving in 30 min" || !strings.Contains((*cards)[0].Text, "Keys") {
		t.Fatalf("prep card %+v", *cards)
	}
	e.srv.leaveTick("c:0", true)
	if (*cards)[0].Text != "All set. Nothing left to do." {
		t.Fatalf("ticked %+v", (*cards)[0])
	}
	clk.add(30*time.Minute + time.Second)
	e.clock.fire()
	if len(*cards) != 1 || (*cards)[0].Title != "You are leaving" {
		t.Fatalf("go card %+v", *cards)
	}
	e.srv.bg.Wait()
	if al := ofType(e.inbox(t, "android-1"), model.MsgAlert); len(al) == 0 || !strings.Contains(string(al[len(al)-1].Body), "You are leaving") {
		t.Fatalf("phones not told: %d", len(al))
	}
	e.srv.CancelLeave()
	if len(*cards) != 0 {
		t.Fatal("cancel kept the card")
	}

	// a calendar trip plans itself lead minutes before.
	now := clk.now()
	e.asPhoneMsg(t, "android-1", "c2", model.MsgCalendarSync, model.CalendarSyncBody{At: now, Events: []model.CalendarEvent{
		{ID: "t", Title: "Flight to Goa", Start: now.Add(time.Hour), End: now.Add(3 * time.Hour)},
	}})
	if len(*cards) != 0 {
		t.Fatal("planned too early")
	}
	clk.add(30*time.Minute + time.Second)
	e.clock.fire()
	if len(*cards) != 1 || !strings.HasPrefix((*cards)[0].Title, "Flight to Goa in ") {
		t.Fatalf("calendar card %+v", *cards)
	}
	if !e.srv.LeaveNow() || (*cards)[0].Title != "You are leaving · Flight to Goa" {
		t.Fatalf("leave now %+v", *cards)
	}
}

func TestLeaveShortcutIDs(t *testing.T) {
	for id, ok := range map[string]bool{"leave": true, "leave:30": true, "leave:0": false, "leave:030": false, "leave:x": false, "leave:9999": false} {
		if validShortcutID(id) != ok {
			t.Errorf("%s: %v", id, !ok)
		}
	}
}
