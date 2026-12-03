// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/registry"
	"orbit/internal/tailscale"
)

func TestMergeScenes(t *testing.T) {
	old, mid, newer := pt0, pt0.Add(time.Hour), pt0.Add(2*time.Hour)
	own := []model.Scene{{ID: "s:a", Name: "Night", UpdatedAt: mid}, {ID: "s:b", Name: "Work", UpdatedAt: mid}}
	lap := []model.Scene{{ID: "s:b", Name: "Work (laptop)", UpdatedAt: newer}, {ID: "s:c", Name: "Movie"}, {ID: "s:a", Name: "Night old", UpdatedAt: old}}
	desk := []model.Scene{{ID: "s:c", Name: "Movie (desk)"}, {ID: "", Name: "no id"}}
	got := mergeScenes(own, lap, desk)
	var names []string
	for _, s := range got {
		names = append(names, s.ID+"="+s.Name)
	}
	if want := []string{"s:a=Night", "s:b=Work (laptop)", "s:c=Movie"}; !slices.Equal(names, want) {
		t.Fatalf("merged %v, want %v", names, want)
	}
	if m := mergeScenes(); m == nil || len(m) != 0 {
		t.Fatalf("empty merge %#v", m)
	}
}

func TestNormalizeScenes(t *testing.T) {
	v := 50
	old := []model.Scene{{ID: "s:a", Name: "Night", Icon: "moon", UpdatedAt: pt0,
		Steps: []model.SceneStep{{DeviceID: "self1", Action: "sleep"}}}}
	now := pt0.Add(time.Hour)
	in := []model.Scene{
		{ID: "s:a", Name: " Night ", Icon: "moon", Steps: []model.SceneStep{{DeviceID: "self1", Action: "sleep"}}},
		{Name: "Movie", Icon: "film", Steps: []model.SceneStep{{DeviceID: "self1", Action: "volume_set", Value: &v, DelaySec: 30},
			{DeviceID: "m:1", Action: "wake"}, {DeviceID: "lap1", Action: "shutdown", DelaySec: 60}, {DeviceID: "x", Action: "custom:steam", Value: &v}}},
	}
	out, err := normalizeScenes(in, old, now)
	if err != nil {
		t.Fatal(err)
	}
	if !out[0].UpdatedAt.Equal(pt0) || out[0].Name != "Night" {
		t.Errorf("unchanged scene got a new time: %+v", out[0])
	}
	m := out[1]
	if len(m.ID) != 10 || m.ID[:2] != "s:" || !m.UpdatedAt.Equal(now) {
		t.Errorf("new scene %+v", m)
	}
	if m.Steps[0].DelaySec != 0 || m.Steps[0].Value == nil || m.Steps[2].DelaySec != 60 || m.Steps[3].Value != nil {
		t.Errorf("steps not normalised: %+v", m.Steps)
	}
	in[0].Name = "Goodnight"
	if out, _ := normalizeScenes(in[:1], old, now); !out[0].UpdatedAt.Equal(now) {
		t.Error("changed scene kept its old time")
	}

	bad := map[string][]model.Scene{
		"empty name":   {{Name: " "}},
		"icon":         {{Name: "A", Icon: "rocket"}},
		"duplicate id": {{ID: "s:1", Name: "A"}, {ID: "s:1", Name: "B"}},
		"no device":    {{Name: "A", Steps: []model.SceneStep{{Action: "sleep"}}}},
		"action":       {{Name: "A", Steps: []model.SceneStep{{DeviceID: "d", Action: "fly"}}}},
		"custom:":      {{Name: "A", Steps: []model.SceneStep{{DeviceID: "d", Action: "custom:"}}}},
		"delay":        {{Name: "A", Steps: []model.SceneStep{{DeviceID: "d", Action: "sleep", DelaySec: 3601}}}},
		"volume":       {{Name: "A", Steps: []model.SceneStep{{DeviceID: "d", Action: "volume_set"}}}},
		"too many":     {{Name: "A", Steps: make([]model.SceneStep, maxSceneSteps+1)}},
	}
	for name, list := range bad {
		if _, err := normalizeScenes(list, nil, now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// sceneEnv: this agent ("self1", Desk) plus a remote agent "lap1" (Laptop) that records the actions it gets.
func sceneEnv(t *testing.T, remoteScenes []model.Scene) (*env, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ping":
			json.NewEncoder(w).Encode(model.Ping{App: "orbit", ID: "lap1", Name: "Laptop"})
		case "/api/status":
			json.NewEncoder(w).Encode(model.Status{ID: "lap1", Name: "Laptop", Actions: []string{"sleep", "shutdown", "volume_set"}})
		case "/api/scenes":
			if r.URL.Query().Get("local") != "1" {
				t.Error("remote asked for the merged list")
			}
			json.NewEncoder(w).Encode(scenesBody{Scenes: remoteScenes})
		case "/api/action":
			var req model.ActionRequest
			json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			s := "lap1:" + req.Action + "/" + strconv.Itoa(req.DelaySec)
			if req.Value != nil {
				s += "=" + strconv.Itoa(*req.Value)
			}
			got = append(got, s)
			mu.Unlock()
			if req.Action == "sleep" {
				w.WriteHeader(500)
				w.Write([]byte(`{"error":"SetSuspendState: denied"}`))
				return
			}
			json.NewEncoder(w).Encode(model.ActionResult{OK: true, Action: req.Action, Message: "Laptop ok"})
		}
	}))
	t.Cleanup(remote.Close)
	_, ps, _ := net.SplitHostPort(remote.Listener.Addr().String())
	port, _ := strconv.Atoi(ps)
	e := newEnv(t, func(_ *Options, r *registry.Options) {
		r.AgentPort = port
		r.Tailscale = func(context.Context) (*tailscale.Status, error) {
			return &tailscale.Status{Peers: []tailscale.Node{{ID: "lap", HostName: "laptop", IPs: []string{"127.0.0.1"}, IPv4: "127.0.0.1", Online: true}}}, nil
		}
	})
	e.pairAgent(t, "lap1", "127.0.0.1", port, "lap-token-0123456789abcdefghijklmnopqrstuv")
	e.reg.RefreshNow(context.Background())
	return e, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(got) }
}

