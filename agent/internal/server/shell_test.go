// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"orbit/internal/model"
	"orbit/internal/registry"
)

type fakeShell struct {
	on       bool
	opened   []string
	err      error
	lOff     bool
	lKey     string
	launches int // SetLauncher calls
}

func (f *fakeShell) State() ShellState {
	return ShellState{Hotkey: "Win+Alt+O", HotkeyOn: f.on, Launcher: LauncherState{On: !f.lOff, Key: f.lKey}}
}
func (f *fakeShell) SetHotkey(on bool) ShellState {
	f.on = on
	return f.State()
}
func (f *fakeShell) SetLauncher(on *bool, key *string) ShellState {
	f.launches++
	if on != nil {
		f.lOff = !*on
	}
	if key != nil {
		f.lKey = *key
	}
	return f.State()
}
func (f *fakeShell) OpenSettings(page string) error {
	f.opened = append(f.opened, page)
	return f.err
}

func TestShellEndpoints(t *testing.T) {
	e := newEnv(t, nil)
	if w := e.req("GET", "/api/app/shell", local, testKey, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"supported":false`) {
		t.Fatalf("no shell: %d %s", w.Code, w.Body)
	}
	if w := e.req("PUT", "/api/app/shell", local, testKey, `{"hotkeyOn":false}`); w.Code != 501 {
		t.Fatalf("no shell put: %d", w.Code)
	}

	sh := &fakeShell{on: true}
	e = newEnv(t, func(o *Options, _ *registry.Options) { o.Shell = sh })
	for _, m := range []string{"GET", "PUT", "POST"} {
		path := "/api/app/shell"
		if m == "POST" {
			path += "/open"
		}
		if w := e.req(m, path, tsPeer, testKey, `{}`); w.Code != 403 {
			t.Fatalf("%s %s from the tailnet: %d", m, path, w.Code)
		}
	}
	if w := e.req("GET", "/api/app/shell", local, testKey, ""); !strings.Contains(w.Body.String(), `"supported":true,"hotkey":"Win+Alt+O","hotkeyOn":true`) {
		t.Fatalf("get: %s", w.Body)
	}
	if w := e.req("PUT", "/api/app/shell", local, testKey, `{}`); w.Code != 400 {
		t.Fatalf("put without any field: %d", w.Code)
	}
	if w := e.req("PUT", "/api/app/shell", local, testKey, `{"hotkeyOn":false}`); w.Code != 200 || sh.on || !strings.Contains(w.Body.String(), `"hotkeyOn":false`) {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	for _, page := range []string{"ms-settings:privacy", "../x", ""} {
		if w := e.req("POST", "/api/app/shell/open", local, testKey, `{"page":"`+page+`"}`); w.Code != 400 {
			t.Fatalf("page %q: %d", page, w.Code)
		}
	}
	if w := e.req("POST", "/api/app/shell/open", local, testKey, `{"page":"taskbar"}`); w.Code != 200 || len(sh.opened) != 1 || sh.opened[0] != "taskbar" {
		t.Fatalf("open: %d %v", w.Code, sh.opened)
	}
	sh.err = errors.New("no")
	if w := e.req("POST", "/api/app/shell/open", local, testKey, `{"page":"start"}`); w.Code != 500 {
		t.Fatalf("open failing: %d", w.Code)
	}
}

func TestShowIntents(t *testing.T) {
	shown := 0
	e := newEnv(t, func(o *Options, _ *registry.Options) { o.OnShow = func() { shown++ } })
	intent := func() string {
		w := e.req("POST", "/api/app/intent", local, testKey, "{}")
		return w.Body.String()
	}
	for _, c := range []struct{ in, want string }{
		{IntentScreen, `"open":"screen"`},
		{IntentNotifs, `"open":"notifs"`},
		{DeviceIntent("peer1"), `"open":"device:peer1"`},
		{DeviceIntent("bad id<>"), `"open":""`},
		{"settings", `"open":""`},
		{IntentPalette, `"open":"palette"`},
		{SheetIntent("timer", ""), `"open":"sheet:timer"`},
		{SheetIntent("device", "bt:aa"), `"open":"sheet:device:bt:aa"`},
		{"sheet:Timer", `"open":""`},
		{"", `"open":""`},
	} {
		e.srv.Show(c.in)
		if got := intent(); !strings.Contains(got, c.want) {
			t.Fatalf("Show(%q): %s", c.in, got)
		}
	}
	if shown != 10 {
		t.Fatalf("shown %d", shown)
	}
	for id, ok := range map[string]bool{"peer1": true, "bt:aabbccddeeff": true, "m:1": true, "": false,
		"a b": false, "--x\"": false, strings.Repeat("a", 65): false} {
		if ValidDeviceArg(id) != ok {
			t.Fatalf("ValidDeviceArg(%q) = %v", id, !ok)
		}
	}
}

func TestJumpDevicesAndLockAll(t *testing.T) {
	defer func(g string) { goos = g }(goos)
	goos = "windows"
	e := newEnv(t, nil)
	e.phone(t, "android-1", model.Accessory{ID: "wear:w1", Name: "Watch", Kind: "watch", Connected: true})
	var ids []string
	for _, d := range e.srv.JumpDevices() {
		ids = append(ids, d.ID)
	}
	if !slices.Equal(ids, []string{"android-1"}) { // not this PC, its watch, manual devices or Tailscale peers
		t.Fatalf("jump devices %v", ids)
	}
	if !e.srv.HasDevice("self1") || e.srv.HasDevice("nope") {
		t.Fatal("HasDevice")
	}
	run, then := e.srv.LockAllPCs(context.Background())
	then()
	e.clock.fire()
	// The peer agent is offline in tests: only this PC is locked.
	if len(run.Results) != 1 || run.Results[0].DeviceID != "self1" || run.Results[0].Action != model.ActLock || !run.OK {
		t.Fatalf("lock all: %+v", run)
	}
	if got := e.exec.got(); len(got) != 1 || got[0] != "lock/0" {
		t.Fatalf("exec %v", got)
	}
}
