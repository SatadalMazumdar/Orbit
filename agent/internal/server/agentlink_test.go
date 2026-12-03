// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/platform"
)

// xreq is a request from a program on this PC (no dashboard cookie): tok as the bearer token.
func (e *env) xreq(method, target, tok, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:47800"+target, strings.NewReader(body))
	r.RemoteAddr = local
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(w, r)
	return w
}

func liveCards(t *testing.T) func() []platform.IslandCard {
	t.Helper()
	var mu sync.Mutex
	var cur []platform.IslandCard
	old := islandCardsSet
	islandCardsSet = func(c []platform.IslandCard) { mu.Lock(); cur = c; mu.Unlock() }
	t.Cleanup(func() { islandCardsSet = old })
	return func() []platform.IslandCard { mu.Lock(); defer mu.Unlock(); return cur }
}

type linkAsk struct {
	Request, Poll string
	ExpiresIn     int
}

func askLink(t *testing.T, e *env) linkAsk {
	t.Helper()
	w := e.xreq("POST", "/api/x/v1/connect", "", `{}`, "X-Orbit-Extension", "1")
	if w.Code != 202 {
		t.Fatalf("connect: %d %s", w.Code, w.Body)
	}
	var c linkAsk
	json.Unmarshal(w.Body.Bytes(), &c)
	if len(c.Request) != 16 || c.Poll == "" || c.ExpiresIn != 300 {
		t.Fatalf("connect answer %s", w.Body)
	}
	return c
}

// connectAgent runs the connect flow (Allow in the dashboard) and returns the token of Orbit's MCP server.
func connectAgent(t *testing.T, e *env) string {
	t.Helper()
	c := askLink(t, e)
	if w := e.xreq("GET", "/api/x/v1/connect/"+c.Request, c.Poll, ""); w.Code != 202 || !strings.Contains(w.Body.String(), `"pending"`) {
		t.Fatalf("poll pending: %d %s", w.Code, w.Body)
	}
	if w := e.xreq("GET", "/api/x/v1/connect/"+c.Request, "wrong-poll", ""); w.Code != 404 {
		t.Fatalf("poll with a wrong secret: %d", w.Code)
	}
	if w := e.req("GET", "/api/agentlink", local, testKey, ""); !strings.Contains(w.Body.String(), `"request":"`+c.Request+`"`) {
		t.Fatalf("pending not listed: %s", w.Body)
	}
	if w := e.req("POST", "/api/agentlink/pending/"+c.Request, local, testKey, `{"allow":true}`); w.Code != 200 {
		t.Fatalf("allow: %d %s", w.Code, w.Body)
	}
	w := e.xreq("GET", "/api/x/v1/connect/"+c.Request, c.Poll, "")
	var got struct{ State, ID, Token string }
	json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 200 || got.State != "allowed" || got.ID != linkID || !strings.HasPrefix(got.Token, "orbx_") || len(got.Token) != 48 {
		t.Fatalf("poll allowed: %d %s", w.Code, w.Body)
	}
	if w := e.xreq("GET", "/api/x/v1/connect/"+c.Request, c.Poll, ""); w.Code != 404 {
		t.Fatalf("token handed out twice: %d", w.Code)
	}
	return got.Token
}

