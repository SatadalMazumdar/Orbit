// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestForgePaths(t *testing.T) {
	win := forgePaths("windows", `C:\Users\a`, `C:\Users\a\AppData\Local`, `C:\Users\a\AppData\Roaming`)
	if len(win) != 2 || !strings.HasSuffix(win[0], filepath.Join("Programs", "Forge")) || !strings.HasSuffix(win[1], filepath.Join("Roaming", "Forge")) {
		t.Errorf("windows: %v", win)
	}
	if mac := forgePaths("darwin", "/Users/a", "", ""); !slices.Contains(mac, "/Applications/Forge.app") ||
		!slices.Contains(mac, filepath.Join("/Users/a", "Library", "Application Support", "Forge")) {
		t.Errorf("macOS: %v", mac)
	}
	if lin := forgePaths("linux", "/home/a", "", ""); len(lin) != 1 || lin[0] != filepath.Join("/home/a", ".local", "share", "forge", "bin", "forge") {
		t.Errorf("linux: %v", lin)
	}
}

func listNames(t *testing.T, m map[string]any) (names []string, descs map[string]string) {
	t.Helper()
	descs = map[string]string{}
	for _, tool := range m["result"].(map[string]any)["tools"].([]any) {
		tm := tool.(map[string]any)
		names = append(names, tm["name"].(string))
		descs[tm["name"].(string)] = tm["description"].(string)
	}
	return names, descs
}

// With Forge installed, questions go through Forge's ask: no ask in tools/list, and ask or reach_me with a question
// answer with a pointer to Forge. Everything else works as before. "Questions from AI agents: always Orbit" brings
// ask back.
func TestMCPForgeAsksQuestions(t *testing.T) {
	forgeInstalled = func() bool { return true }
	t.Cleanup(func() { forgeInstalled = func() bool { return false } })
	f, o := newFakeOrbit(t)
	f.tokens["orbx_ok"] = true
	f.answer2 = "Ship it"
	saveToken(t, o, "orbx_ok")
	no := false
	f.atPC = &no
	got := session(t, o, initLine,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		callLine(2, "ask", `{"question":"Deploy?"}`),
		callLine(3, "reach_me", `{"question":"Deploy?","options":["Yes","No"]}`),
		callLine(4, "reach_me", `{"message":"Build finished"}`),
		callLine(5, "notify", `{"message":"done"}`),
		callLine(6, "call_me", `{"question":"Prod is down: roll back?","reason":"Forge said escalate"}`),
		callLine(7, "get_answer", `{"id":"m1"}`),
	)
	if ins := got["0"]["result"].(map[string]any)["instructions"].(string); !strings.Contains(ins, "Forge's `ask`") || strings.Contains(ins, "ask a question when") {
		t.Errorf("instructions: %q", ins)
	}
	names, descs := listNames(t, got["1"])
	if slices.Contains(names, "ask") || !slices.Contains(names, "call_me") || !slices.Contains(names, "get_answer") || !slices.Contains(names, "reach_me") {
		t.Errorf("tools: %v", names)
	}
	if !strings.Contains(descs["call_me"], "Forge's ask says you may escalate") || !strings.Contains(descs["reach_me"], "Forge's `ask`") {
		t.Errorf("descriptions: %v", descs)
	}
	want := "Forge is installed: ask the user with Forge's `ask` tool. Use Orbit's call_me only when Forge's ask says you may escalate, or for an emergency."
	for _, id := range []string{"2", "3"} {
		if text, isErr := toolText(t, got[id]); !isErr || text != want {
			t.Errorf("%s: %q %v", id, text, isErr)
		}
	}
	if text, isErr := toolText(t, got["4"]); isErr || !strings.Contains(text, "called their phone") {
		t.Errorf("reach_me message: %q", text)
	}
	if text, isErr := toolText(t, got["5"]); isErr {
		t.Errorf("notify: %q", text)
	}
	if text, isErr := toolText(t, got["6"]); isErr || !strings.Contains(text, "Priority call") || !strings.Contains(text, "Ship it") {
		t.Errorf("call_me: %q", text)
	}
	if text, isErr := toolText(t, got["7"]); isErr || !strings.Contains(text, "Ship it") {
		t.Errorf("get_answer: %q", text)
	}
	f.mu.Lock()
	for _, m := range f.agentMsgs {
		if m["title"] == "Deploy?" {
			t.Errorf("a question reached Orbit: %v", m)
		}
	}
	f.questions = "orbit"
	f.mu.Unlock()
	o.forge = forgeCheck{} // the 30 s cache
	got = session(t, o, initLine, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, callLine(2, "ask", `{"question":"Deploy?"}`))
	if names, _ := listNames(t, got["1"]); !slices.Contains(names, "ask") {
		t.Errorf("always Orbit: tools %v", names)
	}
	if text, isErr := toolText(t, got["2"]); isErr || !strings.Contains(text, "Ship it") {
		t.Errorf("always Orbit: ask %q", text)
	}
}
