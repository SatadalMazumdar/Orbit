// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// Smart triggers (PROTOCOL 26): each PC runs its own config "rules". A trigger (a phone leaving or coming home,
// the user sitting down at this PC, a battery crossing a level, an accessory connecting, a time of day) runs the
// rule's actions once per occurrence when its conditions hold. The last 20 runs are kept in memory.

const (
	maxRuleConds   = 8
	maxRuleActions = 20
	maxRuleLog     = 20
	maxAlertText   = 200
	rulesEvery     = 5 * time.Second  // idle, battery and time checks
	ruleEventAge   = 10 * time.Minute // a phone's home / accessory event older than this only updates state
	ruleKeysFor    = 72 * time.Hour   // occurrence keys are remembered this long
	ruleClaimFor   = 12 * time.Hour   // notifications_here lasts this long without a newer claim
	batteryHyst    = 5                // % a battery must move back past its threshold before the next crossing
	ruleMinGap     = time.Minute      // a phone's home / accessory events run one rule at most this often per phone
	maxRuleKeys    = 2048             // occurrence keys remembered at once (the oldest is dropped first)
	maxAccStates   = 256              // accessory states (phone + accessory) remembered at once
	defaultIdleMin = 5
	ruleRunTimeout = time.Minute
	idleSlack      = 2 * time.Second // GetLastInputInfo granularity and poll jitter
	claimNotifs    = "notifications"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/rules", s.dev(auth.PermScenes, s.getRules))
		s.mux.Handle("PUT /api/rules", s.localOnly(s.putRules))
		s.mux.Handle("GET /api/rules/log", s.dev(auth.PermScenes, s.getRulesLog))
	})
}

// rulesState is a Server's rule engine state (kept outside the struct, like extras).
type rulesState struct {
	mu        sync.Mutex
	log       []model.RuleRun      // newest first
	done      map[string]time.Time // occurrence keys already run (or used up) → when
	latched   map[string]bool      // battery: rule|device → crossed (true) or armed (false); missing = not seen yet
	idle      time.Duration        // last UserIdle reading
	idleAt    time.Time            // when it was read (zero = never)
	home      map[string]model.HomeStateBody
	acc       map[string]accState  // phone|accessory → last reported state (events fire on a change only)
	lastRun   map[string]time.Time // rule|phone → when a phone's event last started it (ruleMinGap)
	claims    map[string]ruleClaim // claimNotifs → the PC that took it
	nextPrune time.Time
}

type accState struct {
	connected bool
	at        time.Time // when it was reported (for dropping the oldest)
}

type ruleClaim struct {
	PC string
	At time.Time
}

var rulesOf sync.Map // *Server → *rulesState

func (s *Server) rulesSt() *rulesState {
	v, _ := rulesOf.LoadOrStore(s, &rulesState{done: map[string]time.Time{}, latched: map[string]bool{},
		home: map[string]model.HomeStateBody{}, acc: map[string]accState{}, lastRun: map[string]time.Time{},
		claims: map[string]ruleClaim{}})
	return v.(*rulesState)
}

// ---- API -----------------------------------------------------------------------------------------------

type rulesBody struct {
	Rules []config.Rule `json:"rules"`
}

func (s *Server) getRules(w http.ResponseWriter, r *http.Request) {
	list := s.cfg.Get().Rules
	if list == nil {
		list = []config.Rule{}
	}
	writeJSON(w, http.StatusOK, rulesBody{Rules: list})
}

