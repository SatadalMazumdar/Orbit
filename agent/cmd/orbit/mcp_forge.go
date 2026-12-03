// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Orbit and Forge are separate apps (docs/PROTOCOL.md 40). When Forge (the user's developer tool, with its own MCP
// server and `ask` tool) is installed on this computer, it asks the user the agents' questions: `Orbit mcp` then
// lists no `ask`, refuses a question through `ask` or `reach_me` with a pointer to Forge's `ask`, and keeps
// everything else (notify, island, alert, report, notes, presence, call_me and get_answer). The user's setting
// "Questions from AI agents" (AgentPrefs.Questions: "auto" or "orbit", GET /api/x/v1/agent/config) can keep them in
// Orbit.

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var errForgeAsks = errors.New("Forge is installed: ask the user with Forge's `ask` tool. Use Orbit's call_me only when " +
	"Forge's ask says you may escalate, or for an emergency.")

// forgeRecheck: how long one answer to "does Forge ask?" is kept.
const forgeRecheck = 30 * time.Second

// forgeCheck is the last answer to "does Forge ask the questions?".
type forgeCheck struct {
	at   time.Time
	asks bool
}

// forgePaths are where an installed Forge leaves something: its install folder or its data folder.
func forgePaths(goos, home, localAppData, appData string) []string {
	var out []string
	switch goos {
	case "windows":
		if localAppData != "" {
			out = append(out, filepath.Join(localAppData, "Programs", "Forge"))
		}
		if appData != "" {
			out = append(out, filepath.Join(appData, "Forge"))
		}
	case "darwin":
		out = append(out, "/Applications/Forge.app")
		if home != "" {
			out = append(out, filepath.Join(home, "Applications", "Forge.app"), filepath.Join(home, "Library", "Application Support", "Forge"))
		}
	default:
		if home != "" {
			out = append(out, filepath.Join(home, ".local", "share", "forge", "bin", "forge"))
		}
	}
	return out
}

// forgeInstalled reports whether Forge is installed on this computer (a variable for tests).
var forgeInstalled = func() bool {
	home, _ := os.UserHomeDir()
	for _, p := range forgePaths(runtime.GOOS, home, os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA")) {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("forge"); err == nil {
			return true
		}
	}
	return false
}

// forgeAsks: Forge asks the user the agents' questions (installed, and the user didn't choose "always Orbit").
func (o *mcpOrbit) forgeAsks() bool {
	o.mu.Lock()
	c := o.forge
	o.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < forgeRecheck {
		return c.asks
	}
	asks := forgeInstalled() && o.questionsMode() != "orbit"
	o.mu.Lock()
	o.forge = forgeCheck{at: time.Now(), asks: asks}
	o.mu.Unlock()
	return asks
}

// questionsMode is the user's "Questions from AI agents": "auto" (also when Orbit can't tell) or "orbit".
func (o *mcpOrbit) questionsMode() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	st, b, err := o.do(ctx, http.MethodGet, "/api/x/v1/agent/config", "", nil)
	var v struct {
		Questions string `json:"questions"`
	}
	if err != nil || st != http.StatusOK || json.Unmarshal(b, &v) != nil {
		return "auto"
	}
	return v.Questions
}

// forgeQuestion: this call asks the user a question, which Forge handles when it is installed.
func forgeQuestion(tool string, args json.RawMessage) bool {
	switch tool {
	case "ask":
		return true
	case "reach_me":
		var a struct {
			Question string `json:"question"`
		}
		return json.Unmarshal(args, &a) == nil && strings.TrimSpace(a.Question) != ""
	}
	return false
}

// forgeDescriptions are the tool descriptions while Forge asks the questions.
var forgeDescriptions = map[string]string{
	"reach_me": "Tell the user something the right way, through Orbit: if they're at this computer, an island card and a " +
		"notification here (and on their devices); if they're away from the PC, their phone rings (a priority call) with " +
		"the message. Use it to tell them a substantial task finished or failed. Questions, decisions and approvals go " +
		"through Forge's `ask` tool, not here (Forge is installed). In the user's quiet hours, during a pause, in gaming " +
		"mode or when they muted you, Orbit only keeps the message and the answer says so: don't try another tool to get through.",
	"call_me": "Call the user: their phones show a full-screen incoming call with your question and ring as a priority call " +
		"(through Silent / Do Not Disturb / Focus), and this computer shows an urgent island card; they answer it there. " +
		"Forge is installed, so ask questions with Forge's `ask`: use call_me only when Forge's ask says you may escalate, " +
		"or for an emergency (production down, data loss or a security incident in progress, money at risk). Orbit limits " +
		"calls (one per question; a few an hour) and refuses calls that break its rules, saying why; don't retry earlier, " +
		"wait with get_answer. Waits for the answer.",
	"get_answer": "Check (and wait up to 4 minutes) for the answer to a question asked earlier with call_me.",
}

// mcpToolsFor is tools/list: everything, or, while Forge asks the questions, everything but ask, with descriptions
// that send questions to Forge.
func mcpToolsFor(forge bool) []map[string]any {
	if !forge {
		return mcpTools
	}
	out := make([]map[string]any, 0, len(mcpTools))
	for _, t := range mcpTools {
		name, _ := t["name"].(string)
		if name == "ask" {
			continue
		}
		if d, ok := forgeDescriptions[name]; ok {
			t = maps.Clone(t)
			t["description"] = d
			if name == "reach_me" {
				t["inputSchema"] = schema(map[string]any{
					"message": str("What happened, one or two short sentences. When the user is away it becomes the call's title, so lead with the point."),
					"reason":  str("Why it needs the user now, one line under 100 characters (shown on the call screen when they're away)."),
					"title":   str("Optional heading; defaults to the agent's name."),
				}, "message")
			}
		}
		out = append(out, t)
	}
	return out
}
