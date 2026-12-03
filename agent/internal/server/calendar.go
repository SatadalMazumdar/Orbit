// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"orbit/internal/model"
	"orbit/internal/platform"
)

// The phones' calendars on this PC's island (docs/PROTOCOL.md 25.1): each phone with "Show my calendar on my
// PCs" on sends its next 24 h (calendar_sync); this PC keeps them in memory only, shows a meeting card
// island.meetingLead minutes before each one, and tells the call island while a meeting is on.

const (
	calMaxEvents   = 100
	calStale       = 26 * time.Hour  // a phone's list is forgotten this long after it arrived
	calCardAfter   = 5 * time.Minute // the meeting card goes this long after the start (or at the end)
	calSnooze      = 2 * time.Minute
	meetCardPrefix = "meet:"
)

type calBox struct {
	events []model.CalendarEvent
	at     time.Time // the body's at (newest wins)
	got    time.Time // when it arrived
}

// cleanEvents checks a phone's events: valid ids and times, short texts, https links only, ≤ 100.
func cleanEvents(in []model.CalendarEvent) []model.CalendarEvent {
	out := make([]model.CalendarEvent, 0, min(len(in), calMaxEvents))
	for _, e := range in {
		if len(out) == calMaxEvents {
			break
		}
		if e.ID == "" || len(e.ID) > 64 || e.Start.IsZero() || !e.End.After(e.Start) || e.End.Sub(e.Start) > 7*24*time.Hour {
			continue
		}
		e.Title = cmp.Or(cleanLabel(e.Title, 200), "Busy")
		e.Location = cleanLabel(e.Location, 200)
		if !meetingURL(e.URL) {
			e.URL = ""
		}
		out = append(out, e)
	}
	return out
}

// meetingURL: u is an https link Orbit may open.
func meetingURL(u string) bool {
	p, err := url.Parse(u)
	return err == nil && len(u) <= 500 && p.Scheme == "https" && p.Host != "" && p.User == nil &&
		!strings.ContainsFunc(u, func(r rune) bool { return r < 0x21 || r == 0x7F })
}

// meetingService names a meeting link's service for the card ("Google Meet"); "" = none known.
func meetingService(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	h := strings.ToLower(p.Hostname())
	is := func(d string) bool { return h == d || strings.HasSuffix(h, "."+d) }
	switch {
	case is("meet.google.com"):
		return "Google Meet"
	case is("zoom.us"):
		return "Zoom"
	case is("teams.microsoft.com") || is("teams.live.com"):
		return "Teams"
	case is("webex.com"):
		return "Webex"
	}
	return ""
}

// onCalendarSync stores a paired phone's events (newest at wins) and re-plans the reminders.
func (s *Server) onCalendarSync(m model.Msg) {
	var b model.CalendarSyncBody
	if json.Unmarshal(m.Body, &b) != nil {
		return
	}
	now := s.now()
	b.At = notAhead(b.At, now)
	st := s.p25()
	st.mu.Lock()
	if old, ok := st.cal[m.From]; ok && !b.At.After(old.at) {
		st.mu.Unlock()
		return
	}
	if st.cal == nil {
		st.cal = map[string]calBox{}
	}
	st.cal[m.From] = calBox{events: cleanEvents(b.Events), at: b.At, got: now}
	st.mu.Unlock()
	s.calendarChanged()
}

