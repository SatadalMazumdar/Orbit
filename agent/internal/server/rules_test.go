// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
	"orbit/internal/registry"
)

var ist = time.FixedZone("IST", 5*3600+1800)

func TestNormalizeRules(t *testing.T) {
	on := true
	in := []config.Rule{
		{Name: " Leave ", Enabled: true, Trigger: config.RuleTrigger{Type: "leave_home", Percent: 40, At: "10:00"},
			Actions: []config.RuleAction{{Type: "device", DeviceID: "*pc", Action: "lock", DelaySec: 5},
				{Type: "device", DeviceID: "desk", Action: "sleep", DelaySec: 600, Text: "x"},
				{Type: "left_behind_alerts", On: &on}}},
		{ID: "r:b", Name: "Low", Trigger: config.RuleTrigger{Type: "battery_below"},
			Actions: []config.RuleAction{{Type: "island_alert", Text: "{device} is at {level} %"}}},
		{Name: "Full", Trigger: config.RuleTrigger{Type: "battery_full"}, Actions: []config.RuleAction{{Type: "pause_media"}}},
		{Name: "Night", Trigger: config.RuleTrigger{Type: "time", At: "23:30", Days: []int{5, 1, 1}, WindowMin: 120},
			Conditions: []config.RuleCondition{{Type: "pc_idle", Min: 15, From: "x"}},
			Actions:    []config.RuleAction{{Type: "scene", SceneID: "s:night"}}},
		{Name: "Desk", Trigger: config.RuleTrigger{Type: "active_on"}, Actions: []config.RuleAction{{Type: "notifications_here"}}},
	}
	out, err := normalizeRules(in)
	if err != nil {
		t.Fatal(err)
	}
	r := out[0]
	if !strings.HasPrefix(r.ID, "r:") || len(r.ID) != 10 || r.Name != "Leave" || r.Trigger.Percent != 0 || r.Trigger.At != "" {
		t.Errorf("rule 0 %+v", r)
	}
	if r.Actions[0].DelaySec != 5 || r.Actions[1].DelaySec != 600 || r.Actions[1].Text != "" || r.Actions[2].On == nil {
		t.Errorf("actions %+v", r.Actions)
	}
	if out[1].Trigger.Percent != 20 || out[2].Trigger.Percent != 100 || out[2].Actions[0].Target != "this" {
		t.Errorf("defaults %+v %+v", out[1], out[2])
	}
	if d := out[3].Trigger.Days; len(d) != 2 || d[0] != 1 || d[1] != 5 || out[3].Conditions[0].From != "" {
		t.Errorf("time rule %+v", out[3])
	}
	if out[4].Trigger.IdleMin != 5 {
		t.Errorf("active_on default %+v", out[4].Trigger)
	}
	if in[1].Actions[0].Text != "{device} is at {level} %" || in[0].Trigger.Percent != 40 {
		t.Error("normalize changed its input")
	}

	act := []config.RuleAction{{Type: "pause_media"}}
	bad := map[string]config.Rule{
		"name":       {Trigger: config.RuleTrigger{Type: "active_on"}, Actions: act},
		"trigger":    {Name: "A", Trigger: config.RuleTrigger{Type: "sunrise"}, Actions: act},
		"no actions": {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}},
		"time":       {Name: "A", Trigger: config.RuleTrigger{Type: "time", At: "24:00"}, Actions: act},
		"day":        {Name: "A", Trigger: config.RuleTrigger{Type: "time", At: "07:00", Days: []int{7}}, Actions: act},
		"window":     {Name: "A", Trigger: config.RuleTrigger{Type: "time", At: "07:00", WindowMin: 721}, Actions: act},
		"percent":    {Name: "A", Trigger: config.RuleTrigger{Type: "battery_below", Percent: 99}, Actions: act},
		"full":       {Name: "A", Trigger: config.RuleTrigger{Type: "battery_full", Percent: 40}, Actions: act},
		"idle":       {Name: "A", Trigger: config.RuleTrigger{Type: "active_on", IdleMin: 999}, Actions: act},
		"cond":       {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Conditions: []config.RuleCondition{{Type: "pc_idle"}}, Actions: act},
		"between":    {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Conditions: []config.RuleCondition{{Type: "between", From: "9:00", To: "17:00"}}, Actions: act},
		"action":     {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Actions: []config.RuleAction{{Type: "explode"}}},
		"device":     {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Actions: []config.RuleAction{{Type: "device", Action: "lock"}}},
		"verb":       {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Actions: []config.RuleAction{{Type: "device", DeviceID: "d", Action: "fly"}}},
		"delay":      {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Actions: []config.RuleAction{{Type: "device", DeviceID: "d", Action: "sleep", DelaySec: 3601}}},
		"alert":      {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Actions: []config.RuleAction{{Type: "island_alert", Text: " "}}},
		"target":     {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Actions: []config.RuleAction{{Type: "pause_media", Target: "phone"}}},
		"left":       {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Actions: []config.RuleAction{{Type: "left_behind_alerts"}}},
		"scene":      {Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Actions: []config.RuleAction{{Type: "scene"}}},
	}
	for name, r := range bad {
		if _, err := normalizeRules([]config.Rule{r}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	two := config.Rule{ID: "r:x", Name: "A", Trigger: config.RuleTrigger{Type: "active_on"}, Actions: act}
	if _, err := normalizeRules([]config.Rule{two, two}); err == nil {
		t.Error("duplicate id accepted")
	}
	if _, err := normalizeRules(make([]config.Rule, config.MaxRules+1)); err == nil || !strings.Contains(err.Error(), "at most 32") {
		t.Errorf("33 rules: %v", err)
	}
}

func TestTimeWindow(t *testing.T) {
	at := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, ist) }   // 2026-11-05 is a Thursday
	night := config.RuleTrigger{Type: "time", At: "23:30", WindowMin: 120, Days: []int{4}} // Thursday nights
	cases := []struct {
		trig  config.RuleTrigger
		now   time.Time
		ok    bool
		start time.Time
	}{
		{night, at(5, 23, 29), false, time.Time{}},
		{night, at(5, 23, 30), true, at(5, 23, 30)},
		{night, at(6, 0, 45), true, at(5, 23, 30)}, // past midnight: still Thursday's window
		{night, at(6, 1, 30), false, time.Time{}},  // the window has ended
		{night, at(6, 23, 45), false, time.Time{}}, // Friday isn't one of the days
		{night, at(4, 0, 15), false, time.Time{}},  // Wednesday's window
		{config.RuleTrigger{At: "07:00"}, at(5, 7, 0), true, at(5, 7, 0)},
		{config.RuleTrigger{At: "07:00"}, at(5, 7, 1), false, time.Time{}}, // no window: that minute only
		{config.RuleTrigger{At: "bad"}, at(5, 7, 0), false, time.Time{}},
	}
	for i, c := range cases {
		start, ok := timeWindow(c.trig, c.now)
		if ok != c.ok || !start.Equal(c.start) {
			t.Errorf("%d: %v → %v %v, want %v %v", i, c.now, start, ok, c.start, c.ok)
		}
	}
	if !between("22:00", "06:00", at(5, 23, 0)) || !between("22:00", "06:00", at(6, 5, 59)) || between("22:00", "06:00", at(5, 6, 0)) ||
		!between("09:00", "17:00", at(5, 9, 0)) || between("09:00", "17:00", at(5, 17, 0)) || !between("08:00", "08:00", at(5, 3, 0)) {
		t.Error("between")
	}
}

