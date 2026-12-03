// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/pushrelay"
)

// fakeAPNs is an HTTP/2 TLS server that checks requests the way APNs does and records them.
type fakeAPNs struct {
	t   *testing.T
	pub *ecdsa.PublicKey
	srv *httptest.Server

	mu     sync.Mutex
	got    []*http.Request
	bodies [][]byte
	jwts   []string
	reply  []func(w http.ResponseWriter) // one-shot answers, then 200
}

func newFakeAPNs(t *testing.T, pub *ecdsa.PublicKey) *fakeAPNs {
	f := &fakeAPNs{t: t, pub: pub}
	f.srv = httptest.NewUnstartedServer(http.HandlerFunc(f.serve))
	f.srv.EnableHTTP2 = true
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPNs) serve(w http.ResponseWriter, r *http.Request) {
	body := new(bytes.Buffer)
	body.ReadFrom(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.ProtoMajor != 2 {
		f.t.Errorf("APNs needs HTTP/2, got %s", r.Proto)
	}
	jwt, ok := strings.CutPrefix(r.Header.Get("authorization"), "bearer ")
	if !ok || !f.validJWT(jwt) {
		w.WriteHeader(403)
		w.Write([]byte(`{"reason":"InvalidProviderToken"}`))
		return
	}
	f.got, f.bodies, f.jwts = append(f.got, r), append(f.bodies, body.Bytes()), append(f.jwts, jwt)
	if len(f.reply) > 0 {
		next := f.reply[0]
		f.reply = f.reply[1:]
		next(w)
		return
	}
	w.Header().Set("apns-id", "11111111-2222-3333-4444-555555555555")
	w.WriteHeader(200)
}

func (f *fakeAPNs) validJWT(jwt string) bool {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return false
	}
	var h struct{ Alg, Kid string }
	var c struct {
		Iss string
		Iat int64
	}
	hb, _ := base64.RawURLEncoding.DecodeString(parts[0])
	cb, _ := base64.RawURLEncoding.DecodeString(parts[1])
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	if json.Unmarshal(hb, &h) != nil || json.Unmarshal(cb, &c) != nil || h.Alg != "ES256" || h.Kid != "KEYID12345" ||
		c.Iss != "TEAMID1234" || c.Iat == 0 || len(sig) != 64 {
		return false
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	return ecdsa.Verify(f.pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}

func (f *fakeAPNs) last() (*http.Request, []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.got) == 0 {
		return nil, nil
	}
	return f.got[len(f.got)-1], f.bodies[len(f.bodies)-1]
}

func (f *fakeAPNs) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.got)
}

type relayEnv struct {
	apns   *fakeAPNs
	relay  *Relay
	url    string
	client *pushrelay.Client
	now    time.Time
}

func newRelayEnv(t *testing.T) *relayEnv {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	// round-trip the key through a .p8 file the way Apple hands it out
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	k, err := LoadP8(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if err != nil {
		t.Fatal(err)
	}
	e := &relayEnv{now: time.Unix(1_800_000_000, 0)}
	e.apns = newFakeAPNs(t, &key.PublicKey)
	a := NewAPNs("TEAMID1234", "KEYID12345", k)
	a.Client.Transport.(*http.Transport).TLSClientConfig.RootCAs = e.apns.srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	a.Prod, a.Sandbox, a.Now = e.apns.srv.URL+"/prod", e.apns.srv.URL+"/sandbox", func() time.Time { return e.now }
	e.relay = &Relay{Topic: "dev.orbit.ios", Sender: a, Path: filepath.Join(t.TempDir(), "relay.json"), Limits: DefaultLimits,
		Now: func() time.Time { return e.now }}
	if err := e.relay.Load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.relay.Close() })
	srv := httptest.NewServer(e.relay)
	t.Cleanup(srv.Close)
	e.url, e.client = srv.URL, &pushrelay.Client{Now: func() time.Time { return e.now }}
	return e
}