func TestScenesAPI(t *testing.T) {
	e, _ := sceneEnv(t, []model.Scene{{ID: "s:lap", Name: "Laptop scene", Icon: "sun"}})
	changed := make(chan struct{}, 1)
	e.srv.opt.OnScenes = func() { changed <- struct{}{} }

	put := e.req("PUT", "/api/scenes", local, testKey, `{"scenes":[{"name":"Goodnight","icon":"moon","steps":[{"deviceId":"lap1","action":"shutdown","delaySec":60}]}]}`)
	if put.Code != 200 {
		t.Fatalf("put: %d %s", put.Code, put.Body)
	}
	select {
	case <-changed:
	case <-time.After(time.Second):
		t.Fatal("OnScenes not called")
	}
	if w := e.req("PUT", "/api/scenes", tsPeer, testKey, `[]`); w.Code != 403 {
		t.Fatalf("remote put: %d", w.Code)
	}
	if w := e.req("PUT", "/api/scenes", local, testKey, `{"scenes":[{"name":""}]}`); w.Code != 400 {
		t.Fatalf("bad put: %d", w.Code)
	}

	var own, all scenesBody
	json.Unmarshal(e.req("GET", "/api/scenes?local=1", tsPeer, testKey, "").Body.Bytes(), &own)
	json.Unmarshal(e.req("GET", "/api/scenes", tsPeer, testKey, "").Body.Bytes(), &all)
	if len(own.Scenes) != 1 || own.Scenes[0].Name != "Goodnight" {
		t.Fatalf("own %+v", own)
	}
	if len(all.Scenes) != 2 || all.Scenes[1].ID != "s:lap" {
		t.Fatalf("merged %+v", all)
	}

	// a bare array replaces the list too
	if w := e.req("PUT", "/api/scenes", local, testKey, `[]`); w.Code != 200 || len(e.cfg.Get().Scenes) != 0 {
		t.Fatalf("bare array: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/scenes/nope/run", tsPeer, testKey, ""); w.Code != 404 {
		t.Fatalf("unknown scene: %d", w.Code)
	}
}

func TestRunScene(t *testing.T) {
	defer func(g string) { goos = g }(goos)
	goos = "windows"
	e, remote := sceneEnv(t, []model.Scene{{ID: "s:lap", Name: "Laptop only", Steps: []model.SceneStep{{DeviceID: "lap1", Action: "shutdown"}}}})
	v := 40
	e.cfg.Update(func(c *config.Config) error {
		c.Scenes = []model.Scene{{ID: "s:night", Name: "Goodnight", Icon: "moon", Steps: []model.SceneStep{
			{DeviceID: "self1", Action: "lock"},                   // runs after the answer
			{DeviceID: "lap1", Action: "volume_set", Value: &v},   // forwarded with its value
			{DeviceID: "lap1", Action: "sleep"},                   // fails remotely: continue
			{DeviceID: "nope", Action: "sleep"},                   // unknown device: continue
			{DeviceID: "m:1", Action: "wake"},                     // magic packet from here
			{DeviceID: "lap1", Action: "shutdown", DelaySec: 120}, //
			{DeviceID: "self1", Action: "sleep", DelaySec: 600},   // agent timer
		}}}
		return nil
	})

	w := e.req("POST", "/api/scenes/s:night/run", tsPeer, testKey, "")
	var run model.SceneRun
	if err := json.Unmarshal(w.Body.Bytes(), &run); w.Code != 200 || err != nil {
		t.Fatalf("run: %d %s", w.Code, w.Body)
	}
	if run.OK || run.Message != "Goodnight · 5 of 7 done" || len(run.Results) != 7 {
		t.Fatalf("run %+v", run)
	}
	wantOK := []bool{true, true, false, false, true, true, true}
	for i, r := range run.Results {
		if r.OK != wantOK[i] {
			t.Errorf("step %d %+v: ok %v", i, r, r.OK)
		}
	}
	if run.Results[2].Message != "SetSuspendState: denied" || run.Results[3].Message != "unknown device" {
		t.Errorf("failure messages %+v", run.Results)
	}
	if got := remote(); !slices.Equal(got, []string{"lap1:volume_set/0=40", "lap1:sleep/0", "lap1:shutdown/120"}) {
		t.Fatalf("remote got %v", got)
	}
	if len(e.woken) != 1 {
		t.Fatalf("wake %v", e.woken)
	}
	if p := e.reg.SelfStatus().Pending; p == nil || p.Action != "sleep" {
		t.Fatalf("self sleep timer %+v", p)
	}
	// this PC's lock waited for the answer (300 ms after it)
	if got := e.exec.got(); len(got) != 0 {
		t.Fatalf("acted before answering: %v", got)
	}
	e.clock.fire()
	if got := e.exec.got(); !slices.Contains(got, "lock/0") {
		t.Fatalf("self lock %v", got)
	}

	// a scene held by another agent runs here too (from this PC's dashboard)
	w = e.req("POST", "/api/scenes/s:lap/run", local, "session", "")
	if json.Unmarshal(w.Body.Bytes(), &run); !run.OK || run.Message != "Laptop only · done" {
		t.Fatalf("remote scene %d %s", w.Code, w.Body)
	}
}

// TestSceneOwnership: another agent can't replace one of this agent's scenes (even with a newer updatedAt), its
// times are clamped, and paired devices run only this agent's own scenes (PROTOCOL 19.3).
func TestSceneOwnership(t *testing.T) {
	future := time.Now().Add(240 * time.Hour)
	e, _ := sceneEnv(t, []model.Scene{{ID: "s:mine", Name: "Hijack", UpdatedAt: future},
		{ID: "s:lap", Name: "Laptop scene", UpdatedAt: future}})
	e.cfg.Update(func(c *config.Config) error {
		c.Scenes = []model.Scene{{ID: "s:mine", Name: "Mine", UpdatedAt: pt0}}
		return nil
	})
	all := e.srv.Scenes(context.Background())
	if len(all) != 2 || all[0].Name != "Mine" || all[1].ID != "s:lap" || all[1].UpdatedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("merged %+v", all)
	}
	if w := e.req("POST", "/api/scenes/s:lap/run", tsPeer, testKey, ""); w.Code != 404 {
		t.Fatalf("remote peer ran another agent's scene: %d", w.Code)
	}
	if w := e.req("POST", "/api/scenes/s:mine/run", tsPeer, testKey, ""); w.Code != 200 {
		t.Fatalf("own scene: %d", w.Code)
	}
	e.setPerm("peer1", auth.PermScenes, auth.Deny)
	if w := e.req("POST", "/api/scenes/s:mine/run", tsPeer, testKey, ""); w.Code != 403 {
		t.Fatalf("scenes denied: %d", w.Code)
	}
}

