// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/mqtt"
	"orbit/internal/mqtt/mqtttest"
)

func entityKeys(ents []haEntity) []string {
	var out []string
	for _, e := range ents {
		out = append(out, e.key)
	}
	return out
}

func TestHABuild(t *testing.T) {
	self := model.Device{ID: "self1", Name: "Desk", Kind: "laptop", Source: "self", Online: true,
		Actions: []string{"shutdown", "restart", "sleep", "lock", "play_pause", "next", "logoff", "custom:steam"},
		Battery: &model.Battery{Level: 80, Charging: true},
		Media:   &model.Media{Title: "Song", Artist: "Band", App: "Spotify", State: "playing"},
		Caps:    []string{model.CapMedia}}
	phone := model.Device{ID: "ph1", Name: "Pixel", Kind: "phone", Source: "report", Online: false,
		Actions: []string{"ring"}, Battery: &model.Battery{Level: 41}}
	ts := model.Device{ID: "ts:node/1", Name: "NAS", Kind: "server", Source: "tailscale", Online: true}
	peer := model.Device{ID: "peer1", Name: "Peer PC", Kind: "pc", Source: "agent", Agent: true, Actions: []string{"lock", "shutdown"}}
	in := haInput{self: "self1", name: "Desk", version: "3.9.0", devs: []model.Device{self, phone, ts, peer}, sticky: map[string]bool{}}

	ents, states := haBuild(in)
	tsID := haTID("ts:node/1")
	want := []string{"self1/online", "self1/battery", "self1/charging", "self1/now_playing", "self1/lock", "self1/sleep",
		"self1/play_pause", "self1/next", "self1/focus",
		"ph1/online", "ph1/battery", "ph1/charging", "ph1/ring",
		tsID + "/online", "peer1/online"}
	if got := entityKeys(ents); !slices.Equal(got, want) {
		t.Fatalf("entities\n got %v\nwant %v", got, want)
	}
	cmds := map[string]haEntity{}
	for _, e := range ents {
		if !mqtt.ValidTopic(e.topic) || strings.ContainsAny(e.topic, "+# ") {
			t.Errorf("bad topic %q", e.topic)
		}
		if _, _, _, ok := parseDiscovery(e.topic); !ok {
			t.Errorf("own topic not recognised: %q", e.topic)
		}
		var p map[string]any
		if err := json.Unmarshal([]byte(e.payload), &p); err != nil {
			t.Fatal(err)
		}
		av, _ := p["availability"].([]any)
		if len(av) != 1 || av[0].(map[string]any)["topic"] != "orbit/self1/availability" || p["unique_id"] == "" || p["name"] == nil {
			t.Errorf("%s: %s", e.key, e.payload)
		}
		dev := p["device"].(map[string]any)
		if strings.HasPrefix(e.key, "self1/") == (dev["via_device"] != nil) {
			t.Errorf("%s via_device %v", e.key, dev["via_device"])
		}
		if e.cmd != "" {
			cmds[e.cmd] = e
			if p["command_topic"] != e.cmd {
				t.Errorf("%s command_topic %v", e.key, p["command_topic"])
			}
		}
	}
	// only the safe actions of this PC and the phone's ring are commands: never shutdown, custom commands, sign
	// out, or anything on another PC
	var ct []string
	for c := range cmds {
		ct = append(ct, c)
	}
	slices.Sort(ct)
	if !slices.Equal(ct, []string{"orbit/ph1/cmd/ring", "orbit/self1/cmd/focus", "orbit/self1/cmd/lock", "orbit/self1/cmd/next",
		"orbit/self1/cmd/play_pause", "orbit/self1/cmd/sleep"}) {
		t.Fatalf("commands %v", ct)
	}
	if c := cmds["orbit/ph1/cmd/ring"]; c.device != "ph1" || c.action != "ring" {
		t.Fatalf("ring %+v", c)
	}
	var st haState
	json.Unmarshal([]byte(states["orbit/self1/state"]), &st)
	if !st.Online || st.Battery == nil || *st.Battery != 80 || st.Charging == nil || !*st.Charging || st.Title != "Song" ||
		st.Artist != "Band" || st.Media != "playing" || st.Focus == nil || *st.Focus {
		t.Fatalf("self state %s", states["orbit/self1/state"])
	}
	if states["orbit/ph1/state"] != `{"online":false,"battery":41,"charging":false,"media_title":"","media_artist":"","media_app":"","media_state":""}` {
		t.Fatalf("phone state %s", states["orbit/ph1/state"])
	}

	// power actions when allowed; a battery that went away stays as an entity (unknown) once seen
	in.power, in.focus = true, true
	in.sticky["ph1/battery"] = true
	in.devs[1].Battery = nil
	ents, states = haBuild(in)
	keys := entityKeys(ents)
	for _, k := range []string{"self1/shutdown", "self1/restart", "ph1/battery"} {
		if !slices.Contains(keys, k) {
			t.Errorf("missing %s in %v", k, keys)
		}
	}
	if slices.Contains(keys, "ph1/charging") == false {
		t.Error("charging should follow the sticky battery")
	}
	if !strings.Contains(states["orbit/ph1/state"], `"battery":null`) || !strings.Contains(states["orbit/self1/state"], `"focus":true`) {
		t.Fatalf("states %v", states)
	}
}

