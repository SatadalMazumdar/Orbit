// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/registry"
)

// Agents on other machines (PROTOCOL 46).

const raIP, raRemote = "100.64.7.7", "100.64.7.7:41000"

// raEnv is an env whose clock can move and whose Tailscale address is known (the pairing command needs it).
func raEnv(t *testing.T) (*env, func(time.Duration)) {
	t.Helper()
	var mu sync.Mutex
	now := time.Date(2026, 12, 3, 22, 0, 0, 0, time.UTC)
	e := newEnv(t, func(o *Options, ro *registry.Options) {
		o.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
		ro.Network = func() model.Network { return model.Network{TailscaleIP: "100.100.1.1"} }
	})
	return e, func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
}

// raCodeFor shows a pairing code in the dashboard with the given switches.
func raCodeFor(t *testing.T, e *env, ring, notes bool) raCodeView {
	t.Helper()
	body, _ := json.Marshal(map[string]bool{"ring": ring, "notes": notes})
	w := e.req("POST", "/api/agents/remote/code", local, testKey, string(body))
	if w.Code != 200 {
		t.Fatalf("code: %d %s", w.Code, w.Body)
	}
	var c raCodeView
	json.Unmarshal(w.Body.Bytes(), &c)
	if len(c.Code) != auth.CodeLen || c.Command != "orbit agent-pair 100.100.1.1:47800 "+c.Display && c.Command != "orbit agent-pair 100.100.1.1 "+c.Display {
		t.Fatalf("code answer %s", w.Body)
	}
	return c
}

// raPairReq is `orbit agent-pair` from remote.
func raPairReq(e *env, remote, code string) *httptest.ResponseRecorder {
	return e.req("POST", "/api/x/v1/remote/pair", remote, "", `{"code":"`+code+`","name":"buildbox"}`)
}