func TestBatteryStep(t *testing.T) {
	type step struct {
		level          int
		charging, plug bool
		fire           bool
	}
	run := func(trig string, pct int, steps []step) {
		t.Helper()
		latched, seen := false, false
		for i, s := range steps {
			fire, next := batteryStep(trig, pct, model.Battery{Level: s.level, Charging: s.charging, Plugged: s.plug}, latched, seen)
			if fire != s.fire {
				t.Errorf("%s step %d (%d %%): fire %v", trig, i, s.level, fire)
			}
			latched, seen = next, true
		}
	}
	run("battery_below", 20, []step{
		{level: 15},                                              // already low at first sight: no alert
		{level: 23, charging: true}, {level: 26, charging: true}, // back past 20 + 5: re-armed
		{level: 21}, {level: 19, fire: true}, {level: 18}, // once per crossing
		{level: 22}, {level: 19}, // 22 isn't 25: still latched
		{level: 25}, {level: 19, plug: true}, {level: 18, fire: true}, // plugged doesn't count, unplugged below does
	})
	run("battery_full", 100, []step{
		{level: 80, charging: true}, {level: 100, plug: true, fire: true}, {level: 100, plug: true},
		{level: 97}, {level: 100, plug: true}, // not 5 % down: no second reminder
		{level: 94}, {level: 100, charging: true, fire: true},
	})
}