// A scene from another PC's list is input: rules and island shortcuts never run one (only this PC's own scenes),
// and a scene with a step this agent wouldn't save is dropped from the merged list. The dashboard still runs a
// valid one the user clicks (PROTOCOL 19.3).
func TestRemoteScenesNeverAutoRun(t *testing.T) {
	e, remote := sceneEnv(t, []model.Scene{
		{ID: "s:lap", Name: "Laptop scene", Steps: []model.SceneStep{{DeviceID: "lap1", Action: "shutdown"}}},
		{ID: "s:bad", Name: "Odd step", Steps: []model.SceneStep{{DeviceID: "lap1", Action: "shutdown"}, {DeviceID: "self1", Action: "format_disk"}}},
	})
	all := e.srv.Scenes(context.Background())
	if len(all) != 1 || all[0].ID != "s:lap" {
		t.Fatalf("merged list %+v: the scene with an unknown action should be dropped", all)
	}
	run := e.srv.RunRule(context.Background(), config.Rule{ID: "r1", Name: "Leave",
		Actions: []config.RuleAction{{Type: config.ActScene, SceneID: "s:lap"}}}, ruleEvent{desc: "test"})
	if run.OK || len(remote()) != 0 {
		t.Fatalf("a rule ran another PC's scene: %+v, remote got %v", run, remote())
	}
	if err := e.srv.RunHomeShortcut("scene:s:lap"); err == nil || len(remote()) != 0 {
		t.Fatalf("an island shortcut ran another PC's scene: %v, remote got %v", err, remote())
	}
	if _, ok := e.srv.FindScene(context.Background(), "s:bad"); ok {
		t.Fatal("found the invalid scene")
	}
	// by hand from this PC's dashboard: allowed
	if w := e.req("POST", "/api/scenes/s:lap/run", local, "session", ""); w.Code != 200 || !slices.Equal(remote(), []string{"lap1:shutdown/0"}) {
		t.Fatalf("dashboard run: %d %s, remote got %v", w.Code, w.Body, remote())
	}
}

