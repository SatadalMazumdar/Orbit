// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"orbit/internal/audio"
	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
	"orbit/internal/registry"
)

// fakeMedia replaces the platform media session and audio outputs for one test.
type fakeMedia struct {
	info    *platform.MediaInfo
	err     error
	keys    []string // artKey of every read
	actions []string
	doErr   error
	outs    []audio.Output
	set     []string
}

func useFakeMedia(t *testing.T, f *fakeMedia) {
	t.Helper()
	oldNow, oldDo, oldOuts, oldSet, oldName := mediaNow, mediaDo, audioOutputs, audioSetOutput, audioOutputName
	mediaNow = func(key string) (*platform.MediaInfo, error) {
		f.keys = append(f.keys, key)
		if f.info == nil || f.err != nil {
			return nil, f.err
		}
		c := *f.info
		if c.Key() != key {
			c.ArtRead = true
		} else {
			c.Art = ""
		}
		return &c, nil
	}
	mediaDo = func(action string, pos time.Duration) error {
		f.actions = append(f.actions, action+"@"+pos.String())
		return f.doErr
	}
	audioOutputs = func() ([]audio.Output, error) { return f.outs, nil }
	audioSetOutput = func(id string) error { f.set = append(f.set, id); return nil }
	audioOutputName = func() string { return "Speakers (Realtek(R) Audio)" }
	t.Cleanup(func() {
		mediaNow, mediaDo, audioOutputs, audioSetOutput, audioOutputName = oldNow, oldDo, oldOuts, oldSet, oldName
	})
}

func TestMediaJSON(t *testing.T) {
	at := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	b, _ := json.Marshal(model.Status{ID: "x", Actions: []string{}, Media: &model.Media{App: "Spotify", Title: "Song", State: "playing",
		PositionMs: 61000, DurationMs: 215000, At: at, CanNext: true, CanSeek: true, Output: "Headphones"}})
	want := `"media":{"app":"Spotify","title":"Song","state":"playing","positionMs":61000,"durationMs":215000,` +
		`"at":"2026-11-02T10:00:00Z","canPrev":false,"canNext":true,"canSeek":true,"output":"Headphones"}`
	if !strings.Contains(string(b), want) {
		t.Fatalf("status JSON:\n%s\nwant %s", b, want)
	}
	if b, _ := json.Marshal(model.Device{}); strings.Contains(string(b), "media") {
		t.Fatalf("media not omitted: %s", b)
	}
	c := (&model.Media{Title: "a‮\nb", State: "weird", PositionMs: 9e9, DurationMs: 1000, CanSeek: true,
		Art: `data:image/svg+xml;base64,PHN2Zz4=`}).Clean()
	if c.Title != "a b" || c.State != "paused" || c.PositionMs != 1000 || !c.CanSeek || c.Art != "" {
		t.Fatalf("clean: %+v", c)
	}
	if c := (&model.Media{Art: "data:image/jpeg;base64,/9j/", State: "playing"}).Clean(); c.Art == "" || c.CanSeek {
		t.Fatalf("clean keeps jpeg art, no seek without duration: %+v", c)
	}
	var req model.MediaRequest
	if json.Unmarshal([]byte(`{"action":"seek","positionMs":5000}`), &req) != nil || req.PositionMs == nil || *req.PositionMs != 5000 {
		t.Fatalf("request: %+v", req)
	}
}

func TestMediaStatusCache(t *testing.T) {
	now := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	f := &fakeMedia{info: &platform.MediaInfo{AUMID: "Spotify.exe", App: "Spotify", Title: "Song", Artist: "A", State: model.MediaPlaying,
		Position: 10 * time.Second, Duration: time.Minute, At: now.Add(-2 * time.Second), CanSeek: true, CanNext: true,
		Art: "data:image/jpeg;base64,AAAA"}}
	useFakeMedia(t, f)
	e := newEnv(t, func(o *Options, _ *registry.Options) { o.Now = func() time.Time { return now } })
	status := func() *model.Media {
		var st model.Status
		w := e.req("GET", "/api/status", tsPeer, testKey, "")
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil {
			t.Fatalf("status: %d %s", w.Code, w.Body)
		}
		return st.Media
	}
	m := status()
	if m == nil || m.PositionMs != 12000 || !m.At.Equal(now) || m.Art == "" || m.Output != "Speakers (Realtek(R) Audio)" || !m.CanSeek {
		t.Fatalf("media: %+v", m)
	}
	status()
	if len(f.keys) != 1 || f.keys[0] != "" {
		t.Fatalf("read again within 2 s: %q", f.keys)
	}
	now = now.Add(3 * time.Second)
	if m := status(); m == nil || m.Art == "" || m.PositionMs != 15000 { // art from the cache, position moved on
		t.Fatalf("second read: %+v", m)
	}
	if len(f.keys) != 2 || f.keys[1] != f.info.Key() {
		t.Fatalf("art requested again for the same track: %q", f.keys)
	}
	if d, _ := e.reg.Device("self1"); d.Media == nil || d.Media.Title != "Song" {
		t.Fatalf("devices row: %+v", d.Media)
	}
	f.info = nil
	now = now.Add(3 * time.Second)
	if m := status(); m != nil {
		t.Fatalf("nothing playing: %+v", m)
	}
}