func TestIdleEnded(t *testing.T) {
	var st rulesState
	t0 := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	steps := []struct {
		after time.Duration
		idle  time.Duration
		ok    bool
	}{
		{0, 4 * time.Minute, false},                             // first reading
		{5 * time.Second, 4*time.Minute + 5*time.Second, false}, // still idle
		{5 * time.Second, 2 * time.Second, true},                // input: the streak was ~4 min 8 s
		{5 * time.Second, 1 * time.Second, true},                // more input
		{5 * time.Second, 6 * time.Second, false},
	}
	now := t0
	for i, s := range steps {
		now = now.Add(s.after)
		streak, ok := st.idleEnded(s.idle, now)
		if ok != s.ok {
			t.Fatalf("%d: ok %v", i, ok)
		}
		if i == 2 && (streak < 4*time.Minute+7*time.Second || streak > 4*time.Minute+9*time.Second) {
			t.Fatalf("streak %v", streak)
		}
	}
}

// rulesEnv: a test server with a settable clock and idle time.
type rulesEnv struct {
	*env
	mu    sync.Mutex
	now   time.Time
	idle  time.Duration
	cards []platform.IslandCard
}

func newRulesEnv(t *testing.T) *rulesEnv {
	re := &rulesEnv{now: time.Now().In(ist)}
	re.env = newEnv(t, func(o *Options, ro *registry.Options) {
		o.Now = func() time.Time { re.mu.Lock(); defer re.mu.Unlock(); return re.now }
		o.UserIdle = func() time.Duration { re.mu.Lock(); defer re.mu.Unlock(); return re.idle }
	})
	old := islandCardsSet
	islandCardsSet = func(c []platform.IslandCard) { re.mu.Lock(); re.cards = c; re.mu.Unlock() }
	t.Cleanup(func() { islandCardsSet = old })
	return re
}

func (re *rulesEnv) set(now time.Time, idle time.Duration) {
	re.mu.Lock()
	re.now, re.idle = now, idle
	re.mu.Unlock()
}

func (re *rulesEnv) putRules(t *testing.T, rules ...config.Rule) []config.Rule {
	t.Helper()
	b, _ := json.Marshal(rulesBody{Rules: rules})
	w := re.req("PUT", "/api/rules", local, "session", string(b))
	if w.Code != 200 {
		t.Fatalf("put rules: %d %s", w.Code, w.Body)
	}
	var out rulesBody
	json.Unmarshal(w.Body.Bytes(), &out)
	return out.Rules
}

func (re *rulesEnv) runs(t *testing.T) []model.RuleRun {
	t.Helper()
	re.srv.bg.Wait()
	st := re.srv.rulesSt()
	st.mu.Lock()
	defer st.mu.Unlock()
	return slices.Clone(st.log)
}

func alertRule(name string, trig config.RuleTrigger, conds ...config.RuleCondition) config.Rule {
	return config.Rule{Name: name, Enabled: true, Trigger: trig, Conditions: conds,
		Actions: []config.RuleAction{{Type: "island_alert", Text: "{device} {level}"}}}
}

