// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/registry"
)

func TestDecidePresence(t *testing.T) {
	now := t0()
	yes, no := true, false
	desk := &deskPrint{Mean: -45, SD: 1, N: 20, AP: "aa", BT: true, At: now}
	at := func(dbm float64, ap string, bt *bool) *phoneReading {
		return &phoneReading{Wifi: true, Dbm: dbm, AP: ap, BT: bt, At: now, Probe: true}
	}
	for _, c := range []struct {
		name string
		idle time.Duration
		ph   *phoneReading
		desk *deskPrint
		atPC bool
		in   string
	}{
		{"typing beats an away phone", 30 * time.Second, &phoneReading{At: now}, desk, true, "Using this PC"},
		{"matches the desk", 5 * time.Minute, at(-47, "aa", &yes), desk, true, "matches the desk"},
		{"much weaker", 5 * time.Minute, at(-62, "aa", &yes), desk, false, "weaker"},
		{"much stronger (not at the desk either)", 5 * time.Minute, at(-30, "aa", &yes), desk, false, "stronger"},
		{"off Wi-Fi", 5 * time.Minute, &phoneReading{At: now}, desk, false, "off Wi-Fi"},
		{"another access point", 5 * time.Minute, at(-45, "bb", &yes), desk, false, "access point"},
		{"out of Bluetooth range", 5 * time.Minute, at(-45, "aa", &no), desk, false, "Bluetooth"},
		{"Bluetooth not checked", 5 * time.Minute, at(-46, "aa", nil), desk, true, "matches"},
		{"left on the desk", 45 * time.Minute, at(-45, "aa", &yes), desk, false, "left on the desk"},
		{"no benchmark, short idle", 5 * time.Minute, at(-45, "aa", nil), nil, true, "no desk benchmark"},
		{"no benchmark, long idle", 15 * time.Minute, at(-45, "aa", nil), nil, false, "no desk benchmark"},
		{"phone silent", 5 * time.Minute, nil, desk, true, "didn't answer"},
	} {
		got := decidePresence(c.idle, c.ph, c.desk, now)
		if got.AtPC != c.atPC || !strings.Contains(got.Reason, c.in) {
			t.Errorf("%s: atPC=%v %q", c.name, got.AtPC, got.Reason)
		}
	}
	// the band is at least 5 dB, wider for a noisy benchmark
	if tol := (&deskPrint{SD: 0.5}).tolerance(); tol != 5 {
		t.Errorf("min band %v", tol)
	}
	if tol := (&deskPrint{SD: 3}).tolerance(); tol != 9 {
		t.Errorf("noisy band %v", tol)
	}
}

func TestNewDeskPrint(t *testing.T) {
	bt := true
	d := newDeskPrint(probeReport{Dbm: []int{-44, -46, -45, -45, 0, -200}, AP: "aa", BT: &bt}, t0())
	if d == nil || d.N != 4 || d.Mean != -45 || d.Min != -46 || d.Max != -44 || !d.BT || d.AP != "aa" {
		t.Fatalf("%+v", d)
	}
	if newDeskPrint(probeReport{Dbm: []int{-45, -45}}, t0()) != nil {
		t.Error("two samples made a benchmark")
	}
}

// answerProbes plays the phone: it answers every presence_probe in its inbox with dbm.
func answerProbes(t *testing.T, e *env, id string, stop chan struct{}, dbm int, ap string, bt bool) {
	for {
		select {
		case <-stop:
			return
		case <-time.After(20 * time.Millisecond):
		}
		for _, m := range e.inbox(t, id) {
			if m.Type != MsgPresenceProbe {
				continue
			}
			var b struct {
				ID      string
				Samples int
			}
			json.Unmarshal(m.Body, &b)
			vals := make([]string, b.Samples)
			for i := range vals {
				vals[i] = fmt.Sprint(dbm + i%2)
			}
			body := fmt.Sprintf(`{"id":%q,"dbm":[%s],"ap":%q,"bt":%v,"screen":false}`, b.ID, strings.Join(vals, ","), ap, bt)
			if w := e.asPhone(t, id, "POST", "/api/presence/report", body); w.Code != 200 {
				t.Errorf("report: %d %s", w.Code, w.Body)
			}
		}
	}
}