func TestHATID(t *testing.T) {
	if haTID("self1") != "self1" || haTID("a-b_C9") != "a-b_C9" {
		t.Fatal("clean ids changed")
	}
	a, b := haTID("a:b"), haTID("a_b")
	if a == b || haTID(a) != a || strings.ContainsAny(a, ":/+#") {
		t.Fatalf("%q %q", a, b)
	}
	if long := haTID(strings.Repeat("x/", 100)); len(long) > 50 || haTID(long) != long {
		t.Fatalf("long %q", long)
	}
	if mqttClientID("3f2a-9c!", "") != "orbit3f2a9c" || mqttClientID("ab", "test") != "orbitabtest" {
		t.Fatal("client id")
	}
	for _, bad := range []string{"homeassistant/sensor/other/battery/config", "homeassistant/light/orbit_x/a/config",
		"homeassistant/sensor/orbit_x/battery/state", "zigbee/sensor/orbit_x/battery/config", "homeassistant/sensor/orbit_/a/config",
		"homeassistant/sensor/orbit_x:y/a/config"} {
		if _, _, _, ok := parseDiscovery(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestMQTTAPI(t *testing.T) {
	e := newEnv(t, nil)
	for _, path := range []string{"/api/mqtt", "/api/mqtt/status"} {
		if w := e.req("GET", path, tsPeer, testKey, ""); w.Code != 403 {
			t.Fatalf("paired PC on %s: %d", path, w.Code)
		}
	}
	if w := e.req("PUT", "/api/mqtt", tsPeer, testKey, `{"enabled":false}`); w.Code != 403 {
		t.Fatalf("paired PC PUT: %d", w.Code)
	}
	if w := e.req("POST", "/api/mqtt/test", tsPeer, testKey, `{}`); w.Code != 403 {
		t.Fatalf("paired PC test: %d", w.Code)
	}
	w := e.req("GET", "/api/mqtt", local, "session", "")
	if w.Code != 200 || w.Body.String() != `{"enabled":false,"url":"","username":"","set":false,"ca":"","powerActions":false}`+"\n" {
		t.Fatalf("get: %d %s", w.Code, w.Body)
	}
	for body, msg := range map[string]string{
		`{"enabled":true}`:                     "enter the broker address first",
		`{"url":"http://x"}`:                   "mqtt://",
		`{"url":"mqtt://u:p@x"}`:               "own fields",
		`{"url":"mqtt://x","password":"p"}`:    "needs a user name",
		`{"url":"mqtt://x","ca":"nope"}`:       "PEM",
		`{"url":"mqtt://x","username":"a\nb"}`: "control characters",
		`{"url":"mqtt://x","username":"u","password":"` + strings.Repeat("p", 300) + `"}`: "too long",
	} {
		w := e.req("PUT", "/api/mqtt", local, "session", body)
		if w.Code != 400 || !strings.Contains(errorOf(t, w), msg) {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	w = e.req("PUT", "/api/mqtt", local, "session", `{"url":" mqtts://ha.local ","username":"orbit","password":"hunter22","powerActions":true}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"url":"mqtts://ha.local","username":"orbit","set":true`) ||
		strings.Contains(w.Body.String(), "hunter22") || !strings.Contains(w.Body.String(), `"powerActions":true`) {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	stored := e.cfg.Get().MQTT
	if stored.Password == "" || stored.Password == "hunter22" {
		t.Fatalf("password stored as %q", stored.Password)
	}
	if p, err := mqttPassword(stored.Password); err != nil || p != "hunter22" {
		t.Fatalf("stored password reads back as %q %v", p, err)
	}
	for _, path := range []string{"/api/config", "/api/mqtt", "/api/mqtt/status"} {
		if w := e.req("GET", path, local, "session", ""); strings.Contains(w.Body.String(), stored.Password) || strings.Contains(w.Body.String(), "hunter22") {
			t.Fatalf("%s shows the password: %s", path, w.Body)
		}
	}
	// absent password = unchanged; "" = cleared (then the user name may go too)
	e.req("PUT", "/api/mqtt", local, "session", `{"powerActions":false}`)
	if e.cfg.Get().MQTT.Password != stored.Password {
		t.Fatal("password changed by a PUT without one")
	}
	if w := e.req("PUT", "/api/mqtt", local, "session", `{"username":"","password":""}`); w.Code != 200 || strings.Contains(w.Body.String(), `"set":true`) {
		t.Fatalf("clear: %d %s", w.Code, w.Body)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().String()
	ln.Close()
	if w := e.req("POST", "/api/mqtt/test", local, "session", `{"url":"mqtt://`+closed+`"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":false`) {
		t.Fatalf("test against nothing: %d %s", w.Code, w.Body)
	}
	b := mqtttest.Start(t)
	b.User, b.Pass = "orbit", "pw"
	if w := e.req("POST", "/api/mqtt/test", local, "session", `{"url":"`+b.URL()+`","username":"orbit","password":"pw"}`); w.Code != 200 || w.Body.String() != `{"ok":true}`+"\n" {
		t.Fatalf("test: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/mqtt/test", local, "session", `{"url":"`+b.URL()+`","username":"orbit","password":"nope"}`); !strings.Contains(w.Body.String(), "bad user name or password") {
		t.Fatalf("test bad password: %s", w.Body)
	}
	if e.cfg.Get().MQTT.URL != "mqtts://ha.local" {
		t.Fatal("test saved its settings")
	}
}

// startBridge enables the bridge against a fresh broker and runs it until the test ends.
func startBridge(t *testing.T, e *env, power bool, retained ...mqtttest.Msg) *mqtttest.Broker {
	t.Helper()
	defer func(d time.Duration) { haEvery = d }(haEvery)
	haEvery = 50 * time.Millisecond
	settle := haSettle
	t.Cleanup(func() { haSettle = settle }) // after the bridge has stopped
	haSettle = 100 * time.Millisecond
	b := mqtttest.Start(t)
	b.User, b.Pass = "orbit", "s3cret"
	for _, m := range retained { // left by other Orbit PCs before this one connects
		b.SetRetained(m)
	}
	pass, _ := protectMQTTPassword("s3cret")
	e.cfg.Update(func(c *config.Config) error {
		c.MQTT = config.MQTT{Enabled: true, URL: b.URL(), Username: "orbit", Password: pass, PowerActions: power}
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	e.srv.startMQTT(ctx)
	t.Cleanup(func() {
		cancel()
		mqtttest.WaitFor(t, "disconnect", func() bool { return b.Clients() == 0 })
	})
	mqtttest.WaitFor(t, "discovery", func() bool { _, ok := b.Retained("homeassistant/button/orbit_self1/lock/config"); return ok })
	return b
}

func press(b *mqtttest.Broker, topic, payload string) {
	b.Publish(mqtttest.Msg{Topic: topic, Payload: []byte(payload)})
}

func TestMQTTBridge(t *testing.T) {
	g := goos
	t.Cleanup(func() { goos = g }) // after the bridge has stopped (cleanups run last-in first-out)
	goos = "windows"
	e := newEnv(t, nil)
	b := startBridge(t, e, false)
	scheduled := func() int { e.clock.mu.Lock(); defer e.clock.mu.Unlock(); return len(e.clock.fns) }

	if m, _ := b.Retained("orbit/self1/availability"); string(m.Payload) != "online" {
		t.Fatalf("availability %q", m.Payload)
	}
	cn := b.Connects()
	if len(cn) != 1 || cn[0].ClientID != "orbitself1" || cn[0].Pass != "s3cret" || cn[0].Will == nil ||
		cn[0].Will.Topic != "orbit/self1/availability" || string(cn[0].Will.Payload) != "offline" || !cn[0].Will.Retain {
		t.Fatalf("connect %+v", cn)
	}
	mqtttest.WaitFor(t, "state", func() bool {
		m, ok := b.Retained("orbit/self1/state")
		return ok && strings.Contains(string(m.Payload), `"online":true`) && strings.Contains(string(m.Payload), `"focus":false`)
	})
	if _, ok := b.Retained("homeassistant/button/orbit_self1/shutdown/config"); ok {
		t.Fatal("shutdown button without power actions")
	}
	mqtttest.WaitFor(t, "entity for a manual device", func() bool {
		_, ok := b.Retained("homeassistant/binary_sensor/orbit_" + haTID("m:2") + "/online/config")
		return ok
	})
	if m, _ := b.Retained("orbit/self1/bridge/entities"); !strings.Contains(string(m.Payload), "homeassistant/button/orbit_self1/lock/config") {
		t.Fatalf("entities list %s", m.Payload)
	}
	if st := e.srv.mqttBridge().status(); !st.Connected || st.Entities == 0 || st.Error != "" {
		t.Fatalf("status %+v", st)
	}
	if w := e.req("GET", "/api/mqtt/status", local, "session", ""); !strings.Contains(w.Body.String(), `"connected":true`) {
		t.Fatalf("status API %s", w.Body)
	}

	// a lock press runs the HTTP action path (respond first, act 300 ms later)
	press(b, "orbit/self1/cmd/lock", "PRESS")
	mqtttest.WaitFor(t, "lock scheduled", func() bool { return scheduled() == 1 })
	e.clock.fire()
	if got := e.exec.got(); !slices.Equal(got, []string{"lock/0"}) {
		t.Fatalf("exec %v", got)
	}
	// not a button this PC published, a wrong payload, another PC: nothing runs
	press(b, "orbit/self1/cmd/shutdown", "PRESS")
	press(b, "orbit/self1/cmd/custom:steam", "PRESS")
	press(b, "orbit/self1/cmd/logoff", "PRESS")
	press(b, "orbit/peer1/cmd/lock", "PRESS")
	press(b, "orbit/self1/cmd/sleep", "ON")
	press(b, "orbit/self1/cmd/next", "PRESS") // a marker: processed in order after the others
	mqtttest.WaitFor(t, "next", func() bool { return len(e.exec.got()) == 2 })
	if got := e.exec.got(); !slices.Equal(got, []string{"lock/0", "next/0"}) || scheduled() != 1 {
		t.Fatalf("exec %v, %d scheduled", got, scheduled())
	}
	// the focus switch
	press(b, "orbit/self1/cmd/focus", "ON")
	mqtttest.WaitFor(t, "focus on", func() bool { on, _ := e.srv.focusOn(); return on })
	mqtttest.WaitFor(t, "focus state", func() bool {
		m, _ := b.Retained("orbit/self1/state")
		return strings.Contains(string(m.Payload), `"focus":true`)
	})
	press(b, "orbit/self1/cmd/focus", "OFF")
	mqtttest.WaitFor(t, "focus off", func() bool { on, _ := e.srv.focusOn(); return !on })

	// rate limit: at most haTopicPerMin of one command a minute
	for range 15 {
		press(b, "orbit/self1/cmd/play_pause", "PRESS")
	}
	press(b, "orbit/self1/cmd/next", "PRESS")
	mqtttest.WaitFor(t, "second next", func() bool { return slices.Contains(e.exec.got()[2:], "next/0") })
	n := 0
	for _, c := range e.exec.got() {
		if c == "play_pause/0" {
			n++
		}
	}
	if n != haTopicPerMin {
		t.Fatalf("%d play/pause ran", n)
	}

	// power actions: the buttons appear, run, and disappear again
	e.req("PUT", "/api/mqtt", local, "session", `{"powerActions":true}`)
	mqtttest.WaitFor(t, "shutdown button", func() bool { _, ok := b.Retained("homeassistant/button/orbit_self1/shutdown/config"); return ok })
	if len(b.Connects()) != 1 {
		t.Fatal("power actions reconnected")
	}
	n = scheduled() // focus timers schedule too
	press(b, "orbit/self1/cmd/restart", "PRESS")
	mqtttest.WaitFor(t, "restart scheduled", func() bool { return scheduled() == n+1 })
	e.clock.fire()
	if got := e.exec.got(); got[len(got)-1] != "restart/0" {
		t.Fatalf("exec %v", got)
	}
	e.req("PUT", "/api/mqtt", local, "session", `{"powerActions":false}`)
	mqtttest.WaitFor(t, "shutdown button removed", func() bool { _, ok := b.Retained("homeassistant/button/orbit_self1/shutdown/config"); return !ok })

	// a retained command (left on the broker) never runs when it is delivered on (re)subscribing
	b.SetRetained(mqtttest.Msg{Topic: "orbit/self1/cmd/sleep", Payload: []byte("PRESS")})
	before := scheduled()
	b.Kick() // drops the bridge: the last will says offline, then it reconnects and says online
	mqtttest.WaitFor(t, "reconnect", func() bool { return len(b.Connects()) == 2 })
	mqtttest.WaitFor(t, "online again", func() bool { m, _ := b.Retained("orbit/self1/availability"); return string(m.Payload) == "online" })
	press(b, "orbit/self1/cmd/next", "PRESS")
	mqtttest.WaitFor(t, "third next", func() bool {
		k := 0
		for _, c := range e.exec.got() {
			if c == "next/0" {
				k++
			}
		}
		return k == 3
	})
	if scheduled() != before {
		t.Fatal("a retained sleep ran")
	}

	// turned off: offline, disconnected
	e.req("PUT", "/api/mqtt", local, "session", `{"enabled":false}`)
	mqtttest.WaitFor(t, "offline", func() bool {
		m, _ := b.Retained("orbit/self1/availability")
		return string(m.Payload) == "offline" && b.Clients() == 0
	})
	if st := e.srv.mqttBridge().status(); st.Connected || st.Enabled {
		t.Fatalf("status after off %+v", st)
	}
}

// Home Assistant is its own least-privileged caller: no relaying to other PCs, nothing that asks.
func TestHAPeer(t *testing.T) {
	defer func(g string) { goos = g }(goos)
	goos = "windows"
	actions := 0
	port, _ := fakeRemote(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ping":
			json.NewEncoder(w).Encode(model.Ping{App: "orbit", ID: "lap1", Name: "Laptop"})
		case "/api/status":
			json.NewEncoder(w).Encode(model.Status{ID: "lap1", Name: "Laptop", Actions: []string{"sleep", "lock"}})
		case "/api/action":
			actions++
		}
	})
	e := newEnv(t, onTailnet(port))
	e.pairAgent(t, "lap1", "127.0.0.1", port, "out-token-for-lap1-0123456789abcdefghijkl")
	e.reg.RefreshNow(context.Background())
	if _, err := e.srv.haAction("lap1", "sleep"); err == nil || !strings.Contains(err.Error(), "Home Assistant isn't allowed") || actions != 0 {
		t.Fatalf("relay to another PC: %v (%d forwarded)", err, actions)
	}
	if _, err := e.srv.haAction("m:1", "wake"); err == nil || !strings.Contains(err.Error(), "wake-on-LAN") || len(e.woken) != 0 {
		t.Fatalf("wake: %v", err)
	}
	if _, err := e.srv.haAction("self1", "volume_set"); err == nil {
		t.Fatal("volume_set without a value ran")
	}
	if msg, err := e.srv.haAction("self1", "play_pause"); err != nil || msg == "" {
		t.Fatalf("play_pause: %q %v", msg, err)
	}
	p := haPeer()
	for _, perm := range []string{"files", "clipboard", "notify", "telephony", "screen_view", "screen_control", "commands",
		"bridge", "relay", "location", "scenes", "wake"} {
		if p.Can(perm) != "deny" {
			t.Errorf("%s: %s", perm, p.Can(perm))
		}
	}
}

func TestMQTTBadPassword(t *testing.T) {
	defer func(d time.Duration) { haEvery = d }(haEvery)
	haEvery = 50 * time.Millisecond
	e := newEnv(t, nil)
	b := mqtttest.Start(t)
	b.User, b.Pass = "orbit", "right"
	pass, _ := protectMQTTPassword("wrong")
	e.cfg.Update(func(c *config.Config) error {
		c.MQTT = config.MQTT{Enabled: true, URL: b.URL(), Username: "orbit", Password: pass}
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.srv.startMQTT(ctx)
	mqtttest.WaitFor(t, "error", func() bool { return e.srv.mqttBridge().status().Error != "" })
	st := e.srv.mqttBridge().status()
	if st.Connected || !strings.Contains(st.Error, "bad user name or password") || strings.Contains(st.Error, "wrong") {
		t.Fatalf("status %+v", st)
	}
}

// Several Orbit PCs on one broker: a phone they all know is published and rung by one of them only (the online PC
// with the smallest id that lists it), and another takes over when that one goes offline (PROTOCOL 30.5).
func TestMQTTSharedPhone(t *testing.T) {
	g := goos
	t.Cleanup(func() { goos = g })
	goos = "windows"
	e := newEnv(t, nil)
	e.pair(t, "ph1", "phone", "100.64.9.9")
	e.reg.AddReport(model.Report{ID: "ph1", Name: "Pixel", Kind: "phone"})
	other := func(pc, avail string, devs ...string) []mqtttest.Msg {
		dj, _ := json.Marshal(devs)
		return []mqtttest.Msg{{Topic: "orbit/" + pc + "/availability", Payload: []byte(avail), Retain: true},
			{Topic: "orbit/" + pc + "/bridge/devices", Payload: dj, Retain: true}}
	}
	// "aaa" (smaller than self1) knows the phone; "zzz" does too but never wins over self1
	b := startBridge(t, e, false, append(other("aaa", "online", "ph1"), other("zzz", "online", "ph1")...)...)
	ringTopic := "homeassistant/button/orbit_ph1/ring/config"
	rings := 0
	countRings := func() int {
		msgs, _ := e.srv.inbox.take("ph1", time.Now())
		for _, m := range msgs {
			if m.Type == model.ActRing {
				rings++
			}
		}
		return rings
	}
	nexts := func() int { return strings.Count(strings.Join(e.exec.got(), ","), "next/0") }
	pressThenMarker := func(want int) { // ring, then a marker press processed after it
		t.Helper()
		n := nexts()
		press(b, "orbit/ph1/cmd/ring", "PRESS")
		press(b, "orbit/self1/cmd/next", "PRESS")
		mqtttest.WaitFor(t, "marker", func() bool { return nexts() == n+1 })
		time.Sleep(20 * time.Millisecond) // delivery runs in the background
		if got := countRings(); got != want {
			t.Fatalf("phone rang %d times, want %d", got, want)
		}
	}
	mqtttest.WaitFor(t, "device list", func() bool {
		m, _ := b.Retained("orbit/self1/bridge/devices")
		return strings.Contains(string(m.Payload), `"ph1"`)
	})
	time.Sleep(200 * time.Millisecond) // a few syncs after settling
	if _, ok := b.Retained(ringTopic); ok {
		t.Fatal("published the ring button of a phone aaa owns")
	}
	if _, ok := b.Retained("orbit/ph1/state"); ok {
		t.Fatal("published the state of a phone aaa owns")
	}
	pressThenMarker(0)

	// aaa goes offline (its will): self1 takes the phone over, and its button rings it once
	press(b, "orbit/aaa/availability", "offline")
	mqtttest.WaitFor(t, "ring button", func() bool { _, ok := b.Retained(ringTopic); return ok })
	mqtttest.WaitFor(t, "phone state", func() bool { _, ok := b.Retained("orbit/ph1/state"); return ok })
	pressThenMarker(1)

	// aaa is back: self1 hands over without clearing aaa's entity, and stops ringing
	b.Publish(mqtttest.Msg{Topic: "orbit/aaa/availability", Payload: []byte("online"), Retain: true})
	br := e.srv.mqttBridge()
	mqtttest.WaitFor(t, "handed over", func() bool {
		br.mu.Lock()
		defer br.mu.Unlock()
		_, ok := br.cmds["orbit/ph1/cmd/ring"]
		return !ok
	})
	time.Sleep(100 * time.Millisecond)
	if _, ok := b.Retained(ringTopic); !ok {
		t.Fatal("cleared the ring button another PC now owns")
	}
	pressThenMarker(1)
}

func TestHAOwners(t *testing.T) {
	peers := map[string]*haPC{"aaa": {online: true, devices: map[string]bool{"ph1": true}},
		"bbb": {online: false, devices: map[string]bool{"ph2": true}}, "pc2": {online: true},
		"zzz": {online: true, devices: map[string]bool{"ph3": true}}}
	owned, elsewhere := haOwners("mmm", peers)
	for tid, want := range map[string][2]bool{"ph1": {false, true}, "ph2": {true, false}, "ph3": {true, true},
		"pc2": {false, true}, "bbb": {true, false}, "ph4": {true, false}} {
		if owned(tid) != want[0] || elsewhere(tid) != want[1] {
			t.Errorf("%s: owned %v elsewhere %v, want %v", tid, owned(tid), elsewhere(tid), want)
		}
	}
	b := &mqttBridge{peers: map[string]*haPC{}, kick: make(chan struct{}, 1)}
	for _, m := range []mqtt.Message{{Topic: "orbit/self1/availability", Payload: []byte("online")},
		{Topic: "orbit/a:b/availability", Payload: []byte("online")},
		{Topic: "orbit/x/bridge/devices", Payload: []byte(`["ok","bad/one","",7]`)},
		{Topic: "orbit/y/bridge/devices", Payload: []byte(`not json`)}} {
		b.peerMessage(m, "self1")
	}
	if len(b.peers) != 0 { // this PC, a bad id, nothing usable
		t.Fatalf("peers %+v", b.peers)
	}
	b.peerMessage(mqtt.Message{Topic: "orbit/x/bridge/devices", Payload: []byte(`["ok","bad/one"]`)}, "self1")
	if !b.peers["x"].devices["ok"] || len(b.peers["x"].devices) != 1 {
		t.Fatalf("devices %+v", b.peers["x"].devices)
	}
	b.peerMessage(mqtt.Message{Topic: "orbit/x/bridge/devices"}, "self1") // cleared and offline: forgotten
	if len(b.peers) != 0 {
		t.Fatalf("peers %+v", b.peers)
	}
}

// A shutdown button still listed from before "Allow power actions" was turned off (no sync since) doesn't run.
func TestHAPowerOff(t *testing.T) {
	defer func(g string) { goos = g }(goos)
	goos = "windows"
	e := newEnv(t, nil)
	b := e.srv.mqttBridge()
	b.cmds = map[string]haCmd{"orbit/self1/cmd/shutdown": {device: "self1", action: model.ActShutdown}}
	b.command(mqtt.Message{Topic: "orbit/self1/cmd/shutdown", Payload: []byte("PRESS")})
	e.clock.mu.Lock()
	n := len(e.clock.fns)
	e.clock.mu.Unlock()
	if n != 0 || len(e.exec.got()) != 0 {
		t.Fatalf("shutdown ran with power actions off: %d scheduled, %v", n, e.exec.got())
	}
}
