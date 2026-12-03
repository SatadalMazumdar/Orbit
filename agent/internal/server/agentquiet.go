// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"orbit/internal/config"
	"orbit/internal/platform"
)

// When agents stay quiet (docs/NOTES.md 6): the user's quiet hours, a pause, gaming mode, and muted agents. A hushed message is
// kept in the Agent inbox and shown nowhere: no toast, no island card, no full page, nothing on other devices.
// When the quiet time ends, one card says how many are waiting.

// agentInbox is the "message" a toast or card opens to show the inbox: the dashboard opens the inbox for an id it
// doesn't know (web/ui App.svelte).
const agentInbox = "inbox"

// agentHush: is an agent kept quiet right now? Muted (by the name it shows or the connection's, "Orbit MCP") has no end, so
// until is zero; otherwise it is the agents' quiet time and until is when that ends. why says it in a few words
// for the agent. now is this PC's local time (s.opt.Now()): the hours are wall-clock times.
func (s *Server) agentHush(agentName, extName string, now time.Time) (hushed bool, why string, until time.Time) {
	p := s.cfg.Get().Agents
	for _, n := range []string{agentName, extName} {
		if p.IsMuted(n) {
			return true, n + " is muted in Orbit", time.Time{}
		}
	}
	if p.Gaming.On(now) {
		return true, "Gaming mode until " + untilText(*p.Gaming.Until, now), *p.Gaming.Until
	}
	if p.Gaming.Auto && s.opt.GameRunning != nil && s.opt.GameRunning() {
		return true, "The user is playing a game (gaming mode)", now.Add(gameRecheck) // looked at again then
	}
	if !p.Quiet.Active(now) {
		return false, "", time.Time{}
	}
	until = p.Quiet.Ends(now)
	what := "Quiet hours"
	if p.Quiet.Paused(now) && until.Equal(*p.Quiet.Until) {
		what = "Agents are paused"
	}
	return true, what + " until " + untilText(until, now), until
}

// gameRecheck: how often a quiet time from a running game is looked at again.
const gameRecheck = time.Minute

// gamingNow: gaming mode is on right now (by hand, or a full-screen game while the auto switch is on).
func (s *Server) gamingNow(p config.AgentPrefs, now time.Time) bool {
	return p.Gaming.On(now) || p.Gaming.Auto && s.opt.GameRunning != nil && s.opt.GameRunning()
}

// untilText is until as the user reads a clock: "07:00", with the weekday when it is more than a day away.
func untilText(until, now time.Time) string {
	until = until.In(now.Location())
	if until.Sub(now) < 24*time.Hour {
		return until.Format("15:04")
	}
	return until.Format("Mon 15:04")
}