// calEvents are the upcoming events of every phone, merged (same title and start = one) and earliest first.
func (s *Server) calEvents(now time.Time) []model.CalendarEvent {
	st := s.p25()
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []model.CalendarEvent
	for phone, box := range st.cal {
		if now.Sub(box.got) > calStale || !s.pairedPhone(phone) {
			delete(st.cal, phone)
			continue
		}
		for _, e := range box.events {
			if e.End.After(now) && !slices.ContainsFunc(out, func(o model.CalendarEvent) bool {
				return o.Start.Equal(e.Start) && strings.EqualFold(o.Title, e.Title)
			}) {
				out = append(out, e)
			}
		}
	}
	slices.SortFunc(out, func(a, b model.CalendarEvent) int {
		return cmp.Or(a.Start.Compare(b.Start), cmp.Compare(a.Title, b.Title), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// calendarView is GET /api/calendar: the upcoming events and the next one to start.
func (s *Server) calendarView() map[string]any {
	now := s.now()
	evs := s.calEvents(now)
	var next any
	for _, e := range evs {
		if e.Start.After(now) {
			next = e
			break
		}
	}
	if evs == nil {
		evs = []model.CalendarEvent{}
	}
	return map[string]any{"events": evs, "next": next}
}

func (s *Server) getCalendar(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.calendarView())
}

// inMeeting: a meeting with a link, or one marked busy, is on now (the call island folds sooner).
func (s *Server) inMeeting(now time.Time) bool {
	return slices.ContainsFunc(s.calEvents(now), func(e model.CalendarEvent) bool {
		return !now.Before(e.Start) && now.Before(e.End) && (e.URL != "" || e.Busy)
	})
}

// meetingKey identifies an event's reminder (an event moved to another time is reminded again).
func meetingKey(e model.CalendarEvent) string { return e.ID + "@" + e.Start.UTC().Format(time.RFC3339) }

// meetingCard is e's card at now: "Standup in 5 min" (before the start) or "Standup now", the times and the
// service (or place), a countdown to the start, Join (with a link) and Snooze 2 min (before the start).
func meetingCard(e model.CalendarEvent, now time.Time) platform.IslandCard {
	c := platform.IslandCard{ID: meetCardPrefix + meetingKey(e), Kind: "meeting", Icon: "calendar", Ends: e.Start,
		Until: minTime(e.Start.Add(calCardAfter), e.End)}
	if mins := int((e.Start.Sub(now) + time.Minute - 1) / time.Minute); mins > 0 {
		c.Title = fmt.Sprintf("%s in %d min", e.Title, mins)
	} else {
		c.Title, c.Accent = e.Title+" now", "live"
	}
	c.Text = e.Start.Local().Format("15:04") + " – " + e.End.Local().Format("15:04")
	if where := cmp.Or(meetingService(e.URL), e.Location); where != "" {
		c.Text += " · " + where
	}
	if e.URL != "" {
		c.Buttons = append(c.Buttons, platform.IslandButton{ID: "join", Label: "Join", Primary: true})
	}
	if now.Before(e.Start) {
		c.Buttons = append(c.Buttons, platform.IslandButton{ID: "snooze", Label: "Snooze 2 min"})
	}
	return c
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// calendarChanged re-plans the reminders, shows the cards that are due (or a notification when the island can't
// show them) and tells the dashboard.
func (s *Server) calendarChanged() {
	s.calRemind()
	s.meetWake() // PROTOCOL 39
	s.leaveCal() // leave prep (leave.go)
	s.events.PublishLocal("calendar", s.calendarView())
}

// calRemind shows the meeting cards due now — once island.meetingLead before the start ("soon") and again at the
// start ("now") — and wakes up for the next one.
func (s *Server) calRemind() {
	now := s.now()
	isl := s.cfg.Get().Island
	evs := s.calEvents(now)
	lead := time.Duration(isl.Lead()) * time.Minute
	type due struct {
		e     model.CalendarEvent
		stage string
	}
	var show []due
	var next time.Time
	wake := func(t time.Time) {
		if t.After(now) && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	st := s.p25()
	st.mu.Lock()
	if st.reminded == nil {
		st.reminded, st.snoozed = map[string]string{}, map[string]time.Time{}
	}
	live := map[string]bool{}
	for _, e := range evs {
		k := meetingKey(e)
		live[k] = true
		if !isl.MeetingsOn() {
			continue
		}
		until := minTime(e.Start.Add(calCardAfter), e.End)
		stage := ""
		switch {
		case !now.Before(until):
		case !now.Before(e.Start):
			stage = "now"
		case !now.Before(e.Start.Add(-lead)):
			stage = "soon"
			wake(e.Start)
		default:
			wake(e.Start.Add(-lead))
		}
		if sn, ok := st.snoozed[k]; ok && now.Before(sn) {
			wake(sn)
			continue
		}
		if stage != "" && st.reminded[k] != stage && st.reminded[k] != "gone" {
			st.reminded[k] = stage
			show = append(show, due{e, stage})
		}
	}
	for k := range st.reminded {
		if !live[k] {
			delete(st.reminded, k)
			delete(st.snoozed, k)
		}
	}
	if st.calStop != nil {
		st.calStop()
		st.calStop = nil
	}
	if !next.IsZero() {
		st.calStop = s.opt.After(next.Sub(now)+20*time.Millisecond, s.calRemind)
	}
	st.mu.Unlock()
	for _, c := range s.Cards() { // meetings that were cancelled or moved
		if k, ok := strings.CutPrefix(c.ID, meetCardPrefix); ok && !live[k] {
			s.HideCard(c.ID)
		}
	}
	for _, d := range show {
		s.showMeeting(d.e, d.stage == "soon", now)
	}
}

// islandShows: cards reach the user on the island (it runs, is on and not snoozed).
func (s *Server) islandShows(now time.Time) bool {
	isl := s.cfg.Get().Island
	return islandRunning.Load() && isl.Media && !isl.Snoozed(now)
}

// showMeeting shows e's card (soon: before the start); without an island, a notification that opens the link.
func (s *Server) showMeeting(e model.CalendarEvent, soon bool, now time.Time) {
	c := meetingCard(e, now)
	if !s.islandShows(now) {
		if soon { // the notification only once, before the start
			s.notify(platform.Note{Title: c.Title, Text: c.Text, URL: e.URL})
		}
		return
	}
	k := meetingKey(e)
	s.ShowCard(c, func(button string) {
		st := s.p25()
		switch button {
		case "join":
			if !meetingURL(e.URL) { // checked on arrival too (cleanEvents): never file:, ms-settings:, \\host…
				logf("meeting: join: not an https link")
			} else if err := s.opt.Desktop.OpenURL(e.URL); err != nil {
				logf("meeting: join: %v", err)
			}
			st.mu.Lock()
			st.reminded[k] = "gone"
			st.mu.Unlock()
		case "snooze":
			st.mu.Lock()
			st.snoozed[k] = s.now().Add(calSnooze)
			delete(st.reminded, k)
			st.mu.Unlock()
			s.calRemind()
		default: // ×: not again for this event
			st.mu.Lock()
			st.reminded[k] = "gone"
			st.mu.Unlock()
		}
	})
}
