// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
	"orbit/internal/registry"
)

// docs/PROTOCOL.md 25: timers, the calendar on the island, focus.

func TestRollTimer(t *testing.T) {
	t0 := t0()
	pomo := model.Timer{ID: "a", Minutes: 25, Pomodoro: true, State: model.TimerRunning, Ends: t0.Add(25 * time.Minute)}
	r, ended := rollTimer(pomo, t0.Add(10*time.Minute))
	if !ended.IsZero() || r.Phase != 0 || timerTitle(r) != "Focus 1/4" {
		t.Fatalf("mid-focus %+v %v", r, ended)
	}
	r, ended = rollTimer(pomo, t0.Add(26*time.Minute)) // the break started when focus ended
	if r.Phase != 1 || !r.Ends.Equal(t0.Add(30*time.Minute)) || !ended.Equal(t0.Add(25*time.Minute)) || timerTitle(r) != "Break 1/4" {
		t.Fatalf("break %+v", r)
	}
	// 4 × 25 + 3 × 5 + 15 = 130 min in all
	r, _ = rollTimer(pomo, t0.Add(129*time.Minute))
	if r.Phase != 7 || timerTitle(r) != "Long break" || r.State != model.TimerRunning {
		t.Fatalf("long break %+v", r)
	}
	r, ended = rollTimer(pomo, t0.Add(131*time.Minute))
	if r.State != model.TimerDone || !r.Ends.Equal(t0.Add(130*time.Minute)) || !ended.Equal(r.Ends) {
		t.Fatalf("done %+v", r)
	}
	pomo.Label = "Write"
	if timerTitle(pomo) != "Focus 1/4 · Write" {
		t.Fatal(timerTitle(pomo))
	}
	plain := model.Timer{ID: "b", Minutes: 4, State: model.TimerPaused, Left: 60_000}
	if r, _ := rollTimer(plain, t0.Add(time.Hour)); r.State != model.TimerPaused || timerTitle(r) != "Timer" {
		t.Fatal("a paused timer rolls")
	}
	if clockLeft(90*time.Second) != "1:30" || clockLeft(time.Hour+time.Second) != "1:00:01" || clockLeft(400*time.Millisecond) != "0:01" {
		t.Fatal("clockLeft")
	}
	bad := []model.Timer{{ID: "x y", Minutes: 5, State: "running", Ends: t0, At: t0}, {ID: "a", Minutes: 0, State: "running", Ends: t0, At: t0},
		{ID: "a", Minutes: 5, State: "running", At: t0}, {ID: "a", Minutes: 5, State: "running", Ends: t0, At: t0, Phase: 1},
		{ID: "a", Minutes: 5, State: "odd", Ends: t0, At: t0}, {ID: "a", Minutes: 5, State: "paused", Left: -1, At: t0}}
	for _, b := range bad {
		if cleanTimer(&b) {
			t.Errorf("accepted %+v", b)
		}
	}
	good := model.Timer{ID: "a", Minutes: 5, State: "paused", Left: 1000, Ends: t0, At: t0, Label: " Tea\x07 "}
	if !cleanTimer(&good) || !good.Ends.IsZero() || good.Label != "Tea" {
		t.Fatalf("clean %+v", good)
	}
}

func TestFocusPolicy(t *testing.T) {
	now := t0()
	p := policyOf(config.FocusPrefs{AllowApps: []string{"com.Slack"}})
	if p.calls != model.FocusCallsStarred || !p.repeat || !p.allowsApp("com.Slack") || p.allowsApp("com.whatsapp") || p.allowsApp("") {
		t.Fatalf("defaults %+v", p)
	}
	if !p.allowsCall("+1 555 0100", true, nil, now) || p.allowsCall("+1 555 0100", false, nil, now) {
		t.Fatal("starred")
	}
	before := []ringSeen{{digits: "15550100", at: now.Add(-2 * time.Minute)}}
	if !p.allowsCall("555-0100", false, before, now) {
		t.Fatal("a repeat caller within 3 min")
	}
	if p.allowsCall("555-0100", false, []ringSeen{{digits: "15550100", at: now.Add(-4 * time.Minute)}}, now) {
		t.Fatal("a repeat caller after 3 min")
	}
	if p.allowsCall("555-0199", false, before, now) || p.allowsCall("", false, before, now) {
		t.Fatal("another number")
	}
	p.repeat = false
	if p.allowsCall("555-0100", false, before, now) {
		t.Fatal("repeat callers off")
	}
	p.calls = model.FocusCallsAll
	if !p.allowsCall("555-0199", false, nil, now) {
		t.Fatal("all calls")
	}
	p.calls, p.repeat = model.FocusCallsNone, true
	if p.allowsCall("555-0199", true, nil, now) || !p.allowsCall("555-0100", false, before, now) {
		t.Fatal("no calls (repeat callers still get through)")
	}
	off := false
	got := policyFrom(model.FocusBody{Calls: "none", RepeatCallers: &off, AllowApps: []string{"com.a", "bad pkg"}}, config.FocusPrefs{})
	if got.calls != "none" || got.repeat || !slices.Equal(got.apps, []string{"com.a"}) {
		t.Fatalf("from a message %+v", got)
	}
}