const (
	alertTok = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	voipTok  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func TestRelayEndToEnd(t *testing.T) {
	e := newRelayEnv(t)
	ctx := context.Background()
	phoneBox, _ := pushrelay.NewBoxKey()
	pair, _ := pushrelay.NewPairKey()

	// the phone registers its tokens under the pair key; the address is the key's hash
	to, err := e.client.Register(ctx, e.url, pair, pushrelay.Registration{Env: "production", Token: alertTok})
	if err != nil || to != pushrelay.ToOfSeed(pair.Seed()) {
		t.Fatalf("register: %q %v", to, err)
	}

	// the PC seals a question and pushes it
	msg := pushrelay.Message{V: 1, Kind: "question", ID: "m1", PC: "pc1", Title: "Deploy now?", Options: []string{"Yes", "No"}}
	pt, _ := msg.Marshal()
	box, _ := pushrelay.Seal(phoneBox.PublicKey().Bytes(), pushrelay.KindAlert, to, pt)
	res, err := e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: pushrelay.KindAlert, Box: box, Collapse: "m1"})
	if err != nil || res.Sent != "alert" || res.ID == "" {
		t.Fatalf("push: %+v %v", res, err)
	}
	r, body := e.apns.last()
	if r.URL.Path != "/prod/3/device/"+alertTok || r.Header.Get("apns-topic") != "dev.orbit.ios" ||
		r.Header.Get("apns-push-type") != "alert" || r.Header.Get("apns-priority") != "10" ||
		r.Header.Get("apns-collapse-id") != "m1" || r.Header.Get("apns-expiration") != "1800001800" {
		t.Fatalf("APNs request: %s %v", r.URL.Path, r.Header)
	}
	var payload struct {
		Aps map[string]any `json:"aps"`
		O   string         `json:"o"`
		T   string         `json:"t"`
	}
	json.Unmarshal(body, &payload)
	if payload.Aps["mutable-content"] != float64(1) || payload.Aps["interruption-level"] != "time-sensitive" || payload.T != to {
		t.Fatalf("aps: %s", body)
	}
	if strings.Contains(string(body), "Deploy") {
		t.Fatalf("the relay saw the plaintext: %s", body)
	}
	opened, err := pushrelay.Open(phoneBox, pushrelay.KindAlert, payload.T, payload.O)
	if err != nil || !bytes.Equal(opened, pt) {
		t.Fatalf("the phone can't open what APNs got: %v", err)
	}

	// a call without a PushKit token falls back to an alert; with one it is a VoIP push, now or never
	cbox, _ := pushrelay.Seal(phoneBox.PublicKey().Bytes(), pushrelay.KindCall, to, pt)
	if res, err := e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: pushrelay.KindCall, Box: cbox}); err != nil || res.Sent != "alert" {
		t.Fatalf("call without voip: %+v %v", res, err)
	}
	if _, err := e.client.Register(ctx, e.url, pair, pushrelay.Registration{Env: "production", Token: alertTok, VoIPToken: voipTok}); err != nil {
		t.Fatal(err)
	}
	if res, err := e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: pushrelay.KindCall, Box: cbox}); err != nil || res.Sent != "voip" {
		t.Fatalf("call: %+v %v", res, err)
	}
	r, body = e.apns.last()
	if r.URL.Path != "/prod/3/device/"+voipTok || r.Header.Get("apns-topic") != "dev.orbit.ios.voip" ||
		r.Header.Get("apns-push-type") != "voip" || r.Header.Get("apns-expiration") != "0" || strings.Contains(string(body), "aps") {
		t.Fatalf("voip request: %s %v %s", r.URL.Path, r.Header, body)
	}
	// no Live Activity registered
	if _, err := e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: pushrelay.KindUpdate, Box: box}); err == nil {
		t.Fatal("update without an activity token")
	}

	// calls are limited per pair: 3 in a burst (two used), then one every 10 minutes
	if _, err := e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: pushrelay.KindCall, Box: cbox}); err != nil {
		t.Fatal(err)
	}
	_, err = e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: pushrelay.KindCall, Box: cbox})
	var re *pushrelay.Error
	if !asRelayErr(err, &re) || re.Status != 429 || re.RetryAfter < 9*time.Minute || !pushrelay.Retryable(err) {
		t.Fatalf("4th call: %v", err)
	}
	e.now = e.now.Add(10 * time.Minute)
	if _, err := e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: pushrelay.KindCall, Box: cbox}); err != nil {
		t.Fatalf("after 10 min: %v", err)
	}

	// the registration survives a restart (saves are batched; Flush writes now)
	if err := e.relay.Flush(); err != nil {
		t.Fatal(err)
	}
	again := &Relay{Path: e.relay.Path}
	if err := again.Load(); err != nil || again.devices[to] == nil || again.devices[to].VoIPToken != voipTok {
		t.Fatalf("reload: %v %+v", err, again.devices)
	}

	// APNs drops the PushKit token: only that token goes, and the call is sent as an alert at once
	e.now = e.now.Add(10 * time.Minute)
	e.apns.mu.Lock()
	e.apns.reply = append(e.apns.reply, func(w http.ResponseWriter) {
		w.WriteHeader(410)
		w.Write([]byte(`{"reason":"Unregistered"}`))
	})
	e.apns.mu.Unlock()
	if res, err := e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: pushrelay.KindCall, Box: cbox}); err != nil || res.Sent != "alert" {
		t.Fatalf("dead voip token: %+v %v", res, err)
	}
	if d := e.relay.devices[to]; d == nil || d.VoIPToken != "" || d.Token != alertTok {
		t.Fatalf("after a dead voip token: %+v", d)
	}

	// APNs says the app is gone: the relay forgets the pair and the PC hears 410
	e.apns.mu.Lock()
	e.apns.reply = append(e.apns.reply, func(w http.ResponseWriter) {
		w.WriteHeader(410)
		w.Write([]byte(`{"reason":"Unregistered","timestamp":1800000000000}`))
	})
	e.apns.mu.Unlock()
	if _, err := e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: pushrelay.KindAlert, Box: box}); !pushrelay.Gone(err) {
		t.Fatalf("unregistered: %v", err)
	}
	n := e.apns.count()
	if _, err := e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: pushrelay.KindAlert, Box: box}); !pushrelay.Gone(err) || e.apns.count() != n {
		t.Fatalf("after unregistered: %v", err)
	}
}