func TestMediaControlRoutes(t *testing.T) {
	f := &fakeMedia{outs: []audio.Output{{ID: "{0.0.0}.{spk}", Name: "Speakers", Default: true}, {ID: "{0.0.0}.{hp}", Name: "Headphones"}}}
	useFakeMedia(t, f)
	e := newEnv(t, nil)
	for _, c := range []struct {
		body string
		code int
	}{
		{`{"action":"play_pause"}`, 200},
		{`{"action":"seek","positionMs":42000}`, 200},
		{`{"action":"seek"}`, 400},
		{`{"action":"volume","value":3}`, 400}, // phone-only
		{`{"action":"shutdown"}`, 400},
	} {
		if w := e.req("POST", "/api/media", tsPeer, testKey, c.body); w.Code != c.code {
			t.Errorf("%s: %d %s", c.body, w.Code, w.Body)
		}
	}
	if !slices.Equal(f.actions, []string{"play_pause@0s", "seek@42s"}) {
		t.Fatalf("actions: %q", f.actions)
	}
	f.doErr = platform.ErrNoMedia
	if w := e.req("POST", "/api/media", local, "session", `{"action":"next"}`); w.Code != 409 {
		t.Fatalf("nothing playing: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/devices/self1/media", local, "session", `{"action":"next"}`); w.Code != 409 {
		t.Fatalf("self via device route: %d %s", w.Code, w.Body)
	}

	// outputs: perm media, enumerated ids only
	w := e.req("GET", "/api/audio/outputs", tsPeer, testKey, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `{"id":"{0.0.0}.{spk}","name":"Speakers","default":true}`) {
		t.Fatalf("outputs: %d %s", w.Code, w.Body)
	}
	if w := e.req("PUT", "/api/audio/output", tsPeer, testKey, `{"id":"{0.0.0}.{other}"}`); w.Code != 400 {
		t.Fatalf("unknown id: %d", w.Code)
	}
	if w := e.req("PUT", "/api/audio/output", tsPeer, testKey, `{"id":"{0.0.0}.{hp}"}`); w.Code != 200 || !slices.Equal(f.set, []string{"{0.0.0}.{hp}"}) {
		t.Fatalf("switch: %d %v", w.Code, f.set)
	}
	if w := e.req("PUT", "/api/devices/self1/audio/output", local, "session", `{"id":"{0.0.0}.{spk}"}`); w.Code != 200 || len(f.set) != 2 {
		t.Fatalf("switch via device route: %d %v", w.Code, f.set)
	}
	e.setPerm("peer1", auth.PermMedia, auth.Deny)
	for _, r := range [][3]string{{"POST", "/api/media", `{"action":"play_pause"}`}, {"GET", "/api/audio/outputs", ""},
		{"PUT", "/api/audio/output", `{"id":"{0.0.0}.{hp}"}`}} {
		if w := e.req(r[0], r[1], tsPeer, testKey, r[2]); w.Code != 403 {
			t.Errorf("%s %s without perm media: %d", r[0], r[1], w.Code)
		}
	}
	if len(f.actions) != 4 || len(f.set) != 2 {
		t.Fatalf("ran without permission: %q %q", f.actions, f.set)
	}
	// the device routes for this PC are the dashboard's
	if w := e.req("GET", "/api/devices/self1/audio/outputs", tsPeer, testKey, ""); w.Code != 403 {
		t.Fatalf("device outputs from a peer: %d", w.Code)
	}
}

// phoneMedia posts a phone report with media.
func phoneMedia(t *testing.T, e *env, id string, m *model.Media) {
	t.Helper()
	ip, tok := e.phoneAuth(t, id)
	b, _ := json.Marshal(model.Report{ID: id, Name: "Phone " + id, Kind: "phone", Media: m})
	if w := e.req("POST", "/api/report", ip+":1", tok, string(b)); w.Code != 200 {
		t.Fatalf("report: %d %s", w.Code, w.Body)
	}
}

func TestPhoneMediaControl(t *testing.T) {
	e := newEnv(t, nil)
	phoneMedia(t, e, "ph1", &model.Media{App: "Spotify", Title: "Song", State: "playing", DurationMs: 1000, CanSeek: true})
	e.phone(t, "ph2") // nothing playing

	w := e.req("POST", "/api/devices/ph1/media", local, "session", `{"action":"seek","positionMs":500}`)
	if w.Code != 200 {
		t.Fatalf("local → phone: %d %s", w.Code, w.Body)
	}
	msgs := e.inbox(t, "ph1")
	var b model.MediaRequest
	if len(msgs) != 1 || msgs[0].Type != model.MsgMediaControl || msgs[0].From != "self1" || msgs[0].Origin != model.OriginLocal ||
		json.Unmarshal(msgs[0].Body, &b) != nil || b.Action != "seek" || b.PositionMs == nil || *b.PositionMs != 500 {
		t.Fatalf("inbox: %+v", msgs)
	}
	// another paired phone may control it (the phone app's player for the other phone)
	if w := e.asPhone(t, "ph2", "POST", "/api/devices/ph1/media", `{"action":"output_picker"}`); w.Code != 200 {
		t.Fatalf("phone → phone: %d %s", w.Code, w.Body)
	}
	if msgs := e.inbox(t, "ph1"); len(msgs) != 1 || msgs[0].Origin != model.OriginRemote || !strings.Contains(string(msgs[0].Body), "output_picker") {
		t.Fatalf("phone → phone inbox: %+v", msgs)
	}
	// a paired PC may not; nor may a phone use the route for an agent
	if w := e.req("POST", "/api/devices/ph1/media", tsPeer, testKey, `{"action":"next"}`); w.Code != 403 {
		t.Fatalf("PC → phone: %d", w.Code)
	}
	if w := e.asPhone(t, "ph2", "POST", "/api/devices/self1/media", `{"action":"next"}`); w.Code != 403 {
		t.Fatalf("phone → this PC via device route: %d", w.Code)
	}
	e.setPerm("ph2", auth.PermMedia, auth.Deny)
	if w := e.asPhone(t, "ph2", "POST", "/api/devices/ph1/media", `{"action":"next"}`); w.Code != 403 {
		t.Fatalf("phone without perm media: %d", w.Code)
	}
	// volume works without media; other actions need something playing
	if w := e.req("POST", "/api/devices/ph2/media", local, "session", `{"action":"next"}`); w.Code != 409 {
		t.Fatalf("nothing playing: %d", w.Code)
	}
	for body, code := range map[string]int{`{"action":"volume","value":30}`: 200, `{"action":"volume","value":300}`: 400, `{"action":"volume"}`: 400} {
		if w := e.req("POST", "/api/devices/ph2/media", local, "session", body); w.Code != code {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
	if msgs := e.inbox(t, "ph2"); len(msgs) != 1 || !strings.Contains(string(msgs[0].Body), `"value":30`) {
		t.Fatalf("volume inbox: %+v", msgs)
	}
	// a phone may post media_control itself only with perm media
	m := model.Msg{ID: "m1", Type: model.MsgMediaControl, To: "ph1", Body: body(model.MediaRequest{Action: "next"})}
	raw, _ := json.Marshal(m)
	if w := e.asPhone(t, "ph2", "POST", "/api/msg", string(raw)); w.Code != 403 {
		t.Fatalf("msg without perm media: %d", w.Code)
	}
}

func TestPhoneMediaArt(t *testing.T) {
	e := newEnv(t, nil)
	art := "data:image/jpeg;base64,/9j/AAAA"
	media := func() *model.Media { d, _ := e.reg.Device("ph1"); return d.Media }
	phoneMedia(t, e, "ph1", &model.Media{App: "Spotify", Title: "One", State: "playing", Art: art})
	if m := media(); m == nil || m.Art != art {
		t.Fatalf("art: %+v", m)
	}
	phoneMedia(t, e, "ph1", &model.Media{App: "Spotify", Title: "One", State: "paused"}) // art omitted = unchanged
	if m := media(); m == nil || m.Art != art || m.State != "paused" {
		t.Fatalf("art kept: %+v", m)
	}
	phoneMedia(t, e, "ph1", &model.Media{App: "Spotify", Title: "Two", State: "playing"}) // new track, no art
	if m := media(); m == nil || m.Art != "" || m.Title != "Two" {
		t.Fatalf("old art shown for a new track: %+v", m)
	}
	phoneMedia(t, e, "ph1", nil)
	if m := media(); m != nil {
		t.Fatalf("stopped: %+v", m)
	}
}

func TestAgentMediaRelay(t *testing.T) {
	const out = "out-token-for-lap1-0123456789abcdefghijkl"
	var got []string
	port, auths := fakeRemote(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ping":
			json.NewEncoder(w).Encode(model.Ping{App: "orbit", ID: "lap1", Name: "Laptop"})
		case "/api/status":
			json.NewEncoder(w).Encode(model.Status{ID: "lap1", Name: "Laptop", Actions: []string{},
				Media: &model.Media{App: "Edge", Title: "Video", State: "paused", Art: "data:image/png;base64,iVBOR"}})
		case "/api/media", "/api/audio/output":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			got = append(got, r.Method+" "+r.URL.Path+" "+toStr(b["action"])+toStr(b["id"]))
			w.Write([]byte(`{"ok":true}`))
		case "/api/audio/outputs":
			w.Write([]byte(`{"outputs":[{"id":"a","name":"Speakers","default":true}]}`))
		}
	})
	e := newEnv(t, onTailnet(port))
	e.pairAgent(t, "lap1", "127.0.0.1", port, out)
	e.reg.RefreshNow(context.Background())
	if d, ok := e.reg.Device("lap1"); !ok || d.Media == nil || d.Media.Title != "Video" || d.Media.Art == "" {
		t.Fatalf("agent media in devices: %+v", d.Media)
	}
	if w := e.req("POST", "/api/devices/lap1/media", local, "session", `{"action":"next"}`); w.Code != 200 {
		t.Fatalf("relay: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/devices/lap1/audio/outputs", local, "session", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"Speakers"`) {
		t.Fatalf("relay outputs: %d %s", w.Code, w.Body)
	}
	if w := e.req("PUT", "/api/devices/lap1/audio/output", local, "session", `{"id":"a"}`); w.Code != 200 {
		t.Fatalf("relay output: %d %s", w.Code, w.Body)
	}
	if !slices.Equal(got, []string{"POST /api/media next", "PUT /api/audio/output a"}) {
		t.Fatalf("relayed: %q", got)
	}
	for _, a := range auths() {
		if !strings.HasSuffix(a, " Bearer "+out) && !strings.HasPrefix(a, "/api/ping ") {
			t.Errorf("request without the agent's token: %q", a)
		}
	}
	// relaying to an agent is the local dashboard's
	if w := e.req("POST", "/api/devices/lap1/media", tsPeer, testKey, `{"action":"next"}`); w.Code != 403 {
		t.Fatalf("relay from a peer: %d", w.Code)
	}
	if w := e.req("POST", "/api/devices/m:1/media", local, "session", `{"action":"next"}`); w.Code != 400 {
		t.Fatalf("manual device: %d", w.Code)
	}
}

func toStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func TestMediaDemo(t *testing.T) {
	d := newEnv(t, func(o *Options, r *registry.Options) {
		o.Demo, r.Demo = true, true
		r.Config = config.Memory(registry.DemoConfig())
		o.Config = r.Config
		r.Actions = func() []string { return SupportedActions(r.Config.Get(), true, false) }
	})
	var res model.DevicesResponse
	w := d.req("GET", "/api/devices", local, "session", "")
	if json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("devices: %s", w.Body)
	}
	playing := map[string]string{}
	for _, dv := range res.Devices {
		if dv.Media != nil {
			playing[dv.Name] = dv.Media.State
			if !strings.HasPrefix(dv.Media.Art, "data:image/jpeg;base64,") || len(dv.Media.Art) > platform.ArtBytes {
				t.Errorf("%s art: %.40s (%d)", dv.Name, dv.Media.Art, len(dv.Media.Art))
			}
		}
	}
	if playing["Desk PC"] != "playing" || playing["Laptop"] != "paused" || playing["Pixel 8"] != "playing" || len(playing) != 3 {
		t.Fatalf("demo media: %v", playing)
	}
	if w := d.req("POST", "/api/media", local, "session", `{"action":"play_pause"}`); w.Code != 200 {
		t.Fatalf("demo control: %d", w.Code)
	}
	if m := d.srv.nowPlaying(); m == nil || m.State != "paused" {
		t.Fatalf("demo paused: %+v", m)
	}
	d.req("POST", "/api/media", local, "session", `{"action":"next"}`)
	if m := d.srv.nowPlaying(); m == nil || m.Title != "Nightcall" || m.PositionMs != 0 {
		t.Fatalf("demo next: %+v", m)
	}
	var outs outputsResponse
	w = d.req("GET", "/api/audio/outputs", local, "session", "")
	if json.Unmarshal(w.Body.Bytes(), &outs) != nil || len(outs.Outputs) != 3 {
		t.Fatalf("demo outputs: %s", w.Body)
	}
	if w := d.req("PUT", "/api/audio/output", local, "session", `{"id":"demo:hp"}`); w.Code != 200 {
		t.Fatalf("demo switch: %d", w.Code)
	}
	if m := d.srv.nowPlaying(); m.Output != "Headphones (WH-1000XM5)" {
		t.Fatalf("demo output: %q", m.Output)
	}
	for _, id := range []string{"5e6f7a8b9c0d1e2f", "android-3f2a9c71d0e4b5a6"} {
		if w := d.req("POST", "/api/devices/"+id+"/media", local, "session", `{"action":"next"}`); w.Code != 200 {
			t.Fatalf("demo %s: %d %s", id, w.Code, w.Body)
		}
	}
}