// p25Env is an agent with a paired phone, a settable clock and a fake island.
func p25Env(t *testing.T) (*env, *syncClock, *[]platform.IslandCard) {
	t.Helper()
	clk := &syncClock{t: time.Now().UTC().Truncate(time.Second)} // cards expire on the island's (real) clock
	e := newEnv(t, func(o *Options, _ *registry.Options) { o.Now = clk.now })
	e.phone(t, "android-1")
	var cards []platform.IslandCard
	old := islandCardsSet
	islandCardsSet = func(c []platform.IslandCard) { cards = c }
	t.Cleanup(func() { islandCardsSet = old })
	return e, clk, &cards
}

func cardIDs(cs []platform.IslandCard) (out []string) {
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}

func TestTimersAPI(t *testing.T) {
	e, clk, cards := p25Env(t)
	w := e.req("POST", "/api/timers", local, "session", `{"label":"Write","pomodoro":true}`)
	var res struct{ Timer model.Timer }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Timer.Minutes != 25 || res.Timer.By != "self1" {
		t.Fatalf("start %d %s", w.Code, w.Body)
	}
	id := res.Timer.ID
	if w := e.req("POST", "/api/timers", local, "session", `{"minutes":601}`); w.Code != 400 {
		t.Fatalf("601 min: %d", w.Code)
	}
	if w := e.req("POST", "/api/timers", tsPeer, testKey, `{"minutes":5}`); w.Code == 200 {
		t.Fatal("a paired device starts timers through the API")
	}
	e.srv.bg.Wait()
	in := ofType(e.inbox(t, "android-1"), model.MsgTimer)
	if len(in) != 1 || in[0].To != "*" || !strings.Contains(string(in[0].Body), `"pomodoro":true`) {
		t.Fatalf("inbox %+v", in)
	}
	if len(*cards) != 1 || (*cards)[0].ID != "timer:"+id || (*cards)[0].Title != "Focus 1/4 · Write" || len((*cards)[0].Buttons) != 3 {
		t.Fatalf("card %+v", *cards)
	}

	clk.add(10 * time.Minute)
	if w := e.req("POST", "/api/timers/"+id, local, "session", `{"action":"pause"}`); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"left":900000`) {
		t.Fatalf("pause %d %s", w.Code, w.Body)
	}
	if (*cards)[0].Text != "Paused · 15:00 left" || !(*cards)[0].Ends.IsZero() || (*cards)[0].Buttons[0].ID != "resume" {
		t.Fatalf("paused card %+v", (*cards)[0])
	}
	clk.add(time.Hour) // paused: nothing moves
	e.req("POST", "/api/timers/"+id, local, "session", `{"action":"resume"}`)
	e.req("POST", "/api/timers/"+id, local, "session", `{"action":"add","minutes":5}`)
	tl := e.srv.timerList()
	if len(tl) != 1 || !tl[0].Ends.Equal(clk.now().Add(20*time.Minute)) {
		t.Fatalf("resumed + 5 min %+v", tl)
	}
	if w := e.req("POST", "/api/timers/nope", local, "session", `{"action":"pause"}`); w.Code != 404 {
		t.Fatalf("unknown %d", w.Code)
	}

	// the focus phase ends: the break starts by itself, with a notification (sound) and a new card title
	clk.add(20*time.Minute + time.Second)
	e.clock.fire()
	if tl := e.srv.timerList(); tl[0].Phase != 1 {
		t.Fatalf("phase %+v", tl[0])
	}
	if titles := e.desk.titles(); !slices.Contains(titles, "Break time") {
		t.Fatalf("notes %v", titles)
	}
	if (*cards)[0].Title != "Break 1/4" {
		t.Fatalf("card %+v", (*cards)[0])
	}

	// × hides the card until the phase changes
	e.srv.cardClicked("timer:"+id, "")
	if len(*cards) != 0 {
		t.Fatal("× didn't hide the card")
	}
	e.srv.timersChanged()
	if len(*cards) != 0 {
		t.Fatal("a hidden card came back by itself")
	}

	// a phone's change wins when newer; an older one doesn't
	old := tl[0]
	old.Label, old.At = "Old", clk.now().Add(-time.Hour)
	e.asPhoneMsg(t, "android-1", "t-old", model.MsgTimer, old)
	if e.srv.timerList()[0].Label == "Old" {
		t.Fatal("an older change won")
	}
	nw := e.srv.timerList()[0]
	nw.State, nw.Ends, nw.Left, nw.At = model.TimerPaused, time.Time{}, 60_000, clk.now().Add(time.Second)
	e.asPhoneMsg(t, "android-1", "t-new", model.MsgTimer, nw)
	if got := e.srv.timerList()[0]; got.State != model.TimerPaused || got.Left != 60_000 {
		t.Fatalf("a newer change lost %+v", got)
	}

	clk.add(5 * time.Second) // the stop is newer than the phone's change
	if w := e.req("DELETE", "/api/timers/"+id, local, "session", ""); w.Code != 200 {
		t.Fatalf("stop %d", w.Code)
	}
	e.srv.bg.Wait()
	if len(e.srv.timerList()) != 0 || len(*cards) != 0 {
		t.Fatal("stopped timer stays")
	}
	in = ofType(e.inbox(t, "android-1"), model.MsgTimer)
	if len(in) == 0 || !strings.Contains(string(in[len(in)-1].Body), `"state":"stopped"`) {
		t.Fatalf("no stop sent: %+v", in)
	}
	// a late update of the stopped timer doesn't bring it back
	e.asPhoneMsg(t, "android-1", "t-late", model.MsgTimer, nw)
	if len(e.srv.timerList()) != 0 {
		t.Fatal("a stopped timer came back")
	}

	// a plain timer that ends: Time's up (a Sticky card and a notification)
	e.req("POST", "/api/timers", local, "session", `{"minutes":1,"label":"Tea"}`)
	clk.add(61 * time.Second)
	e.clock.fire()
	if c := (*cards)[0]; c.Title != "Time's up" || !c.Sticky || c.Kind != "alert" || c.Text != "Tea" {
		t.Fatalf("done card %+v", c)
	}
	if n := e.desk.titles(); n[len(n)-1] != "Time's up" {
		t.Fatalf("notes %v", n)
	}
	e.srv.cardClicked((*cards)[0].ID, "done")
	if len(e.srv.timerList()) != 0 {
		t.Fatal("Done didn't end it")
	}
}

// asPhoneMsg posts a message as a paired phone and waits for its handling.
func (e *env) asPhoneMsg(t *testing.T, phone, id, typ string, body any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	m, _ := json.Marshal(model.Msg{ID: id, Type: typ, To: "*", Body: raw})
	if w := e.asPhone(t, phone, "POST", "/api/msg", string(m)); w.Code != 200 {
		t.Fatalf("msg %s: %d %s", typ, w.Code, w.Body)
	}
	e.srv.bg.Wait()
}

func TestCalendarCards(t *testing.T) {
	e, clk, cards := p25Env(t)
	islandRunning.Store(true)
	t.Cleanup(func() { islandRunning.Store(false) })
	e.cfg.Update(func(c *config.Config) error {
		c.Island.Media = true
		c.MeetingWake = &config.MeetingWake{Off: true, AwayAfter: 5}
		return nil
	})
	now := clk.now()
	sync := model.CalendarSyncBody{At: now, Events: []model.CalendarEvent{
		{ID: "1", Title: "Standup", Start: now.Add(10 * time.Minute), End: now.Add(25 * time.Minute), URL: "https://meet.google.com/abc-defg-hij"},
		{ID: "2", Title: "Lunch", Start: now.Add(time.Hour), End: now.Add(2 * time.Hour), URL: "http://example.com/x"},
		{ID: "3", Title: "Broken", Start: now.Add(time.Hour), End: now.Add(time.Hour)},
	}}
	e.asPhoneMsg(t, "android-1", "c1", model.MsgCalendarSync, sync)
	view := e.srv.calendarView()
	evs := view["events"].([]model.CalendarEvent)
	if len(evs) != 2 || evs[1].URL != "" || view["next"].(model.CalendarEvent).ID != "1" {
		t.Fatalf("events %+v", view)
	}
	if len(*cards) != 0 {
		t.Fatal("a card before its time")
	}
	if in := e.inbox(t, "android-1"); len(ofType(in, model.MsgCalendarSync)) != 0 {
		t.Fatal("calendar_sync went into a phone's inbox")
	}
	clk.add(5 * time.Minute)
	e.clock.fire()
	if len(*cards) != 1 || (*cards)[0].Title != "Standup in 5 min" || !strings.Contains((*cards)[0].Text, "Google Meet") ||
		(*cards)[0].Buttons[0].ID != "join" || !(*cards)[0].Ends.Equal(now.Add(10*time.Minute)) {
		t.Fatalf("card %+v", *cards)
	}
	e.srv.cardClicked((*cards)[0].ID, "snooze")
	if len(*cards) != 0 {
		t.Fatal("snooze kept the card")
	}
	clk.add(2*time.Minute + time.Second)
	e.clock.fire()
	if len(*cards) != 1 || (*cards)[0].Title != "Standup in 3 min" {
		t.Fatalf("after snooze %+v", *cards)
	}
	e.srv.cardClicked((*cards)[0].ID, "join")
	if e.desk.openedURLs()[0] != "https://meet.google.com/abc-defg-hij" {
		t.Fatalf("join opened %v", e.desk.openedURLs())
	}
	if e.srv.inMeeting(clk.now()) {
		t.Fatal("in a meeting before it started")
	}
	clk.add(3 * time.Minute)
	e.clock.fire()
	if !e.srv.inMeeting(clk.now()) || len(*cards) != 0 {
		t.Fatalf("meeting on: %v cards %v", e.srv.inMeeting(clk.now()), cardIDs(*cards))
	}

	// an older list loses; an empty newer one clears
	e.asPhoneMsg(t, "android-1", "c0", model.MsgCalendarSync, model.CalendarSyncBody{At: now.Add(-time.Hour)})
	if len(e.srv.calEvents(clk.now())) != 2 {
		t.Fatal("an older list won")
	}
	e.asPhoneMsg(t, "android-1", "c2", model.MsgCalendarSync, model.CalendarSyncBody{At: clk.now()})
	if len(e.srv.calEvents(clk.now())) != 0 || e.srv.inMeeting(clk.now()) {
		t.Fatal("an empty list didn't clear")
	}

	// the island off: a notification instead of a card; reminders off: nothing
	e.cfg.Update(func(c *config.Config) error { c.Island.Media = false; return nil })
	soon := clk.now().Add(3 * time.Minute)
	e.asPhoneMsg(t, "android-1", "c3", model.MsgCalendarSync, model.CalendarSyncBody{At: clk.now().Add(time.Second),
		Events: []model.CalendarEvent{{ID: "9", Title: "Review", Start: soon, End: soon.Add(time.Hour)}}})
	if n := e.desk.titles(); n[len(n)-1] != "Review in 3 min" || len(*cards) != 0 {
		t.Fatalf("notes %v cards %v", n, cardIDs(*cards))
	}

	// settings
	if w := e.req("PUT", "/api/config", local, "session", `{"island":{"meetingLead":16}}`); w.Code != 400 {
		t.Fatalf("lead 16: %d", w.Code)
	}
	if w := e.req("PUT", "/api/config", local, "session", `{"island":{"meetings":false,"meetingLead":10}}`); w.Code != 200 {
		t.Fatalf("put %d %s", w.Code, w.Body)
	}
	if isl := e.cfg.Get().Island; isl.MeetingsOn() || isl.Lead() != 10 {
		t.Fatalf("island %+v", isl)
	}
	if !e.cfg.Get().Island.TimerPillOn() {
		t.Fatal("the timer pill is on by default")
	}
	if w := e.req("PUT", "/api/config", local, "session", `{"island":{"timerPill":false}}`); w.Code != 200 || e.cfg.Get().Island.TimerPillOn() {
		t.Fatalf("timerPill off: %d %s", w.Code, w.Body)
	}
	if meetingService("https://us02web.zoom.us/j/1") != "Zoom" || meetingService("https://evil.com/meet.google.com") != "" {
		t.Fatal("services")
	}
}

func TestFocus(t *testing.T) {
	e, _, cards := p25Env(t)
	var dnd []bool
	oldR, oldS, oldOK := dndRead, dndSet, dndSettable
	t.Cleanup(func() { dndRead, dndSet, dndSettable = oldR, oldS, oldOK })
	dndRead = func() (bool, bool) { return false, true }
	dndSet = func(on bool) error { dnd = append(dnd, on); return nil }
	dndSettable = func() bool { return true }
	if w := e.req("PUT", "/api/config", local, "session", `{"focus":{"calls":"nobody"}}`); w.Code != 400 {
		t.Fatalf("bad calls %d", w.Code)
	}
	if w := e.req("PUT", "/api/config", local, "session", `{"focus":{"allowApps":["com.Slack","com.Slack"],"calls":"starred"}}`); w.Code != 200 {
		t.Fatalf("put focus %d %s", w.Code, w.Body)
	}
	if f := e.cfg.Get().Focus; !slices.Equal(f.AllowApps, []string{"com.Slack"}) || !f.Repeat() {
		t.Fatalf("focus prefs %+v", f)
	}

	if w := e.req("POST", "/api/focus", local, "session", `{"on":true}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":true`) {
		t.Fatalf("focus on %d %s", w.Code, w.Body)
	}
	e.srv.bg.Wait()
	tl := e.srv.timerList()
	if len(tl) != 1 || !tl[0].Focus || !tl[0].Pomodoro || !slices.Equal(dnd, []bool{true}) {
		t.Fatalf("timer %+v dnd %v", tl, dnd)
	}
	in := ofType(e.inbox(t, "android-1"), model.MsgFocus)
	var fb model.FocusBody
	if len(in) != 1 || json.Unmarshal(in[0].Body, &fb) != nil || !fb.On || fb.Calls != "starred" || fb.Timer != tl[0].ID ||
		!slices.Equal(fb.AllowApps, []string{"com.Slack"}) {
		t.Fatalf("focus msg %+v", in)
	}
	if len(*cards) != 1 {
		t.Fatalf("cards %v", cardIDs(*cards))
	}

	// notifications: only the allowed apps toast
	n0 := len(e.desk.titles())
	e.asPhoneMsg(t, "android-1", "n1", model.MsgNotification, model.NotificationBody{Key: "k1", Pkg: "com.whatsapp", App: "WhatsApp", Title: "Hi", Category: "msg"})
	e.asPhoneMsg(t, "android-1", "n2", model.MsgNotification, model.NotificationBody{Key: "k2", Pkg: "com.Slack", App: "Slack", Title: "Deploy", Category: "msg"})
	if n := e.desk.titles()[n0:]; len(n) != 1 || !strings.HasSuffix(n[0], "Slack") {
		t.Fatalf("toasts during focus %v", n)
	}
	w := e.req("GET", "/api/focus/apps", local, "session", "")
	if !strings.Contains(w.Body.String(), `"pkg":"com.whatsapp","app":"WhatsApp"`) || !strings.Contains(w.Body.String(), `"pkg":"sms"`) {
		t.Fatalf("apps %s", w.Body)
	}

	// calls: an unknown caller is held off this PC; calling again within 3 min gets through
	ring := model.CallBody{CallID: "c1", State: model.CallRinging, Number: "+1 555 0100", Incoming: true}
	if !e.srv.focusHoldsCall("android-1", ring) || !e.srv.focusHidesCall("android-1") {
		t.Fatal("an unknown caller rang through")
	}
	e.srv.focusHoldsCall("android-1", model.CallBody{CallID: "c1", State: model.CallIdle})
	ring.CallID, ring.Starred = "c2", false
	if e.srv.focusHoldsCall("android-1", ring) || e.srv.focusHidesCall("android-1") {
		t.Fatal("a repeat caller was held")
	}
	e.srv.focusHoldsCall("android-1", model.CallBody{CallID: "c2", State: model.CallIdle})
	if e.srv.focusHoldsCall("android-1", model.CallBody{CallID: "c3", State: model.CallRinging, Number: "999", Incoming: true, Starred: true}) {
		t.Fatal("a starred caller was held")
	}

	// a newer focus off from another device ends it here and puts DND back; older ones are ignored
	e.asPhoneMsg(t, "android-1", "f-old", model.MsgFocus, model.FocusBody{On: false, At: t0().Add(-time.Hour)})
	if on, _ := e.srv.focusOn(); !on {
		t.Fatal("an older focus off won")
	}
	if w := e.req("POST", "/api/focus", local, "session", `{"on":false}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":false`) {
		t.Fatalf("off %d %s", w.Code, w.Body)
	}
	if !slices.Equal(dnd, []bool{true, false}) || len(e.srv.timerList()) != 0 {
		t.Fatalf("dnd %v timers %v", dnd, e.srv.timerList())
	}
	n0 = len(e.desk.titles())
	e.asPhoneMsg(t, "android-1", "n3", model.MsgNotification, model.NotificationBody{Key: "k3", Pkg: "com.whatsapp", App: "WhatsApp", Title: "Back", Category: "msg"})
	if len(e.desk.titles()) != n0+1 {
		t.Fatal("notifications stay quiet after focus")
	}
	if e.srv.focusHoldsCall("android-1", model.CallBody{CallID: "c4", State: model.CallRinging, Number: "777", Incoming: true}) {
		t.Fatal("a call held outside focus")
	}

	// the shortcut toggles it
	if !validShortcutID("focus") || e.srv.RunHomeShortcut("focus") != nil {
		t.Fatal("focus shortcut")
	}
	if on, _ := e.srv.focusOn(); !on {
		t.Fatal("the shortcut didn't start focus")
	}
	tl = e.srv.timerList()
	e.srv.timerAction(tl[0].ID, "stop", 0) // stopping its timer ends focus
	if on, _ := e.srv.focusOn(); on {
		t.Fatal("focus outlived its timer")
	}
}