func TestAgentLinkConnect(t *testing.T) {
	e := newEnv(t, nil)
	cards := liveCards(t)
	if w := e.xreq("POST", "/api/x/v1/connect", "", `{}`); w.Code != 403 {
		t.Fatalf("without the header: %d", w.Code)
	}
	if w := e.xreq("POST", "/api/x/v1/connect", "", `{}`, "X-Orbit-Extension", "1", "Origin", "https://evil.example"); w.Code != 403 {
		t.Fatalf("from a web page: %d", w.Code)
	}
	if w := e.xreq("POST", "/api/x/v1/connect", "", `{}`, "X-Orbit-Extension", "1", "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Fatalf("cross-site fetch: %d", w.Code)
	}
	// the island card allows or denies right there
	c := askLink(t, e)
	if got := cards(); len(got) != 1 || got[0].ID != linkCard || len(got[0].Buttons) != 2 || got[0].Buttons[0].ID != "allow" {
		t.Fatalf("connect card: %+v", got)
	}
	// a second request replaces the first one
	c2 := askLink(t, e)
	if w := e.xreq("GET", "/api/x/v1/connect/"+c.Request, c.Poll, ""); w.Code != 404 {
		t.Fatalf("replaced request: %d", w.Code)
	}
	if w := e.req("POST", "/api/agentlink/pending/"+c2.Request, local, testKey, `{"allow":false}`); w.Code != 200 {
		t.Fatalf("deny: %d %s", w.Code, w.Body)
	}
	if w := e.xreq("GET", "/api/x/v1/connect/"+c2.Request, c2.Poll, ""); w.Code != 403 || !strings.Contains(w.Body.String(), "denied") {
		t.Fatalf("denied poll: %d %s", w.Code, w.Body)
	}
	if e.cfg.Get().AgentLink != nil {
		t.Fatal("denied but connected")
	}
	if w := e.req("POST", "/api/agentlink/pending/"+c2.Request, local, testKey, `{"allow":true}`); w.Code != 404 {
		t.Fatalf("answered twice: %d", w.Code)
	}

	tok := connectAgent(t, e)
	l := e.cfg.Get().AgentLink
	if l == nil || l.Token != auth.HashToken(tok) || l.AddedAt.IsZero() {
		t.Fatalf("stored: %+v", l)
	}
	// the token is never shown to the dashboard
	if w := e.req("GET", "/api/config", local, testKey, ""); strings.Contains(w.Body.String(), l.Token) {
		t.Fatal("token hash in /api/config")
	}
	if w := e.req("GET", "/api/agentlink", local, testKey, ""); !strings.Contains(w.Body.String(), `"connected":true`) || strings.Contains(w.Body.String(), "pending") {
		t.Fatalf("view: %s", w.Body)
	}
	sleeps := e.sleeps
	if w := e.xreq("GET", "/api/x/v1/me", "orbx_"+strings.Repeat("A", 43), ""); w.Code != 401 || e.sleeps != sleeps+1 {
		t.Fatalf("wrong token: %d", w.Code)
	}
	if w := e.xreq("GET", "/api/x/v1/me", tok, "", "Origin", "https://evil.example"); w.Code != 403 {
		t.Fatalf("token from a web page: %d", w.Code)
	}
	if w := e.xreq("GET", "/api/x/v1/me", tok, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"questions":"auto"`) {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	// connecting again replaces the token
	tok2 := connectAgent(t, e)
	if w := e.xreq("GET", "/api/x/v1/me", tok, ""); w.Code != 401 {
		t.Fatalf("old token after a new one: %d", w.Code)
	}
	// Revoke
	if w := e.req("DELETE", "/api/agentlink", local, testKey, ""); w.Code != 200 {
		t.Fatalf("revoke: %d", w.Code)
	}
	if w := e.xreq("POST", "/api/x/v1/notify", tok2, `{"title":"x"}`); w.Code != 401 {
		t.Fatalf("revoked token: %d", w.Code)
	}
	// the dashboard API is local only: a paired phone can't allow or revoke
	if w := e.xreq("DELETE", "/api/agentlink", "", ""); w.Code == 200 {
		t.Fatalf("revoke without a session: %d", w.Code)
	}
}

func TestAgentLinkNotifyIsland(t *testing.T) {
	e := newEnv(t, nil)
	cards := liveCards(t)
	tok := connectAgent(t, e)
	if w := e.xreq("POST", "/api/x/v1/notify", tok, `{"title":""}`); w.Code != 400 {
		t.Fatalf("no title: %d", w.Code)
	}
	if w := e.xreq("POST", "/api/x/v1/notify", tok, `{"title":"Built","devices":"x"}`); w.Code != 400 {
		t.Fatalf("bad devices: %d", w.Code)
	}
	if w := e.xreq("POST", "/api/x/v1/notify", tok, `{"title":"Built","body":"in 42 s","agent":"Claude Code","devices":"all"}`); w.Code != 200 {
		t.Fatalf("notify: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/notifications", local, testKey, ""); w.Code == 200 && !strings.Contains(w.Body.String(), "x:orbit-mcp") {
		t.Fatalf("feed: %s", w.Body)
	}
	for i := 1; i < linkRateNotify; i++ {
		e.xreq("POST", "/api/x/v1/notify", tok, `{"title":"Again"}`)
	}
	if w := e.xreq("POST", "/api/x/v1/notify", tok, `{"title":"Too many"}`); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("rate limit: %d", w.Code)
	}
	for i, c := range []string{"a", "b", "c", "d"} {
		if w := e.xreq("PUT", "/api/x/v1/island/"+c, tok, `{"title":"Card `+c+`","ttl":60}`); w.Code != 200 {
			t.Fatalf("card %d: %d %s", i, w.Code, w.Body)
		}
	}
	n := 0
	for _, c := range cards() {
		if strings.HasPrefix(c.ID, "x:orbit-mcp:") {
			n++
			if c.ID == "x:orbit-mcp:a" {
				t.Fatal("the oldest card stayed")
			}
		}
	}
	if n != linkMaxCards {
		t.Fatalf("cards: %d %+v", n, cards())
	}
	if w := e.xreq("PUT", "/api/x/v1/island/bad.card", tok, `{"title":"x"}`); w.Code != 400 {
		t.Fatalf("bad card id: %d", w.Code)
	}
	if w := e.xreq("DELETE", "/api/x/v1/island/d", tok, ""); w.Code != 200 {
		t.Fatalf("delete card: %d", w.Code)
	}
	// the removed extension routes are gone
	for _, r := range [][2]string{{"PUT", "/api/x/v1/panel"}, {"PUT", "/api/x/v1/commands"}, {"GET", "/api/x/v1/events"}, {"GET", "/api/x/v1/devices"}, {"GET", "/api/extensions"}} {
		if w := e.xreq(r[0], r[1], tok, `{}`); w.Code < 400 {
			t.Fatalf("%s %s still answers %d", r[0], r[1], w.Code)
		}
	}
}

func TestAgentQuestionsSetting(t *testing.T) {
	e := newEnv(t, nil)
	if w := e.xreq("GET", "/api/x/v1/agent/config", "", ""); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"questions":"auto"}` {
		t.Fatalf("default: %d %s", w.Code, w.Body)
	}
	if w := e.xreq("GET", "/api/x/v1/agent/config", "", "", "Origin", "https://evil.example"); w.Code != 403 {
		t.Fatalf("from a web page: %d", w.Code)
	}
	if w := e.req("PUT", "/api/agent/settings", local, testKey, `{"questions":"forge"}`); w.Code != 400 {
		t.Fatalf("bad value: %d", w.Code)
	}
	if w := e.req("PUT", "/api/agent/settings", local, testKey, `{"questions":"orbit"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"questions":"orbit"`) {
		t.Fatalf("set orbit: %d %s", w.Code, w.Body)
	}
	if e.cfg.Get().Agents.Questions != config.QuestionsOrbit {
		t.Fatal("not stored")
	}
	if w := e.xreq("GET", "/api/x/v1/agent/config", "", ""); !strings.Contains(w.Body.String(), `"orbit"`) {
		t.Fatalf("agent config: %s", w.Body)
	}
	if w := e.req("PUT", "/api/agent/settings", local, testKey, `{"questions":"auto"}`); !strings.Contains(w.Body.String(), `"questions":"auto"`) || e.cfg.Get().Agents.Questions != "" {
		t.Fatalf("set auto: %s", w.Body)
	}
}