func asRelayErr(err error, out **pushrelay.Error) bool {
	e, ok := err.(*pushrelay.Error)
	*out = e
	return ok
}

func TestRelayRefuses(t *testing.T) {
	e := newRelayEnv(t)
	ctx := context.Background()
	pair, _ := pushrelay.NewPairKey()
	if _, err := e.client.Register(ctx, e.url, pair, pushrelay.Registration{Env: "production", Token: alertTok}); err != nil {
		t.Fatal(err)
	}
	box, _ := pushrelay.Seal(testBoxPub(), pushrelay.KindAlert, "x", []byte("x"))
	to := pushrelay.ToOfSeed(pair.Seed())
	post := func(path string, body []byte, sign func(*http.Request)) (int, string) {
		req, _ := http.NewRequest("POST", e.url+path, bytes.NewReader(body))
		if sign != nil {
			sign(req)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b := new(bytes.Buffer)
		b.ReadFrom(resp.Body)
		return resp.StatusCode, b.String()
	}
	body, _ := json.Marshal(pushrelay.PushRequest{To: to, Kind: "alert", Box: box})
	var first http.Header
	signed := func(r *http.Request) { pushrelay.Sign(r, pair, body, e.now); first = r.Header.Clone() }
	replayed := func(r *http.Request) { r.Header = first.Clone() } // the same request, captured and sent again
	if code, b := post("/v1/push", body, nil); code != 401 {
		t.Fatalf("unsigned: %d %s", code, b)
	}
	other, _ := pushrelay.NewPairKey() // another pair's key can't push to this address
	if code, _ := post("/v1/push", body, func(r *http.Request) { pushrelay.Sign(r, other, body, e.now) }); code != 401 {
		t.Fatalf("other key: %d", code)
	}
	if code, b := post("/v1/push", body, signed); code != 200 {
		t.Fatalf("signed: %d %s", code, b)
	}
	if code, b := post("/v1/push", body, replayed); code != 401 || !strings.Contains(b, "replayed") {
		t.Fatalf("replay: %d %s", code, b)
	}
	if code, _ := post("/v1/push", body, func(r *http.Request) { pushrelay.Sign(r, pair, body, e.now.Add(-10*time.Minute)) }); code != 401 {
		t.Fatalf("stale: %d", code)
	}
	for _, bad := range []pushrelay.PushRequest{
		{To: to, Kind: "page", Box: box},
		{To: to, Kind: "alert", Box: box, Priority: "urgent"},
		{To: to, Kind: "alert", Box: strings.Repeat("A", pushrelay.MaxBox()+1)},
		{To: to, Kind: "alert", Box: box, Collapse: strings.Repeat("c", 65)},
		{To: to, Kind: "alert"},
	} {
		b, _ := json.Marshal(bad)
		if code, _ := post("/v1/push", b, func(r *http.Request) { pushrelay.Sign(r, pair, b, e.now) }); code != 400 {
			t.Fatalf("%+v: %d", bad, code)
		}
	}
	gone, _ := json.Marshal(pushrelay.PushRequest{To: "nobody", Kind: "alert", Box: box})
	if code, _ := post("/v1/push", gone, func(r *http.Request) { pushrelay.Sign(r, pair, gone, e.now) }); code != 410 {
		t.Fatalf("unknown address: %d", code)
	}
	// registration needs a signature by the key it registers, and hex tokens
	if _, err := e.client.Register(ctx, e.url, pair, pushrelay.Registration{Env: "production", Token: "not-hex"}); err == nil {
		t.Fatal("bad token accepted")
	}
	if _, err := e.client.Register(ctx, e.url, pair, pushrelay.Registration{Env: "staging", Token: alertTok}); err == nil {
		t.Fatal("bad env accepted")
	}
	reg, _ := json.Marshal(pushrelay.Registration{Key: base64.RawURLEncoding.EncodeToString(pair.Public().(ed25519.PublicKey)),
		Env: "production", Token: voipTok})
	req, _ := http.NewRequest("PUT", e.url+"/v1/devices", bytes.NewReader(reg))
	pushrelay.Sign(req, other, reg, e.now) // someone else trying to point this pair at their phone
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 401 {
		t.Fatalf("hijack: %d", resp.StatusCode)
	}
	// unregister: only with the pair's key
	if err := e.client.Unregister(ctx, e.url, other); !pushrelay.Gone(err) {
		t.Fatalf("other key's address: %v", err)
	}
	if err := e.client.Unregister(ctx, e.url, pair); err != nil {
		t.Fatal(err)
	}
	if _, err := e.client.Push(ctx, e.url, pair, pushrelay.PushRequest{Kind: "alert", Box: box}); !pushrelay.Gone(err) {
		t.Fatalf("after unregister: %v", err)
	}
}

func TestRelayLimitsPerPhone(t *testing.T) {
	e := newRelayEnv(t)
	ctx := context.Background()
	push := func(k ed25519.PrivateKey) error {
		box, _ := pushrelay.Seal(testBoxPub(), pushrelay.KindAlert, pushrelay.To(k.Public().(ed25519.PublicKey)), []byte("x"))
		_, err := e.client.Push(ctx, e.url, k, pushrelay.PushRequest{Kind: "alert", Box: box, Priority: "normal"})
		return err
	}
	// new pairs for one phone: 4 at once, then one every 15 minutes
	var keys []ed25519.PrivateKey
	for i := range maxPerToken + 1 {
		k, _ := pushrelay.NewPairKey()
		_, err := e.client.Register(ctx, e.url, k, pushrelay.Registration{Env: "sandbox", Token: alertTok})
		if i == 4 {
			var re *pushrelay.Error
			if !asRelayErr(err, &re) || re.Status != 429 {
				t.Fatalf("5th new pair at once: %v", err)
			}
		}
		if i >= 4 {
			e.now = e.now.Add(15 * time.Minute)
			_, err = e.client.Register(ctx, e.url, k, pushrelay.Registration{Env: "sandbox", Token: alertTok})
		}
		if err != nil {
			t.Fatalf("pair %d: %v", i, err)
		}
		keys = append(keys, k)
		if i == maxPerToken-1 { // all 8 in: the first pair is used now, so it isn't the least used
			if err := push(keys[0]); err != nil {
				t.Fatal(err)
			}
		}
	}
	// the 9th pushed out one of the oldest unused pairs (2nd to 4th); the answer looked the same
	if len(e.relay.byToken[alertTok]) != maxPerToken || len(e.relay.devices) != maxPerToken {
		t.Fatalf("pairs: %d", len(e.relay.byToken[alertTok]))
	}
	gone := -1
	for i, k := range keys {
		if e.relay.devices[pushrelay.To(k.Public().(ed25519.PublicKey))] == nil {
			gone = i
		}
	}
	if gone < 1 || gone > 3 {
		t.Fatalf("evicted pair %d", gone)
	}
	if err := push(keys[gone]); !pushrelay.Gone(err) {
		t.Fatalf("evicted pair: %v", err)
	}
	live := slices.Delete(slices.Clone(keys), gone, gone+1)
	// the per-phone bucket is shared by all its pairs (40 in a burst)
	sent := 0
	for i := range 60 {
		if push(live[i%len(live)]) == nil {
			sent++
		}
	}
	if sent != DefaultLimits.TokenBurst {
		t.Fatalf("sent %d, want %d", sent, DefaultLimits.TokenBurst)
	}
	r, _ := e.apns.last()
	if !strings.HasPrefix(r.URL.Path, "/sandbox/") || r.Header.Get("apns-priority") != "5" {
		t.Fatalf("sandbox / normal priority: %s %v", r.URL.Path, r.Header)
	}
}

func TestRelayCheapChecksFirst(t *testing.T) {
	e := newRelayEnv(t)
	e.relay.Limits.IPBurst = 5
	// unsigned garbage is cut off by the address's bucket before any signature is checked
	codes := map[int]int{}
	for range 8 {
		resp, err := http.Post(e.url+"/v1/push", "application/json", strings.NewReader(`{"to":"x","kind":"alert","ciphertext":"AA"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		codes[resp.StatusCode]++
	}
	if codes[429] != 3 {
		t.Fatalf("codes %v", codes)
	}
	// a refused request doesn't fill the replay cache
	if len(e.relay.replay) != 0 {
		t.Fatalf("replay cache: %d", len(e.relay.replay))
	}
}

func TestRelayRestartRefusesOldSignatures(t *testing.T) {
	e := newRelayEnv(t)
	ctx := context.Background()
	pair, _ := pushrelay.NewPairKey()
	if _, err := e.client.Register(ctx, e.url, pair, pushrelay.Registration{Env: "production", Token: alertTok}); err != nil {
		t.Fatal(err)
	}
	e.relay.Flush()
	to := pushrelay.To(pair.Public().(ed25519.PublicKey))
	box, _ := pushrelay.Seal(testBoxPub(), pushrelay.KindAlert, to, []byte("x"))
	body, _ := json.Marshal(pushrelay.PushRequest{To: to, Kind: "alert", Box: box, TTL: math.MaxInt})
	req, _ := http.NewRequest("POST", e.url+"/v1/push", bytes.NewReader(body))
	pushrelay.Sign(req, pair, body, e.now)
	captured := req.Header.Clone()
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 200 {
		t.Fatalf("push: %d", resp.StatusCode)
	}
	// a huge ttl is clamped to a day
	if r, _ := e.apns.last(); r.Header.Get("apns-expiration") != strconv.FormatInt(e.now.Add(24*time.Hour).Unix(), 10) {
		t.Fatalf("expiration %s", r.Header.Get("apns-expiration"))
	}
	// the relay restarts a minute later with an empty replay cache: the captured request is still within the 5
	// minutes, but it was signed before the start
	e.now = e.now.Add(time.Minute)
	restarted := &Relay{Topic: "dev.orbit.ios", Sender: e.relay.Sender, Path: e.relay.Path, Limits: DefaultLimits,
		Now: func() time.Time { return e.now }}
	if err := restarted.Load(); err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	srv := httptest.NewServer(restarted)
	defer srv.Close()
	again, _ := http.NewRequest("POST", srv.URL+"/v1/push", bytes.NewReader(body))
	again.Header = captured
	resp, _ := http.DefaultClient.Do(again)
	if resp.StatusCode != 401 {
		t.Fatalf("replay after restart: %d", resp.StatusCode)
	}
	// a fresh request goes through
	if _, err := e.client.Push(ctx, srv.URL, pair, pushrelay.PushRequest{Kind: "alert", Box: box}); err != nil {
		t.Fatal(err)
	}
	// APNs refusing for another reason is final (not retried by the PC)
	e.apns.mu.Lock()
	e.apns.reply = append(e.apns.reply, func(w http.ResponseWriter) {
		w.WriteHeader(400)
		w.Write([]byte(`{"reason":"BadTopic"}`))
	})
	e.apns.mu.Unlock()
	_, err := e.client.Push(ctx, srv.URL, pair, pushrelay.PushRequest{Kind: "alert", Box: box})
	var re *pushrelay.Error
	if !asRelayErr(err, &re) || re.Status != 422 || pushrelay.Retryable(err) || pushrelay.Gone(err) {
		t.Fatalf("bad topic: %v", err)
	}
}

func TestAPNsRenewsExpiredToken(t *testing.T) {
	e := newRelayEnv(t)
	e.apns.reply = append(e.apns.reply, func(w http.ResponseWriter) {
		w.WriteHeader(403)
		w.Write([]byte(`{"reason":"ExpiredProviderToken"}`))
	})
	a := e.relay.Sender.(*APNs)
	first, _ := a.token("")
	e.now = e.now.Add(time.Second) // a new token differs by its iat
	res, err := a.Send(context.Background(), Notification{Token: alertTok, Topic: "dev.orbit.ios", PushType: "alert", Priority: 10, Payload: []byte(`{}`)})
	if err != nil || res.Status != 200 || e.apns.count() != 2 || e.apns.jwts[1] == first {
		t.Fatalf("%+v %v %d", res, err, e.apns.count())
	}
	// many requests rejected with the same token make one new token between them
	renewed := e.apns.jwts[1]
	e.now = e.now.Add(time.Second)
	if again, _ := a.token(first); again != renewed {
		t.Fatal("renewed twice for the same rejected token")
	}
	// a token is reused for 40 minutes, then renewed
	tok, _ := a.token("")
	e.now = e.now.Add(39 * time.Minute)
	if again, _ := a.token(""); again != tok {
		t.Fatal("renewed too early")
	}
	e.now = e.now.Add(2 * time.Minute)
	if again, _ := a.token(""); again == tok {
		t.Fatal("not renewed after 40 minutes")
	}
}

func TestCheckKeyFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "AuthKey.p8")
	os.WriteFile(p, []byte("x"), 0o644)
	if err := CheckKeyFile(p); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("world-readable key: %v", err)
	}
	os.Chmod(p, 0o600)
	if err := CheckKeyFile(p); err != nil {
		t.Fatal(err)
	}
}

func testBoxPub() []byte {
	k, _ := pushrelay.NewBoxKey()
	return k.PublicKey().Bytes()
}