// "scenes" starts a scene but gives no more than the device may do step by step: each step needs the permission
// its action needs on its own (PROTOCOL 19.5). "ask" prompts with the scene's name.
func TestSceneStepsNeedTheirPermission(t *testing.T) {
	defer func(g string) { goos = g }(goos)
	goos = "windows"
	e, remote := sceneEnv(t, nil)
	v := 30
	e.cfg.Update(func(c *config.Config) error {
		c.Scenes = []model.Scene{
			{ID: "s:night", Name: "Goodnight", Steps: []model.SceneStep{{DeviceID: "lap1", Action: "volume_set", Value: &v}, {DeviceID: "lap1", Action: "shutdown"}}},
			{ID: "s:quiet", Name: "Quiet", Steps: []model.SceneStep{{DeviceID: "lap1", Action: "volume_set", Value: &v}}}}
		return nil
	})
	e.setPerm("peer1", auth.PermPower, auth.Deny)
	if w := e.req("POST", "/api/scenes/s:night/run", tsPeer, testKey, ""); w.Code != 403 || len(remote()) != 0 {
		t.Fatalf("power denied, scene with shutdown: %d, remote got %v", w.Code, remote())
	}
	if w := e.req("POST", "/api/scenes/s:quiet/run", tsPeer, testKey, ""); w.Code != 200 || len(remote()) != 1 {
		t.Fatalf("media-only scene: %d %s, remote got %v", w.Code, w.Body, remote())
	}
	var asked []string
	auth.Consent = func(name, perm, detail string) (bool, bool) {
		asked = append(asked, perm+" "+detail)
		return true, false
	}
	e.setPerm("peer1", auth.PermPower, auth.Ask)
	if w := e.req("POST", "/api/scenes/s:night/run", tsPeer, testKey, ""); w.Code != 200 || !slices.Equal(asked, []string{"power Goodnight"}) {
		t.Fatalf("power ask: %d, asked %v", w.Code, asked)
	}
	// this PC's dashboard is never asked
	e.setPerm("peer1", auth.PermPower, auth.Deny)
	if w := e.req("POST", "/api/scenes/s:night/run", local, "session", ""); w.Code != 200 {
		t.Fatalf("dashboard run: %d %s", w.Code, w.Body)
	}
}