func (s *Server) putRules(w http.ResponseWriter, r *http.Request) {
	var in rulesBody
	if !decode(w, r, &in) {
		return
	}
	cfg, err := s.cfg.Update(func(c *config.Config) error {
		list, err := normalizeRules(in.Rules)
		if err != nil {
			return err
		}
		c.Rules = list
		return nil
	})
	var bad badRule
	switch {
	case errors.As(err, &bad):
		writeErr(w, http.StatusBadRequest, string(bad))
		return
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "couldn't save config: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rulesBody{Rules: cfg.Rules})
}

func (s *Server) getRulesLog(w http.ResponseWriter, r *http.Request) {
	st := s.rulesSt()
	st.mu.Lock()
	runs := slices.Clone(st.log)
	st.mu.Unlock()
	if runs == nil {
		runs = []model.RuleRun{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

// ---- validation ----------------------------------------------------------------------------------------

type badRule string

func (b badRule) Error() string { return string(b) }

// normalizeRules validates a whole list (PUT /api/rules): new ids are generated, fields a type doesn't use are
// dropped and defaults filled in.
func normalizeRules(in []config.Rule) ([]config.Rule, error) {
	if len(in) > config.MaxRules {
		return nil, badRule(fmt.Sprintf("at most %d rules", config.MaxRules))
	}
	out := make([]config.Rule, 0, len(in))
	ids := map[string]bool{}
	for _, r := range in {
		r, err := normalizeRule(r)
		if err != nil {
			return nil, err
		}
		if ids[r.ID] {
			return nil, badRule("two rules have the id " + r.ID)
		}
		ids[r.ID] = true
		out = append(out, r)
	}
	return out, nil
}

func normalizeRule(r config.Rule) (config.Rule, error) {
	r = config.CloneRules([]config.Rule{r})[0]
	r.ID, r.Name = strings.TrimSpace(r.ID), strings.TrimSpace(r.Name)
	if r.ID == "" {
		r.ID = "r:" + config.RandomHex(4)
	}
	switch {
	case len(r.ID) > 64 || strings.ContainsAny(r.ID, " \t\r\n|"):
		return r, badRule("invalid rule id")
	case !validName(r.Name):
		return r, badRule("rule name must be 1–64 characters")
	case len(r.Conditions) > maxRuleConds:
		return r, badRule(fmt.Sprintf("%s: at most %d conditions", r.Name, maxRuleConds))
	case len(r.Actions) == 0:
		return r, badRule(r.Name + ": add at least one action")
	case len(r.Actions) > maxRuleActions:
		return r, badRule(fmt.Sprintf("%s: at most %d actions", r.Name, maxRuleActions))
	}
	bad := func(msg string) (config.Rule, error) { return r, badRule(r.Name + ": " + msg) }
	t := &r.Trigger
	t.Type, t.Device, t.Kind, t.At = strings.TrimSpace(t.Type), strings.TrimSpace(t.Device), strings.TrimSpace(t.Kind), strings.TrimSpace(t.At)
	if len(t.Device) > 128 || len(t.Kind) > 32 {
		return bad("device or kind is too long")
	}
	keepDevice, keepKind := false, false
	switch t.Type {
	case config.TrigLeaveHome, config.TrigArriveHome:
		keepDevice = true
	case config.TrigActiveOn:
		if t.IdleMin == 0 {
			t.IdleMin = defaultIdleMin
		}
		if t.IdleMin < 1 || t.IdleMin > 240 {
			return bad("idle minutes must be between 1 and 240")
		}
	case config.TrigBatteryBelow:
		keepDevice = true
		if t.Percent == 0 {
			t.Percent = 20
		}
		if t.Percent < 5 || t.Percent > 95 {
			return bad("the battery level must be between 5 and 95 %")
		}
	case config.TrigBatteryFull:
		keepDevice = true
		if t.Percent == 0 {
			t.Percent = 100
		}
		if t.Percent < 50 || t.Percent > 100 {
			return bad("the full level must be between 50 and 100 %")
		}
	case config.TrigAccConnect, config.TrigAccDrop:
		keepDevice, keepKind = true, true
	case config.TrigTime:
		if _, ok := parseHHMM(t.At); !ok {
			return bad("the time must be HH:MM")
		}
		if t.WindowMin < 0 || t.WindowMin > 720 {
			return bad("the window must be between 0 and 720 minutes")
		}
		days := []int{}
		for _, d := range t.Days {
			if d < 0 || d > 6 {
				return bad("days are 0 (Sunday) to 6")
			}
			if !slices.Contains(days, d) {
				days = append(days, d)
			}
		}
		slices.Sort(days)
		if len(days) == 7 {
			days = []int{}
		}
		t.Days = days
	default:
		return bad("unknown trigger " + strconv.Quote(t.Type))
	}
	if !keepDevice {
		t.Device = ""
	}
	if !keepKind {
		t.Kind = ""
	}
	if t.Type != config.TrigActiveOn {
		t.IdleMin = 0
	}
	if t.Type != config.TrigBatteryBelow && t.Type != config.TrigBatteryFull {
		t.Percent = 0
	}
	if t.Type != config.TrigTime {
		t.At, t.Days, t.WindowMin = "", nil, 0
	}
	conds := make([]config.RuleCondition, 0, len(r.Conditions))
	for _, c := range r.Conditions {
		c.Type, c.From, c.To = strings.TrimSpace(c.Type), strings.TrimSpace(c.From), strings.TrimSpace(c.To)
		switch c.Type {
		case config.CondPCIdle:
			if c.Min < 1 || c.Min > 1440 {
				return bad("idle minutes must be between 1 and 1440")
			}
			c.From, c.To = "", ""
		case config.CondBetween:
			_, okF := parseHHMM(c.From)
			_, okT := parseHHMM(c.To)
			if !okF || !okT {
				return bad("times must be HH:MM")
			}
			c.Min = 0
		default:
			return bad("unknown condition " + strconv.Quote(c.Type))
		}
		conds = append(conds, c)
	}
	r.Conditions = conds
	acts := make([]config.RuleAction, 0, len(r.Actions))
	for _, a := range r.Actions {
		a.Type, a.DeviceID, a.Action = strings.TrimSpace(a.Type), strings.TrimSpace(a.DeviceID), strings.TrimSpace(a.Action)
		a.SceneID, a.Target, a.Text = strings.TrimSpace(a.SceneID), strings.TrimSpace(a.Target), strings.TrimSpace(a.Text)
		n := config.RuleAction{Type: a.Type}
		switch a.Type {
		case config.ActDevice:
			switch {
			case a.DeviceID == "" || len(a.DeviceID) > 128:
				return bad("every device action needs a device")
			case !knownAction(a.Action):
				return bad("unknown action " + strconv.Quote(a.Action))
			case a.DelaySec < 0 || a.DelaySec > 3600:
				return bad("delaySec must be between 0 and 3600")
			case a.Action == model.ActVolumeSet && (a.Value == nil || *a.Value < 0 || *a.Value > 100):
				return bad("volume must be between 0 and 100")
			}
			n.DeviceID, n.Action = a.DeviceID, a.Action
			if model.Delayable[a.Action] {
				n.DelaySec = a.DelaySec
			}
			if a.Action == model.ActVolumeSet {
				n.Value = a.Value
			}
		case config.ActScene:
			if a.SceneID == "" || len(a.SceneID) > 64 {
				return bad("pick a scene")
			}
			n.SceneID = a.SceneID
		case config.ActIslandAlert:
			a.Text = platform.CleanDisplay(a.Text, 4*maxAlertText)
			if a.Text == "" || utf8.RuneCountInString(a.Text) > maxAlertText {
				return bad(fmt.Sprintf("the alert text must be 1–%d characters", maxAlertText))
			}
			n.Text = a.Text
		case config.ActPauseMedia:
			switch a.Target {
			case "":
				a.Target = config.PauseThis
			case config.PauseThis, config.PauseAll:
			default:
				return bad(`pause_media target must be "this" or "all"`)
			}
			n.Target = a.Target
		case config.ActNotifsHere:
		case config.ActLeftBehind:
			if a.On == nil {
				return bad("left_behind_alerts needs on: true or false")
			}
			if len(a.DeviceID) > 128 {
				return bad("device id is too long")
			}
			n.On, n.DeviceID = a.On, a.DeviceID
		default:
			return bad("unknown action type " + strconv.Quote(a.Type))
		}
		acts = append(acts, n)
	}
	r.Actions = acts
	return r, nil
}

// parseHHMM: "07:05" → minutes after midnight.
func parseHHMM(v string) (int, bool) {
	h, m, ok := strings.Cut(v, ":")
	if !ok || len(h) != 2 || len(m) != 2 {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}

// activeRules: the enabled rules of the config that are valid (a hand-edited file may hold anything).
func (s *Server) activeRules() []config.Rule {
	var out []config.Rule
	seen := map[string]bool{}
	for i, r := range s.cfg.Get().Rules {
		if i == config.MaxRules {
			break
		}
		if !r.Enabled {
			continue
		}
		n, err := normalizeRule(r)
		if err != nil || r.ID == "" || seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		out = append(out, n)
	}
	return out
}

// ---- pure trigger logic --------------------------------------------------------------------------------

// timeWindow: the start of the time trigger's window that now falls in. The window is WindowMin long (at least
// the minute itself) and may run past midnight; its start must be on one of Days.
func timeWindow(t config.RuleTrigger, now time.Time) (time.Time, bool) {
	at, ok := parseHHMM(t.At)
	if !ok {
		return time.Time{}, false
	}
	win := time.Duration(max(t.WindowMin, 1)) * time.Minute
	y, mo, d := now.Date()
	for _, back := range []int{0, 1} {
		start := time.Date(y, mo, d-back, at/60, at%60, 0, 0, now.Location())
		if !now.Before(start) && now.Before(start.Add(win)) && (len(t.Days) == 0 || slices.Contains(t.Days, int(start.Weekday()))) {
			return start, true
		}
	}
	return time.Time{}, false
}

// between: now's local time of day is in [from, to); from > to crosses midnight, from == to is all day.
func between(from, to string, now time.Time) bool {
	f, ok1 := parseHHMM(from)
	t, ok2 := parseHHMM(to)
	if !ok1 || !ok2 {
		return false
	}
	n := now.Hour()*60 + now.Minute()
	switch {
	case f == t:
		return true
	case f < t:
		return n >= f && n < t
	}
	return n >= f || n < t
}

// batteryStep moves one rule × device battery latch: fire on the crossing, re-arm only once the level is back
// batteryHyst past the threshold. The first reading (seen false) only sets the latch: a battery that is already
// low when the rule or Orbit starts doesn't alert.
func batteryStep(trig string, pct int, b model.Battery, latched, seen bool) (fire, next bool) {
	var cond, rearm bool
	if trig == config.TrigBatteryFull {
		cond, rearm = b.Level >= pct && (b.Plugged || b.Charging), b.Level <= pct-batteryHyst
	} else {
		cond, rearm = b.Level < pct && !b.Charging && !b.Plugged, b.Level >= pct+batteryHyst
	}
	switch {
	case !seen:
		return false, cond
	case latched:
		return false, !rearm
	case cond:
		return true, true
	}
	return false, false
}

// idleEnded reads the idle time: when input happened since the last reading it returns how long the idle
// streak before that input was.
func (st *rulesState) idleEnded(cur time.Duration, now time.Time) (time.Duration, bool) {
	prev, prevAt := st.idle, st.idleAt
	st.idle, st.idleAt = cur, now
	if prevAt.IsZero() {
		return 0, false
	}
	streak := prev + now.Sub(prevAt) - cur // idle when the input came
	if cur+idleSlack >= prev+now.Sub(prevAt) {
		return 0, false
	}
	return streak, true
}

// ---- events --------------------------------------------------------------------------------------------

// ruleEvent is one trigger occurrence.
type ruleEvent struct {
	typ    string // config.Trig*
	device string // phone, device or accessory id ("acc:…" for accessories)
	kind   string // accessory kind
	name   string // device name for the log and {device}
	level  int    // battery %
	key    string // occurrence (with the rule id: run once)
	desc   string // "Pixel 8 left home"
	src    string // the phone that reported it (home / accessory events): rate-limited per rule (ruleMinGap)
}

func (ev ruleEvent) matches(t config.RuleTrigger) bool {
	if t.Type != ev.typ {
		return false
	}
	if t.Device != "" && t.Device != ev.device && "acc:"+t.Device != ev.device {
		return false
	}
	return t.Kind == "" || t.Kind == ev.kind
}

// conditionsHold checks a rule's conditions on this PC now.
func (s *Server) conditionsHold(r config.Rule, now time.Time) bool {
	for _, c := range r.Conditions {
		switch c.Type {
		case config.CondPCIdle:
			if s.opt.UserIdle() < time.Duration(c.Min)*time.Minute {
				return false
			}
		case config.CondBetween:
			if !between(c.From, c.To, now) {
				return false
			}
		}
	}
	return true
}

// fireEvent runs every enabled rule the event triggers whose conditions hold, once per occurrence — and, for a
// phone's event, at most once per ruleMinGap per rule and phone (the phone chooses the occurrence keys).
func (s *Server) fireEvent(ev ruleEvent) {
	now := s.opt.Now()
	for _, r := range s.activeRules() {
		if !ev.matches(r.Trigger) {
			continue
		}
		key, gap := r.ID+"|"+ev.key, r.ID+"|"+ev.src
		st := s.rulesSt()
		st.mu.Lock()
		_, dup := st.done[key]
		if !dup && ev.src != "" {
			if last, ok := st.lastRun[gap]; ok && now.Sub(last) < ruleMinGap {
				dup = true
			} else {
				st.lastRun[gap] = now
			}
		}
		if !dup {
			st.remember(key, now)
		}
		st.mu.Unlock()
		if dup || !s.conditionsHold(r, now) {
			continue
		}
		s.startRule(r, ev)
	}
}

// remember records an occurrence key, dropping the oldest beyond maxRuleKeys (st.mu held).
func (st *rulesState) remember(key string, now time.Time) {
	for len(st.done) >= maxRuleKeys {
		oldest, at := "", now
		for k, t := range st.done {
			if oldest == "" || t.Before(at) {
				oldest, at = k, t
			}
		}
		delete(st.done, oldest)
	}
	st.done[key] = now
}

// accChanged records a phone's accessory state and reports whether it differs from the last one (a first report
// counts as a change); at most maxAccStates are kept, the oldest dropped first (st.mu held).
func (st *rulesState) accChanged(key string, connected bool, now time.Time) bool {
	old, known := st.acc[key]
	for !known && len(st.acc) >= maxAccStates {
		oldest, at := "", now
		for k, a := range st.acc {
			if oldest == "" || a.at.Before(at) {
				oldest, at = k, a.at
			}
		}
		delete(st.acc, oldest)
	}
	st.acc[key] = accState{connected: connected, at: now}
	return !known || old.connected != connected
}

// onRuleMsg handles the rule messages (msg.go handle).
func (s *Server) onRuleMsg(m model.Msg) {
	now := s.opt.Now()
	name := s.senderName(m)
	switch m.Type {
	case model.MsgHomeState:
		var b model.HomeStateBody
		if !s.pairedPhone(m.From) || json.Unmarshal(m.Body, &b) != nil {
			return
		}
		if b.Since.IsZero() || b.Since.After(m.Time) {
			b.Since = m.Time
		}
		st := s.rulesSt()
		st.mu.Lock()
		old, known := st.home[m.From]
		st.home[m.From] = b
		st.mu.Unlock()
		// only a change fires: a new "since" for the same state is the same stay (or away)
		if known && old.Home == b.Home || now.Sub(b.Since) > ruleEventAge {
			return
		}
		if !b.Home {
			s.leftHomeNotice(m.From, name, b.Since)
			s.leaveLeftHome() // leave prep (leave.go)
		}
		ev := ruleEvent{typ: config.TrigLeaveHome, device: m.From, name: name, desc: name + " left home", src: m.From}
		if b.Home {
			ev.typ, ev.desc = config.TrigArriveHome, name+" came home"
		}
		ev.key = fmt.Sprintf("home|%s|%t|%d", m.From, b.Home, b.Since.Unix())
		s.fireEvent(ev)
	case model.MsgAccessoryState:
		var b model.AccessoryStateBody
		if !s.pairedPhone(m.From) || json.Unmarshal(m.Body, &b) != nil || !validID(b.ID) {
			return
		}
		if b.At.IsZero() || b.At.After(m.Time) {
			b.At = m.Time
		}
		id := b.ID
		if !strings.HasPrefix(id, "acc:") {
			id = "acc:" + id
		}
		st := s.rulesSt()
		st.mu.Lock()
		changed := st.accChanged(m.From+"|"+id, b.Connected, now)
		st.mu.Unlock()
		if !changed || now.Sub(b.At) > ruleEventAge { // a repeated state never fires again, whatever "at" says
			return
		}
		acc := platform.CleanDisplay(cmp.Or(b.Name, b.ID), maxDeviceLen)
		ev := ruleEvent{typ: config.TrigAccDrop, device: id, kind: b.Kind, name: acc, desc: acc + " disconnected from " + name,
			src: m.From}
		if b.Connected {
			ev.typ, ev.desc = config.TrigAccConnect, acc+" connected to "+name
		}
		ev.key = fmt.Sprintf("acc|%s|%s|%t|%d", m.From, id, b.Connected, b.At.Unix())
		s.fireEvent(ev)
	case model.MsgRulesHere:
		var b model.RulesHereBody
		if !s.pairedAgent(m.From) || json.Unmarshal(m.Body, &b) != nil || b.What != claimNotifs {
			return
		}
		s.setClaim(b.What, m.From, clampTime(b.At, now))
	}
}

// ---- the watch loop ------------------------------------------------------------------------------------

// watchRules checks the polled triggers (active_on, battery, time) every few seconds.
func (s *Server) watchRules(ctx context.Context) {
	t := time.NewTicker(rulesEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.checkRules()
		}
	}
}

// checkRules is one pass of the polled triggers.
func (s *Server) checkRules() {
	rules := s.activeRules()
	now := s.opt.Now()
	st := s.rulesSt()
	st.mu.Lock()
	if now.After(st.nextPrune) {
		st.nextPrune = now.Add(time.Hour)
		for k, at := range st.done {
			if now.Sub(at) > ruleKeysFor {
				delete(st.done, k)
			}
		}
		for k, at := range st.lastRun {
			if now.Sub(at) > ruleMinGap {
				delete(st.lastRun, k)
			}
		}
		for k := range st.latched {
			id, _, _ := strings.Cut(k, "|")
			if !slices.ContainsFunc(rules, func(r config.Rule) bool { return r.ID == id }) {
				delete(st.latched, k)
			}
		}
	}
	st.mu.Unlock()
	if len(rules) == 0 {
		return
	}
	s.checkActive(rules, now)
	s.checkBattery(rules)
	s.checkTime(rules, now)
}

func (s *Server) checkActive(rules []config.Rule, now time.Time) {
	st := s.rulesSt()
	st.mu.Lock()
	idle := s.opt.UserIdle()
	streak, ok := st.idleEnded(idle, now)
	st.mu.Unlock()
	if !ok {
		return
	}
	at := now.Add(-idle).Unix()
	pc := s.cfg.Name()
	for _, r := range rules {
		if r.Trigger.Type == config.TrigActiveOn && streak >= time.Duration(r.Trigger.IdleMin)*time.Minute {
			s.fireEvent(ruleEvent{typ: config.TrigActiveOn, device: s.cfg.ID(), name: pc,
				key: fmt.Sprintf("active|%d|%d", r.Trigger.IdleMin, at), desc: "You're back at " + pc})
		}
	}
}

func (s *Server) checkBattery(rules []config.Rule) {
	var devs []model.Device
	for _, r := range rules {
		if r.Trigger.Type == config.TrigBatteryBelow || r.Trigger.Type == config.TrigBatteryFull {
			if s.reg != nil {
				devs = s.reg.Snapshot(true)
			}
			break
		}
	}
	if len(devs) == 0 {
		return
	}
	st := s.rulesSt()
	for _, r := range rules {
		t := r.Trigger
		if t.Type != config.TrigBatteryBelow && t.Type != config.TrigBatteryFull {
			continue
		}
		for _, d := range devs {
			on := d.Online || d.Connected != nil && *d.Connected
			if d.Battery == nil || !on || t.Device != "" && t.Device != d.ID || t.Device == "" && d.Hidden {
				continue
			}
			k := r.ID + "|" + d.ID
			st.mu.Lock()
			latched, seen := st.latched[k]
			fire, next := batteryStep(t.Type, t.Percent, *d.Battery, latched, seen)
			st.latched[k] = next
			st.mu.Unlock()
			if !fire {
				continue
			}
			desc := fmt.Sprintf("%s is at %d %%", d.Name, d.Battery.Level)
			if t.Type == config.TrigBatteryFull {
				desc = fmt.Sprintf("%s is charged (%d %%)", d.Name, d.Battery.Level)
			}
			// The latch already makes this once per crossing; the key only names it.
			s.runIfConditions(r, ruleEvent{typ: t.Type, device: d.ID, kind: d.Kind, name: d.Name, level: d.Battery.Level,
				desc: desc})
		}
	}
}

func (s *Server) checkTime(rules []config.Rule, now time.Time) {
	for _, r := range rules {
		if r.Trigger.Type != config.TrigTime {
			continue
		}
		start, ok := timeWindow(r.Trigger, now)
		if !ok {
			continue
		}
		key := r.ID + "|time|" + start.Format("2006-01-02T15:04")
		st := s.rulesSt()
		st.mu.Lock()
		_, dup := st.done[key]
		st.mu.Unlock()
		// Inside the window the conditions are checked again on every pass until they hold once.
		if dup || !s.conditionsHold(r, now) {
			continue
		}
		st.mu.Lock()
		st.done[key] = now
		st.mu.Unlock()
		s.startRule(r, ruleEvent{typ: config.TrigTime, name: s.cfg.Name(), desc: "It's " + r.Trigger.At})
	}
}

func (s *Server) runIfConditions(r config.Rule, ev ruleEvent) {
	if s.conditionsHold(r, s.opt.Now()) {
		s.startRule(r, ev)
	}
}

// ---- running -------------------------------------------------------------------------------------------

// startRule runs a rule's actions in the background and logs the run.
func (s *Server) startRule(r config.Rule, ev ruleEvent) {
	s.goBG(func() {
		ctx, cancel := context.WithTimeout(context.Background(), ruleRunTimeout)
		defer cancel()
		s.RunRule(ctx, r, ev)
	})
}

// RunRule runs the actions in order, continuing after failures; this PC's own power actions go last.
func (s *Server) RunRule(ctx context.Context, r config.Rule, ev ruleEvent) model.RuleRun {
	var thens []func()
	total, done := 0, 0
	var fails []string
	step := func(ok bool, msg string) {
		total++
		if ok {
			done++
		} else if msg != "" {
			fails = append(fails, msg)
		}
	}
	scene := func(sc model.Scene) {
		run, then := s.RunScene(ctx, sc)
		thens = append(thens, then)
		for _, res := range run.Results {
			step(res.OK, res.Message)
		}
	}
	self := s.cfg.ID()
	for _, a := range r.Actions {
		switch a.Type {
		case config.ActDevice:
			steps := s.ruleSteps(a.DeviceID, model.SceneStep{Action: a.Action, DelaySec: a.DelaySec, Value: a.Value})
			if len(steps) == 0 {
				step(false, "no PC online for "+a.Action)
				continue
			}
			scene(model.Scene{Name: r.Name, Steps: steps})
		case config.ActScene:
			sc, ok := s.ownScene(a.SceneID)
			if !ok {
				step(false, "the scene is gone")
				continue
			}
			scene(sc)
		case config.ActPauseMedia:
			id := self
			if a.Target == config.PauseAll {
				id = config.AllPCs
			}
			scene(model.Scene{Name: r.Name, Steps: s.ruleSteps(id, model.SceneStep{Action: model.ActPauseMedia})})
		case config.ActIslandAlert:
			s.ruleAlert(r, ev, a.Text)
			step(true, "")
		case config.ActNotifsHere:
			step(s.claimHere(claimNotifs))
		case config.ActLeftBehind:
			step(s.sendLeftBehind(a.DeviceID, *a.On))
		}
	}
	for _, f := range thens {
		f()
	}
	run := model.RuleRun{Time: s.opt.Now().UTC(), RuleID: r.ID, Name: r.Name, Trigger: ev.desc, OK: done == total}
	switch {
	case total == 0:
		run.Message = "nothing to do"
	case done == total:
		run.Message = "done"
	default:
		run.Message = fmt.Sprintf("%d of %d done", done, total)
		if len(fails) > 0 {
			run.Message += " · " + fails[0]
		}
	}
	logf("rule %q (%s): %s", r.Name, ev.desc, run.Message)
	st := s.rulesSt()
	st.mu.Lock()
	st.log = slices.Insert(st.log, 0, run)
	if len(st.log) > maxRuleLog {
		st.log = st.log[:maxRuleLog]
	}
	st.mu.Unlock()
	return run
}

// ruleSteps expands a device action: "*pc" = every online PC that lists the action, this one last.
func (s *Server) ruleSteps(id string, st model.SceneStep) []model.SceneStep {
	if id != config.AllPCs {
		st.DeviceID = id
		return []model.SceneStep{st}
	}
	var steps, self []model.SceneStep
	if s.reg == nil {
		return nil
	}
	for _, d := range s.reg.Snapshot(false) {
		if !d.Agent || d.ParentID != "" || d.Note == keyMismatch || !d.Online && d.Source != "self" ||
			!slices.Contains(d.Actions, st.Action) {
			continue
		}
		st.DeviceID = d.ID
		if d.Source == "self" {
			self = append(self, st)
		} else {
			steps = append(steps, st)
		}
	}
	return append(steps, self...)
}

// ruleAlert shows an alert card on this PC's island: {device} and {level} are filled from the trigger.
func (s *Server) ruleAlert(r config.Rule, ev ruleEvent, text string) {
	text = strings.NewReplacer("{device}", ev.name, "{level}", strconv.Itoa(ev.level)).Replace(text)
	icon, accent := "bell", "warn"
	switch ev.typ {
	case config.TrigBatteryBelow:
		icon, accent = "battery_low", "bad"
	case config.TrigBatteryFull:
		icon, accent = "battery_full", ""
	}
	s.ShowCard(platform.IslandCard{ID: "rule:" + r.ID, Kind: "alert", Icon: icon, Title: r.Name, Text: text,
		Accent: accent, Sticky: true, Until: time.Now().Add(30 * time.Minute)}, nil)
}

// sendLeftBehind switches the left-behind alerts of one phone ("" = every paired phone).
func (s *Server) sendLeftBehind(phone string, on bool) (bool, string) {
	var to []string
	for _, d := range s.cfg.Get().Devices {
		if !d.Agent() && (phone == "" || d.ID == phone) {
			to = append(to, d.ID)
		}
	}
	if len(to) == 0 {
		return false, "no paired phone"
	}
	if s.opt.Demo {
		return true, ""
	}
	for _, id := range to {
		s.send(s.newMsg(model.MsgLeftBehind, id, model.LeftBehindBody{On: on}))
	}
	return true, ""
}

// ---- notifications here (PROTOCOL 26.4) --------------------------------------------------------

// claimHere makes this PC the one for notifications: its own setting goes on (notify) and every online paired
// PC is told, so the others stop toasting notifications.
func (s *Server) claimHere(what string) (bool, string) {
	now := s.opt.Now().UTC()
	_, err := s.cfg.Update(func(c *config.Config) error {
		c.Notify = true
		return nil
	})
	if err != nil {
		return false, "couldn't save config: " + err.Error()
	}
	self := s.cfg.ID()
	s.setClaim(what, self, now)
	if s.opt.Demo || s.reg == nil {
		return true, ""
	}
	for _, d := range s.reg.Snapshot(true) {
		if d.Source == "agent" && d.Online && s.pairedAgent(d.ID) {
			s.send(s.newMsg(model.MsgRulesHere, d.ID, model.RulesHereBody{What: what, At: now}))
		}
	}
	return true, ""
}

func (s *Server) setClaim(what, pc string, at time.Time) {
	st := s.rulesSt()
	st.mu.Lock()
	defer st.mu.Unlock()
	if c, ok := st.claims[what]; !ok || !at.Before(c.At) {
		st.claims[what] = ruleClaim{PC: pc, At: at}
	}
}

// claimedBy is the PC that took notifications (PROTOCOL 26.4), "" when none did in the last 12 h or
// that PC is offline.
func (s *Server) claimedBy(what string) string {
	st := s.rulesSt()
	st.mu.Lock()
	c := st.claims[what]
	st.mu.Unlock()
	if c.PC == "" || s.opt.Now().Sub(c.At) > ruleClaimFor {
		return ""
	}
	if c.PC != s.cfg.ID() && s.reg != nil {
		if d, ok := s.reg.Device(c.PC); !ok || !d.Online {
			return ""
		}
	}
	return c.PC
}

// notifsElsewhere: another PC took mirrored notifications — this one keeps its feed but doesn't toast.
func (s *Server) notifsElsewhere() bool {
	pc := s.claimedBy(claimNotifs)
	return pc != "" && pc != s.cfg.ID()
}

// ruleMsgForPCs: phone → "*" rule messages are for the PCs only, never queued in other phones' inboxes.
var ruleMsgForPCs = map[string]bool{model.MsgHomeState: true, model.MsgAccessoryState: true, model.MsgRulesHere: true}