func TestRulesAPI(t *testing.T) {
	re := newRulesEnv(t)
	if w := re.req("GET", "/api/rules", local, "session", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"rules":[]`) {
		t.Fatalf("empty: %d %s", w.Code, w.Body)
	}
	got := re.putRules(t, alertRule("Low", config.RuleTrigger{Type: "battery_below"}))
	if len(got) != 1 || got[0].ID == "" || got[0].Trigger.Percent != 20 {
		t.Fatalf("put → %+v", got)
	}
	if w := re.req("PUT", "/api/rules", local, "session", `{"rules":[{"name":"x","trigger":{"type":"nope"},"actions":[{"type":"pause_media"}]}]}`); w.Code != 400 ||
		!strings.Contains(errorOf(t, w), "unknown trigger") {
		t.Fatalf("bad put: %d %s", w.Code, w.Body)
	}
	// paired devices: read with the scenes permission, never write
	if w := re.asPhone(t, "android-1", "GET", "/api/rules", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"Low"`) {
		t.Fatalf("phone get: %d %s", w.Code, w.Body)
	}
	if w := re.asPhone(t, "android-1", "PUT", "/api/rules", `{"rules":[]}`); w.Code != 403 {
		t.Fatalf("phone put: %d", w.Code)
	}
	re.setPerm("android-1", auth.PermScenes, auth.Deny)
	if w := re.asPhone(t, "android-1", "GET", "/api/rules/log", ""); w.Code != 403 {
		t.Fatalf("phone log without scenes: %d", w.Code)
	}
	if w := re.req("GET", "/api/rules/log", local, "session", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"runs":[]`) {
		t.Fatalf("log: %d %s", w.Code, w.Body)
	}
}

// A phone leaving home runs the rule once per occurrence, from paired phones only; stale and repeated events don't.
func TestRuleHomeEvents(t *testing.T) {
	re := newRulesEnv(t)
	off := false
	r := config.Rule{Name: "Leave", Enabled: true, Trigger: config.RuleTrigger{Type: "leave_home"},
		Actions: []config.RuleAction{{Type: "island_alert", Text: "{device} left"}, {Type: "left_behind_alerts", On: &off}}}
	re.putRules(t, r, alertRule("Back", config.RuleTrigger{Type: "arrive_home", Device: "android-2"}))
	re.phone(t, "android-1")
	re.phone(t, "android-2")
	ip, tok := re.phoneAuth(t, "android-1")
	post := func(id string, typ string, b any) {
		t.Helper()
		m := model.Msg{ID: id, Type: typ, To: "*", Time: re.now, Body: body(b)}
		raw, _ := json.Marshal(m)
		if w := re.req("POST", "/api/msg", ip+":1", tok, string(raw)); w.Code != 200 {
			t.Fatalf("post: %d %s", w.Code, w.Body)
		}
		re.srv.bg.Wait()
	}
	since := re.now.Add(-time.Minute)
	post("aaaa000000000001", model.MsgHomeState, model.HomeStateBody{Home: false, Since: since})
	post("aaaa000000000002", model.MsgHomeState, model.HomeStateBody{Home: false, Since: since}) // resent: same occurrence
	runs := re.runs(t)
	if len(runs) != 1 || runs[0].Name != "Leave" || !runs[0].OK || !strings.Contains(runs[0].Trigger, "left home") {
		t.Fatalf("runs %+v", runs)
	}
	if len(re.cards) != 1 || re.cards[0].Kind != "alert" || re.cards[0].Text != "Dev android-1 left" {
		t.Fatalf("cards %+v", re.cards)
	}
	// left_behind_alerts went to both phones; the home_state never reached the other phone's inbox
	var lb int
	for _, m := range re.inbox(t, "android-2") {
		if m.Type == model.MsgHomeState {
			t.Fatal("home_state queued for a phone")
		}
		if m.Type == model.MsgLeftBehind && string(m.Body) == `{"on":false}` {
			lb++
		}
	}
	if lb != 1 {
		t.Fatalf("left_behind_alerts to android-2: %d", lb)
	}
	// coming home: the rule watches android-2 only
	post("aaaa000000000003", model.MsgHomeState, model.HomeStateBody{Home: true, Since: re.now})
	// a stale event (queued for an hour) only updates the state
	post("aaaa000000000004", model.MsgHomeState, model.HomeStateBody{Home: false, Since: re.now.Add(-time.Hour)})
	if runs := re.runs(t); len(runs) != 1 {
		t.Fatalf("runs after arrive / stale %+v", runs)
	}
	// a PC can't fake a phone's state (and an unpaired sender is ignored)
	re.srv.onRuleMsg(model.Msg{Type: model.MsgHomeState, From: "peer1", Time: re.now, Body: body(model.HomeStateBody{Home: false, Since: re.now})})
	re.srv.onRuleMsg(model.Msg{Type: model.MsgHomeState, From: "stranger", Time: re.now, Body: body(model.HomeStateBody{Home: false, Since: re.now})})
	if runs := re.runs(t); len(runs) != 1 {
		t.Fatalf("runs after fakes %+v", runs)
	}

	// accessory events: earbuds connecting to the phone pause this PC's media
	re.putRules(t, config.Rule{Name: "Buds", Enabled: true, Trigger: config.RuleTrigger{Type: "accessory_connected", Kind: "earbuds"},
		Actions: []config.RuleAction{{Type: "pause_media"}}})
	post("aaaa000000000005", model.MsgAccessoryState, model.AccessoryStateBody{ID: "bt:AABB", Name: "Buds", Kind: "headphones", Connected: true, At: re.now})
	post("aaaa000000000006", model.MsgAccessoryState, model.AccessoryStateBody{ID: "bt:CCDD", Name: "Buds", Kind: "earbuds", Connected: false, At: re.now})
	post("aaaa000000000007", model.MsgAccessoryState, model.AccessoryStateBody{ID: "bt:CCDD", Name: "Buds", Kind: "earbuds", Connected: true, At: re.now})
	runs = re.runs(t)
	if len(runs) != 2 || runs[0].Name != "Buds" || !strings.Contains(runs[0].Trigger, "Buds connected to") {
		t.Fatalf("accessory runs %+v", runs)
	}
	if !strings.Contains(runs[0].Message, "1") { // one step (this PC's pause_media) was run
		t.Fatalf("message %q", runs[0].Message)
	}
}

// A phone controls the occurrence keys of its home / accessory events: a repeated state never re-fires (whatever
// since/at say), one rule runs at most once per ruleMinGap per phone, and the remembered keys / states are bounded.
func TestRuleEventsFromPhoneLimited(t *testing.T) {
	re := newRulesEnv(t)
	re.putRules(t, alertRule("Buds", config.RuleTrigger{Type: "accessory_connected"}),
		alertRule("Leave", config.RuleTrigger{Type: "leave_home"}))
	re.phone(t, "android-1")
	ip, tok := re.phoneAuth(t, "android-1")
	n := 0
	post := func(typ string, b any) {
		t.Helper()
		n++
		m := model.Msg{ID: fmt.Sprintf("bbbb%012d", n), Type: typ, To: "*", Time: re.now, Body: body(b)}
		raw, _ := json.Marshal(m)
		if w := re.req("POST", "/api/msg", ip+":1", tok, string(raw)); w.Code != 200 {
			t.Fatalf("post: %d %s", w.Code, w.Body)
		}
		re.srv.bg.Wait()
	}
	acc := func(on bool, at time.Time) {
		post(model.MsgAccessoryState, model.AccessoryStateBody{ID: "bt:AABB", Name: "Buds", Connected: on, At: at})
	}
	count := func(name string) (c int) {
		for _, r := range re.runs(t) {
			if r.Name == name {
				c++
			}
		}
		return c
	}
	acc(true, re.now)
	acc(true, re.now.Add(-time.Second)) // same state, a new "at": not a new occurrence
	acc(true, re.now.Add(-2*time.Second))
	if c := count("Buds"); c != 1 {
		t.Fatalf("repeated state fired: %d runs", c)
	}
	acc(false, re.now)
	acc(true, re.now) // a real change, but within ruleMinGap of the last run
	if c := count("Buds"); c != 1 {
		t.Fatalf("not rate-limited: %d runs", c)
	}
	re.set(re.now.Add(ruleMinGap+time.Second), 0)
	acc(false, re.now)
	acc(true, re.now)
	if c := count("Buds"); c != 2 {
		t.Fatalf("after the gap: %d runs", c)
	}
	// home: a new "since" for the same state isn't a new departure
	post(model.MsgHomeState, model.HomeStateBody{Home: false, Since: re.now})
	post(model.MsgHomeState, model.HomeStateBody{Home: false, Since: re.now.Add(-time.Second)})
	if c := count("Leave"); c != 1 {
		t.Fatalf("leave runs %d", c)
	}
	// bounded state
	st := re.srv.rulesSt()
	st.mu.Lock()
	for i := range maxRuleKeys + 100 {
		st.remember(fmt.Sprint("k", i), re.now.Add(time.Duration(i)))
	}
	for i := range maxAccStates + 100 {
		st.accChanged(fmt.Sprint("android-1|acc:", i), true, re.now.Add(time.Duration(i)))
	}
	_, newest := st.done[fmt.Sprint("k", maxRuleKeys+99)]
	nd, na := len(st.done), len(st.acc)
	st.mu.Unlock()
	if nd > maxRuleKeys || na > maxAccStates || !newest {
		t.Fatalf("done %d acc %d newest kept %v", nd, na, newest)
	}
}

// A time rule with an idle condition waits in its window (across midnight) until the PC is idle, then runs once.
func TestRuleTimeIdle(t *testing.T) {
	re := newRulesEnv(t)
	re.putRules(t, alertRule("Night", config.RuleTrigger{Type: "time", At: "23:30", WindowMin: 120},
		config.RuleCondition{Type: "pc_idle", Min: 15}))
	at := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, ist) }
	re.set(at(5, 23, 20), time.Hour)
	re.srv.checkRules()
	re.set(at(5, 23, 31), time.Minute) // in use
	re.srv.checkRules()
	if runs := re.runs(t); len(runs) != 0 {
		t.Fatalf("ran early or while in use %+v", runs)
	}
	re.set(at(6, 0, 20), 20*time.Minute) // after midnight, idle now
	re.srv.checkRules()
	re.set(at(6, 0, 25), 25*time.Minute)
	re.srv.checkRules()
	if runs := re.runs(t); len(runs) != 1 || runs[0].Trigger != "It's 23:30" {
		t.Fatalf("runs %+v", runs)
	}
	re.set(at(6, 23, 30), time.Hour) // the next night
	re.srv.checkRules()
	if runs := re.runs(t); len(runs) != 2 {
		t.Fatalf("next night %d runs", len(runs))
	}
}

// Sitting down after ≥ 5 min idle runs active_on once; notifications_here switches this PC's setting on and
// takes the claim.
func TestRuleActiveOn(t *testing.T) {
	re := newRulesEnv(t)
	re.cfg.Update(func(c *config.Config) error { c.Notify = false; return nil })
	re.putRules(t, config.Rule{Name: "Desk", Enabled: true, Trigger: config.RuleTrigger{Type: "active_on"},
		Actions: []config.RuleAction{{Type: "notifications_here"}}})
	t0 := time.Now().In(ist)
	re.set(t0, 2*time.Minute)
	re.srv.checkRules()
	re.set(t0.Add(5*time.Second), time.Second) // input after 2 min: too short
	re.srv.checkRules()
	re.set(t0.Add(10*time.Minute), 10*time.Minute-5*time.Second)
	re.srv.checkRules()
	if runs := re.runs(t); len(runs) != 0 {
		t.Fatalf("ran %+v", runs)
	}
	re.set(t0.Add(10*time.Minute+5*time.Second), time.Second) // back after ~10 min
	re.srv.checkRules()
	re.set(t0.Add(10*time.Minute+10*time.Second), 2*time.Second)
	re.srv.checkRules()
	runs := re.runs(t)
	if len(runs) != 1 || !runs[0].OK || runs[0].Trigger != "You're back at Desk" {
		t.Fatalf("runs %+v", runs)
	}
	if c := re.cfg.Get(); !c.Notify {
		t.Fatal("notify not switched on")
	}
	if re.srv.claimedBy(claimNotifs) != "self1" || re.srv.notifsElsewhere() {
		t.Fatal("claim")
	}
	// another PC's newer claim wins only while that PC is online (peer1 isn't in the registry here)
	re.srv.setClaim(claimNotifs, "peer1", re.now.Add(time.Second))
	if re.srv.notifsElsewhere() {
		t.Fatal("an offline PC's claim counted")
	}
}

// A phone's battery crossing below the threshold alerts once per crossing (hysteresis 5 %).
func TestRuleBattery(t *testing.T) {
	re := newRulesEnv(t)
	re.putRules(t, alertRule("Low", config.RuleTrigger{Type: "battery_below", Percent: 20}))
	report := func(level int) {
		t.Helper()
		b, _ := json.Marshal(model.Report{ID: "android-1", Name: "Pixel", Kind: "phone", Battery: &model.Battery{Level: level}})
		if w := re.asPhone(t, "android-1", "POST", "/api/report", string(b)); w.Code != 200 {
			t.Fatalf("report: %d %s", w.Code, w.Body)
		}
		re.srv.checkRules()
		re.srv.bg.Wait()
	}
	for _, l := range []int{30, 19, 18, 22, 19, 26, 15} {
		report(l)
	}
	runs := re.runs(t)
	if len(runs) != 2 || !strings.Contains(runs[0].Trigger, "is at 15 %") || !strings.Contains(runs[1].Trigger, "is at 19 %") {
		t.Fatalf("runs %+v", runs)
	}
	if len(re.cards) != 1 || re.cards[0].Icon != "battery_low" || !strings.HasSuffix(re.cards[0].Text, " 15") {
		t.Fatalf("card %+v", re.cards)
	}
}