// raAdd records an agent machine at raIP directly and returns its token.
func raAdd(t *testing.T, e *env, ring, notes bool) string {
	t.Helper()
	tok := raTokenPrefix + auth.NewToken()
	_, err := e.cfg.Update(func(c *config.Config) error {
		c.RemoteAgents = append(c.RemoteAgents, config.RemoteAgent{ID: "ra-0123456789ab", Name: "buildbox",
			NodeID: testNode(raIP), TokenHash: auth.HashToken(tok), Ring: ring, Notes: notes, AddedAt: time.Now()})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// raPaired pairs the agent machine at raIP and returns its token and id.
func raPaired(t *testing.T, e *env, ring, notes bool) (tok, id string) {
	t.Helper()
	c := raCodeFor(t, e, ring, notes)
	w := raPairReq(e, raRemote, strings.ToLower(c.Display))
	if w.Code != 200 {
		t.Fatalf("pair: %d %s", w.Code, w.Body)
	}
	var r struct{ Token, ID, Name, PC string }
	json.Unmarshal(w.Body.Bytes(), &r)
	if !strings.HasPrefix(r.Token, raTokenPrefix) || !config.ValidRemoteAgentID(r.ID) || r.PC != "Desk" || r.Name != "n"+raIP {
		t.Fatalf("pair answer %s", w.Body)
	}
	return r.Token, r.ID
}

func TestRemoteAgentPairCodeOneUseAndExpiry(t *testing.T) {
	e, advance := raEnv(t)
	c := raCodeFor(t, e, false, false)
	if w := raPairReq(e, raRemote, "WRONGCDE"); w.Code != 403 {
		t.Fatalf("wrong code: %d", w.Code)
	}
	if w := raPairReq(e, local, c.Code); w.Code != 403 {
		t.Fatalf("pairing from this PC: %d", w.Code)
	}
	if w := e.viaReq(viaLAN, "POST", "/api/x/v1/remote/pair", lanPhone, "", `{"code":"`+c.Code+`"}`); w.Code != 403 {
		t.Fatalf("pairing over the home network: %d", w.Code)
	}
	if w := raPairReq(e, raRemote, c.Code); w.Code != 200 {
		t.Fatalf("pair: %d %s", w.Code, w.Body)
	}
	if w := raPairReq(e, "100.64.7.8:41000", c.Code); w.Code != 403 {
		t.Fatalf("the code paired twice: %d", w.Code)
	}
	if len(e.cfg.Get().RemoteAgents) != 1 {
		t.Fatalf("agents %+v", e.cfg.Get().RemoteAgents)
	}

	// expiry: 10 minutes
	c = raCodeFor(t, e, false, false)
	advance(raCodeTTL + time.Second)
	if w := raPairReq(e, "100.64.7.9:41000", c.Code); w.Code != 403 {
		t.Fatalf("expired code: %d", w.Code)
	}
	if w := e.req("GET", "/api/agents/remote", local, testKey, ""); !strings.Contains(w.Body.String(), `"code":null`) {
		t.Fatalf("expired code still listed: %s", w.Body)
	}

	// wrong guesses burn it: codeTries per source address
	c = raCodeFor(t, e, false, false)
	for range codeTries {
		e.srv.pairHits = auth.Limiter{Window: time.Minute}
		raPairReq(e, "100.64.7.10:41000", "AAAAAAAA")
	}
	if w := raPairReq(e, "100.64.7.10:41000", c.Code); w.Code != 403 {
		t.Fatalf("a source that guessed wrong %d times still pairs: %d", codeTries, w.Code)
	}

	// closing the dialog drops it
	c = raCodeFor(t, e, false, false)
	e.req("DELETE", "/api/agents/remote/code", local, testKey, "")
	if w := raPairReq(e, "100.64.7.11:41000", c.Code); w.Code != 403 {
		t.Fatalf("closed code: %d", w.Code)
	}
}

func TestRemoteAgentPairAgainReplacesToken(t *testing.T) {
	e, _ := raEnv(t)
	old, _ := raPaired(t, e, false, false)
	tok, _ := raPaired(t, e, false, false)
	if n := len(e.cfg.Get().RemoteAgents); n != 1 {
		t.Fatalf("%d records for one machine", n)
	}
	if w := e.req("GET", "/api/x/v1/me", raRemote, old, ""); w.Code != 401 {
		t.Fatalf("the replaced token: %d", w.Code)
	}
	if w := e.req("GET", "/api/x/v1/me", raRemote, tok, ""); w.Code != 200 {
		t.Fatalf("the new token: %d %s", w.Code, w.Body)
	}
}

func TestRemoteAgentTokenPinnedAndRevocable(t *testing.T) {
	e, _ := raEnv(t)
	tok, id := raPaired(t, e, false, false)
	notify := `{"title":"Build done","body":"all green","devices":"all"}`
	if w := e.req("POST", "/api/x/v1/notify", raRemote, tok, notify); w.Code != 200 {
		t.Fatalf("notify: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/x/v1/me", raRemote, tok, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Desk"`) {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	// what only this PC's MCP connection does: connect, the agent config, the desk benchmark
	for _, p := range [][2]string{{"POST", "/api/x/v1/connect"}, {"GET", "/api/x/v1/agent/config"}, {"POST", "/api/x/v1/presence/calibrate"}} {
		if w := e.req(p[0], p[1], raRemote, tok, "{}"); w.Code != 403 {
			t.Fatalf("%s %s from an agent machine: %d %s", p[0], p[1], w.Code, w.Body)
		}
	}
	// another node of the same owner with the stolen token
	if w := e.req("GET", "/api/x/v1/me", "100.64.9.9:41000", tok, ""); w.Code != 401 {
		t.Fatalf("token from another node: %d", w.Code)
	}
	// on this PC (loopback) it is no extension token
	if w := e.xreq("GET", "/api/x/v1/me", tok, ""); w.Code != 401 {
		t.Fatalf("token on loopback: %d", w.Code)
	}
	// the home network: never
	if w := e.viaReq(viaLAN, "GET", "/api/x/v1/me", lanPhone, tok, ""); w.Code != 403 {
		t.Fatalf("token over the home network: %d", w.Code)
	}
	// a node of someone else is refused by the gate before any token check
	e.setID("100.64.9.10", &auth.Identity{NodeID: "other", Name: "theirs", Login: "eve@example.com", UserID: 7})
	if w := e.req("GET", "/api/x/v1/me", "100.64.9.10:41000", tok, ""); w.Code != 403 {
		t.Fatalf("other owner: %d", w.Code)
	}
	// a paired device's token doesn't open the agent API from its machine
	if w := e.req("GET", "/api/x/v1/me", tsPeer, testKey, ""); w.Code != 401 {
		t.Fatalf("device token on the agent API: %d", w.Code)
	}
	// the list shows it, with when it was last used
	w := e.req("GET", "/api/agents/remote", local, testKey, "")
	if !strings.Contains(w.Body.String(), `"id":"`+id+`"`) || !strings.Contains(w.Body.String(), `"lastUsed":"2026-12-03T22:00:00Z"`) ||
		strings.Contains(w.Body.String(), "tokenHash") {
		t.Fatalf("list: %s", w.Body)
	}
	if w := e.req("GET", "/api/config", local, testKey, ""); strings.Contains(w.Body.String(), "remoteAgents") {
		t.Fatalf("config leaks the agent machines: %s", w.Body)
	}
	// revoke
	if w := e.req("DELETE", "/api/agents/remote/"+id, local, testKey, ""); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/x/v1/notify", raRemote, tok, notify); w.Code != 401 {
		t.Fatalf("revoked token: %d", w.Code)
	}
	if w := e.req("DELETE", "/api/agents/remote/"+id, local, testKey, ""); w.Code != 404 {
		t.Fatalf("delete again: %d", w.Code)
	}
	// the list is the dashboard's only
	if w := e.req("GET", "/api/agents/remote", tsPeer, testKey, ""); w.Code != 403 {
		t.Fatalf("list from a device: %d", w.Code)
	}
}

func TestRemoteAgentSwitches(t *testing.T) {
	e, _ := raEnv(t)
	e.srv.opt.UserIdle = func() time.Duration { return time.Hour } // away: a call may ring
	tok, id := raPaired(t, e, false, false)
	call := `{"kind":"question","title":"Deploy?","options":["Yes","No"],"call":true}`
	if w := e.req("POST", "/api/x/v1/agent/messages", raRemote, tok, call); w.Code != 403 || !strings.Contains(w.Body.String(), `may not ring`) {
		t.Fatalf("call with ringing off: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/x/v1/vault/tree", raRemote, tok, ""); w.Code != 403 || !strings.Contains(w.Body.String(), "notes not granted") {
		t.Fatalf("notes with notes off: %d %s", w.Code, w.Body)
	}
	if w := e.req("PATCH", "/api/agents/remote/"+id, local, testKey, `{"ring":true,"notes":true}`); w.Code != 200 {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	w := e.req("POST", "/api/x/v1/agent/messages", raRemote, tok, call)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"device":"n`+raIP+`"`) || !strings.Contains(w.Body.String(), `"rings":1`) {
		t.Fatalf("call with ringing on: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/x/v1/vault/tree", raRemote, tok, ""); w.Code == 403 || w.Code == 401 {
		t.Fatalf("notes with notes on: %d %s", w.Code, w.Body)
	}
	// a question as a call is also refused once ringing goes off again
	e.req("PATCH", "/api/agents/remote/"+id, local, testKey, `{"ring":false}`)
	var m struct{ ID string }
	w = e.req("POST", "/api/x/v1/agent/messages", raRemote, tok, `{"kind":"question","title":"Merge?"}`)
	json.Unmarshal(w.Body.Bytes(), &m)
	if w := e.req("POST", "/api/x/v1/agent/messages/"+m.ID+"/call", raRemote, tok, `{}`); w.Code != 403 {
		t.Fatalf("call_me with ringing off: %d %s", w.Code, w.Body)
	}
	// hooks from the machine: its own sessions, named by the machine
	if w := e.req("POST", "/api/x/v1/agent/hook", raRemote, tok, `{"event":"start","agent":"Claude Code","session":"s9","project":"/srv/app"}`); w.Code != 200 {
		t.Fatalf("hook: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/agent/sessions", local, testKey, ""); !strings.Contains(w.Body.String(), `"`+id+`:s9"`) {
		t.Fatalf("sessions: %s", w.Body)
	}
}

// routeTarget turns a mux pattern into a request: wildcards become "x".
var routeWild = regexp.MustCompile(`\{[^}]*\}`)

func routeTarget(pattern string) (method, path string) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		method, path = "GET", pattern
	}
	return method, routeWild.ReplaceAllStringFunc(path, func(w string) string {
		if w == "{$}" {
			return ""
		}
		return "x"
	})
}

// An agent token opens the agent routes and nothing else: every other route registered on the mux answers it as it
// answers no token at all (refused, or public to anyone on the tailnet).
func TestRemoteAgentTokenRefusedOnEveryOtherRoute(t *testing.T) {
	e, _ := raEnv(t)
	tok, _ := raPaired(t, e, true, true)
	patterns := e.srv.mux.patterns
	if len(patterns) < 150 {
		t.Fatalf("only %d routes recorded", len(patterns))
	}
	send := func(method, path, key string) *httptest.ResponseRecorder {
		e.srv.fails, e.srv.pairHits = auth.Limiter{Window: time.Minute}, auth.Limiter{Window: time.Minute}
		return e.req(method, path, raRemote, key, "{}")
	}
	agent := 0
	for _, p := range patterns {
		method, path := routeTarget(p)
		if !strings.HasPrefix(path, "/api/") || method == "GET" && strings.HasSuffix(path, "/events") {
			continue // the dashboard files; event streams are covered by the refusal before any handler runs
		}
		got := send(method, path, tok)
		if raRoute(p) {
			agent++
			if got.Code == 401 || got.Code == 403 && !strings.Contains(got.Body.String(), "not granted") {
				t.Errorf("%s: agent route refused the agent token: %d %s", p, got.Code, got.Body)
			}
			continue
		}
		if got.Code == 401 || got.Code == 403 {
			continue
		}
		if none := send(method, path, ""); none.Code != got.Code {
			t.Errorf("%s: the agent token got %d, no token %d (%s)", p, got.Code, none.Code, got.Body)
		}
	}
	if agent < 20 {
		t.Fatalf("only %d agent routes reached", agent)
	}
}

func TestRemoteAgentConfigFix(t *testing.T) {
	e, _ := raEnv(t)
	e.cfg.Update(func(c *config.Config) error {
		for i := range config.MaxRemoteAgents + 2 {
			c.RemoteAgents = append(c.RemoteAgents, config.RemoteAgent{ID: fmt.Sprintf("ra-%012x", i), Name: "m",
				NodeID: fmt.Sprint("n", i), TokenHash: auth.HashToken(fmt.Sprint(i)), AddedAt: time.Now()})
		}
		c.RemoteAgents = append(c.RemoteAgents, config.RemoteAgent{ID: "bad", NodeID: "x", TokenHash: auth.HashToken("x")})
		return nil
	})
	if n := len(e.cfg.Get().RemoteAgents); n != config.MaxRemoteAgents {
		t.Fatalf("%d agent machines kept", n)
	}
	if w := e.req("POST", "/api/agents/remote/code", local, testKey, `{}`); w.Code != 409 {
		t.Fatalf("a code with the list full: %d", w.Code)
	}
}

// An agent machine has its own island cards, notifications, rate limits and share of permission questions: it can't
// touch or crowd out this PC's own agents (security review).
func TestRemoteAgentIsolatedFromLocalAgents(t *testing.T) {
	cards := liveCards(t)
	e, _ := raEnv(t)
	e.srv.opt.UserIdle = func() time.Duration { return 0 } // at the PC: questions stay here
	loc := connectAgent(t, e)
	tok := raAdd(t, e, false, false)
	if w := e.xreq("PUT", "/api/x/v1/island/build", loc, `{"title":"Local build"}`); w.Code != 200 {
		t.Fatalf("local card: %d %s", w.Code, w.Body)
	}
	if w := e.req("DELETE", "/api/x/v1/island/build", raRemote, tok, ""); w.Code != 200 {
		t.Fatalf("remote delete: %d", w.Code)
	}
	if w := e.req("PUT", "/api/x/v1/island/build", raRemote, tok, `{"title":"Remote build"}`); w.Code != 200 {
		t.Fatalf("remote card: %d %s", w.Code, w.Body)
	}
	got := map[string]string{}
	for _, c := range cards() {
		got[c.ID] = c.Title
	}
	if got["x:orbit-mcp:build"] != "Local build" || got["x:ra-0123456789ab:build"] != "Remote build" {
		t.Fatalf("cards %v", got)
	}
	// notifications: from the machine, not from Orbit MCP
	if w := e.req("POST", "/api/x/v1/notify", raRemote, tok, `{"title":"Done"}`); w.Code != 200 {
		t.Fatalf("notify: %d", w.Code)
	}
	if n := e.desk.notes[len(e.desk.notes)-1]; n.Device != "buildbox" || !strings.Contains(n.Args, "x:ra-0123456789ab:") {
		t.Fatalf("toast %+v", n)
	}
	// rate limits: the machine's own budget
	for range linkRateNotify {
		e.req("POST", "/api/x/v1/notify", raRemote, tok, `{"title":"x"}`)
	}
	if w := e.req("POST", "/api/x/v1/notify", raRemote, tok, `{"title":"x"}`); w.Code != 429 {
		t.Fatalf("remote over its limit: %d", w.Code)
	}
	if w := e.xreq("POST", "/api/x/v1/notify", loc, `{"title":"x"}`); w.Code != 200 {
		t.Fatalf("local after the machine's burst: %d", w.Code)
	}
	// permission questions: raMaxAsks per machine; this PC's agents still ask
	perm := func(sess string) string {
		return `{"event":"permission","agent":"Claude Code","session":"` + sess + `","tool":"Bash","summary":"make"}`
	}
	for i := range raMaxAsks {
		if w := e.req("POST", "/api/x/v1/agent/hook", raRemote, tok, perm(fmt.Sprint("r", i))); w.Code != 200 {
			t.Fatalf("remote ask %d: %d %s", i, w.Code, w.Body)
		}
	}
	if w := e.req("POST", "/api/x/v1/agent/hook", raRemote, tok, perm("r9")); w.Code != 409 {
		t.Fatalf("remote ask over its cap: %d %s", w.Code, w.Body)
	}
	if w := e.xreq("POST", "/api/x/v1/agent/hook", loc, perm("l1")); w.Code != 200 {
		t.Fatalf("local ask: %d %s", w.Code, w.Body)
	}
}

// Removing a machine ends what it waits on: its long poll returns, its questions expire, its cards go.
func TestRemoteAgentRevokeEndsWaits(t *testing.T) {
	cards := liveCards(t)
	old := raGoneEvery
	raGoneEvery = 20 * time.Millisecond
	t.Cleanup(func() { raGoneEvery = old })
	e, _ := raEnv(t)
	tok, id := raPaired(t, e, false, false)
	var m struct{ ID string }
	w := e.req("POST", "/api/x/v1/agent/messages", raRemote, tok, `{"kind":"question","title":"Merge?","timeout":600}`)
	json.Unmarshal(w.Body.Bytes(), &m)
	e.req("PUT", "/api/x/v1/island/c", raRemote, tok, `{"title":"Remote"}`)
	done := make(chan *httptest.ResponseRecorder, 1)
	start := time.Now()
	go func() { done <- e.req("GET", "/api/x/v1/agent/messages/"+m.ID+"?wait=20", raRemote, tok, "") }()
	time.Sleep(100 * time.Millisecond)
	e.req("DELETE", "/api/agents/remote/"+id, local, testKey, "")
	select {
	case w := <-done:
		if strings.Contains(w.Body.String(), `"state":"open"`) {
			t.Fatalf("poll after revoke: %d %s", w.Code, w.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the long poll kept going after the machine was removed")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("slow")
	}
	for _, c := range cards() {
		if strings.HasPrefix(c.ID, "x:"+id+":") {
			t.Fatalf("card left: %s", c.ID)
		}
	}
	if w := e.req("GET", "/api/agents/remote", local, testKey, ""); strings.Contains(w.Body.String(), id) {
		t.Fatalf("removed machine listed: %s", w.Body)
	}
}