// okQuiet answers an agent's notify or island call: {"ok":true}, with "quiet" when nothing was shown and
// "until" when that quiet time has an end.
func okQuiet(w http.ResponseWriter, hushed bool, until time.Time) {
	out := map[string]any{"ok": true}
	if hushed {
		out["quiet"] = true
		if !until.IsZero() {
			out["until"] = until.UTC()
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// agentKeptQuiet remembers a message hushed by the quiet time and arms the one timer for its end.
func (s *Server) agentKeptQuiet(id string, until time.Time) {
	a := &s.amsg
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.hushed) < agentMaxKept {
		a.hushed = append(a.hushed, id)
	}
	if a.quietStop == nil {
		a.quietStop = s.opt.After(until.Sub(s.opt.Now()), s.agentQuietEnd)
	}
}

// agentQuietEnd runs when the quiet time may be over: its timer fired, or the settings changed. Still quiet: it
// waits for the new end. Over: one card and one toast for the hushed messages nobody read yet.
func (s *Server) agentQuietEnd() {
	now := s.opt.Now()
	cfg := s.cfg.Get()
	a := &s.amsg
	a.mu.Lock()
	if a.quietStop != nil {
		a.quietStop()
		a.quietStop = nil
	}
	if len(a.hushed) == 0 {
		a.mu.Unlock()
		return
	}
	if hushed, _, until := s.agentHush("", "", now); hushed && !until.IsZero() { // still quiet: wait for its end
		a.quietStop = s.opt.After(until.Sub(now), s.agentQuietEnd)
		a.mu.Unlock()
		return
	}
	s.agentLocked()
	n := 0
	var names []string
	for _, id := range a.hushed {
		m := s.agentFind(id)
		if m == nil || m.Read {
			continue
		}
		if cfg.Agents.IsMuted(m.Agent) || cfg.Agents.IsMuted(s.agentExtName(m.Ext)) { // muted since: never counted
			continue
		}
		n++
		if !slices.Contains(names, m.Agent) {
			names = append(names, m.Agent)
		}
	}
	a.hushed = nil
	a.mu.Unlock()
	if n == 0 {
		return
	}
	title := fmt.Sprintf("%d messages from agents while quiet", n)
	if n == 1 {
		title = "1 message from an agent while quiet"
	}
	if len(names) > 3 {
		names = append(names[:3], "…")
	}
	text := strings.Join(names, ", ")
	if on, _ := s.focusOn(); !on {
		s.notify(platform.Note{Title: title, Text: text, Args: platform.ToastPrefix + "agent:" + agentInbox})
	}
	s.ShowCard(platform.IslandCard{ID: "agent:quiet", Kind: "info", Icon: "sparkles", Title: title, Text: text,
		Until:   time.Now().Add(30 * time.Second), // the island's clock
		Buttons: []platform.IslandButton{{ID: "open", Label: "Open", Primary: true}}},
		func(b string) {
			if b == "open" {
				s.agentOpen(agentInbox)
			}
		})
	logf("agents: quiet time over, %d unread", n)
}

// agentKnown lists the agents that messaged the user, most recent first: the names Settings offers to mute.
func (s *Server) agentKnown() []string {
	const max = 20
	names := []string{}
	s.amsg.mu.Lock()
	defer s.amsg.mu.Unlock()
	list := s.agentLocked().list
	for i := len(list) - 1; i >= 0 && len(names) < max; i-- {
		n := list[i].Agent
		if n != "" && !slices.ContainsFunc(names, func(k string) bool { return strings.EqualFold(k, n) }) {
			names = append(names, n)
		}
	}
	return names
}

// agentSettings is GET /api/agent/settings: the call rules, the quiet time, the muted agents and what is quiet now.
func (s *Server) agentSettings(c config.Config) map[string]any {
	now := s.opt.Now()
	p := c.Agents
	q := p.Quiet.Normal(now)
	q.From, q.To = cmp.Or(q.From, config.QuietFrom), cmp.Or(q.To, config.QuietTo) // the times the switch would use
	gaming := map[string]any{"auto": p.Gaming.Auto, "on": p.Gaming.On(now)}
	if p.Gaming.On(now) {
		gaming["until"] = p.Gaming.Until.UTC()
	}
	out := map[string]any{"calls": !c.AgentCalls.Off, "priority": !c.AgentCalls.PriorityOff, "bypass": c.AgentCalls.Bypass,
		"questions": questionsMode(c), "quiet": q, "muted": append([]string{}, p.Muted...),
		"fullPage": p.FullPage, "quietPriority": !p.QuietPriorityOff, "gaming": gaming, "gamingNow": s.gamingNow(p, now),
		"quietNow": q.Active(now), "known": s.agentKnown()}
	if q.Active(now) {
		out["quietUntil"] = q.Ends(now).UTC()
	}
	return out
}

// cleanMuted checks a list of muted agent names: trimmed, each once (whatever its case), within the limits. The
// second result is the 400 message ("" = fine).
func cleanMuted(in []string) ([]string, string) {
	var out []string
	for _, n := range in {
		n = strings.ToValidUTF8(strings.TrimSpace(n), "")
		switch {
		case n == "" || slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, n) }):
			continue
		case utf8.RuneCountInString(n) > config.MaxMutedNameLen:
			return nil, fmt.Sprintf("muted: a name has at most %d characters", config.MaxMutedNameLen)
		}
		out = append(out, n)
	}
	if len(out) > config.MaxMutedAgents {
		return nil, fmt.Sprintf("muted: at most %d agents", config.MaxMutedAgents)
	}
	return out, ""
}