func TestPresenceCalibrateAndProbe(t *testing.T) {
	var mu sync.Mutex
	idle := 10 * time.Second
	e := newEnv(t, func(o *Options, _ *registry.Options) {
		o.UserIdle = func() time.Duration { mu.Lock(); defer mu.Unlock(); return idle }
	})
	e.phone(t, "android-1")

	// typing: at the PC without asking the phone
	w := e.req("GET", "/api/presence", local, testKey, "")
	if !strings.Contains(w.Body.String(), `"atPC":true`) || !strings.Contains(w.Body.String(), "Using this PC") {
		t.Fatalf("typing: %s", w.Body)
	}
	// only this PC calibrates; a phone can't
	if w := e.asPhone(t, "android-1", "POST", "/api/presence/calibrate", ""); w.Code != 403 {
		t.Errorf("phone calibrating: %d", w.Code)
	}

	stop := make(chan struct{})
	go answerProbes(t, e, "android-1", stop, -45, "aa:bb", true)
	w = e.req("POST", "/api/presence/calibrate", local, testKey, "")
	close(stop)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"samples":20`) || !strings.Contains(w.Body.String(), `"bluetooth":true`) {
		t.Fatalf("calibrate: %d %s", w.Code, w.Body)
	}
	if c := e.srv.Cards(); len(c) != 1 || c[0].Title != "Desk benchmark saved" {
		t.Errorf("cards: %+v", c)
	}

	// idle, phone far away: away
	mu.Lock()
	idle = 5 * time.Minute
	mu.Unlock()
	stop = make(chan struct{})
	go answerProbes(t, e, "android-1", stop, -70, "aa:bb", true)
	w = e.req("GET", "/api/presence", local, testKey, "")
	close(stop)
	if !strings.Contains(w.Body.String(), `"atPC":false`) || !strings.Contains(w.Body.String(), "weaker") || !strings.Contains(w.Body.String(), `"probed":true`) {
		t.Fatalf("far: %s", w.Body)
	}
	// back next to the PC
	stop = make(chan struct{})
	go answerProbes(t, e, "android-1", stop, -46, "aa:bb", true)
	w = e.req("GET", "/api/presence", local, testKey, "")
	close(stop)
	if !strings.Contains(w.Body.String(), `"atPC":true`) || !strings.Contains(w.Body.String(), "matches the desk") {
		t.Fatalf("near: %s", w.Body)
	}
	// a stale probe id is refused
	if w := e.asPhone(t, "android-1", "POST", "/api/presence/report", `{"id":"nope","dbm":[-45]}`); w.Code != 404 {
		t.Errorf("stale report: %d", w.Code)
	}
}

// The agents' routes: reading presence is rate-limited (each call may probe the phone), and so is replacing the
// desk benchmark.
func TestPresenceAgentLimits(t *testing.T) {
	e := newEnv(t, func(o *Options, _ *registry.Options) { o.UserIdle = func() time.Duration { return time.Second } })
	tok := connectAgent(t, e)
	for i := range linkRatePresence {
		if w := e.xreq("GET", "/api/x/v1/presence", tok, ""); w.Code != 200 {
			t.Fatalf("presence call %d: %d %s", i, w.Code, w.Body)
		}
	}
	if w := e.xreq("GET", "/api/x/v1/presence", tok, ""); w.Code != http.StatusTooManyRequests {
		t.Fatalf("presence over the limit: %d", w.Code)
	}
	for i := range linkRateCalibrate {
		if w := e.xreq("POST", "/api/x/v1/presence/calibrate", tok, `{}`); w.Code != http.StatusConflict { // no paired phone
			t.Fatalf("calibrate call %d: %d %s", i, w.Code, w.Body)
		}
	}
	if w := e.xreq("POST", "/api/x/v1/presence/calibrate", tok, `{}`); w.Code != http.StatusTooManyRequests {
		t.Fatalf("calibrate over the limit: %d", w.Code)
	}
}

func TestPresenceInboxFallback(t *testing.T) {
	e := newEnv(t, func(o *Options, _ *registry.Options) { o.UserIdle = func() time.Duration { return 5 * time.Minute } })
	e.phone(t, "android-1")
	// an inbox poll off Wi-Fi: away even without a benchmark
	e.asPhone(t, "android-1", "GET", "/api/inbox?screen=1", "")
	w := e.req("GET", "/api/presence", local, testKey, "")
	if !strings.Contains(w.Body.String(), `"atPC":false`) || !strings.Contains(w.Body.String(), "off Wi-Fi") {
		t.Fatalf("off wifi: %s", w.Body)
	}
	// older apps (no presence in the poll) change nothing
	e.srv.pres = presenceState{}
	e.asPhone(t, "android-1", "GET", "/api/inbox", "")
	w = e.req("GET", "/api/presence", local, testKey, "")
	if !strings.Contains(w.Body.String(), `"atPC":true`) || strings.Contains(w.Body.String(), `"phone"`) {
		t.Fatalf("old app: %s", w.Body)
	}
}

func TestPresenceBenchmarkPersists(t *testing.T) {
	path := t.TempDir() + "/presence.json"
	var p presenceState
	p.load(path)
	p.desk["android-1"] = &deskPrint{Mean: -45, SD: 1, N: 20, At: t0()}
	p.save()
	var q presenceState
	q.load(path)
	if d := q.desk["android-1"]; d == nil || d.Mean != -45 || d.N != 20 {
		t.Fatalf("reloaded: %+v", q.desk)
	}
}

func TestProbeReportBtText(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		r    probeReport
		want string
	}{
		{probeReport{BT: &yes, BTWhy: "ignored"}, "Bluetooth reachable"},
		{probeReport{BT: &no, BTWhy: "connect failed: read failed"}, "Bluetooth out of reach (connect failed: read failed)"},
		{probeReport{BT: &no}, "Bluetooth out of reach"},
		{probeReport{BTWhy: "not bonded with 0C:00:00:00:CB:8B"}, "Bluetooth not checked (not bonded with 0C:00:00:00:CB:8B)"},
		{probeReport{}, "Bluetooth not checked"},
	}
	for _, c := range cases {
		if got := c.r.btText(); got != c.want {
			t.Errorf("btText(%+v) = %q, want %q", c.r, got, c.want)
		}
	}
	long := probeReport{BTWhy: strings.Repeat("x", 500)}
	if got := long.btText(); len([]rune(got)) > 200 {
		t.Errorf("btText not clipped: %d runes", len([]rune(got)))
	}
}