func (d *fakeDesktop) openedURLs() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.opened)
}

// A paired phone starts and ends focus everywhere through a PC (POST /api/focus with permission media).
func TestFocusFromPhone(t *testing.T) {
	e, _, _ := p25Env(t)
	oldR, oldS, oldOK := dndRead, dndSet, dndSettable
	t.Cleanup(func() { dndRead, dndSet, dndSettable = oldR, oldS, oldOK })
	var dnd []bool
	dndRead = func() (bool, bool) { return false, true }
	dndSet = func(on bool) error { dnd = append(dnd, on); return nil }
	dndSettable = func() bool { return true }
	if w := e.asPhone(t, "android-1", "POST", "/api/focus", `{"on":true}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":true`) {
		t.Fatalf("phone focus on %d %s", w.Code, w.Body)
	}
	e.srv.bg.Wait()
	if w := e.asPhone(t, "android-1", "GET", "/api/focus", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":true`) {
		t.Fatalf("phone get focus %d %s", w.Code, w.Body)
	}
	if in := ofType(e.inbox(t, "android-1"), model.MsgFocus); len(in) != 1 {
		t.Fatalf("focus msg %+v", in)
	}
	if w := e.asPhone(t, "android-1", "POST", "/api/focus", `{"on":false}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":false`) {
		t.Fatalf("phone focus off %d %s", w.Code, w.Body)
	}
	e.srv.bg.Wait()
	if !slices.Equal(dnd, []bool{true, false}) {
		t.Fatalf("dnd %v", dnd)
	}
	if w := e.req("POST", "/api/focus", tsPeer, "", `{"on":true}`); w.Code != 401 && w.Code != 403 {
		t.Fatalf("unpaired caller %d", w.Code)
	}
}
