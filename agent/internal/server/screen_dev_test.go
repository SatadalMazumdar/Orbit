// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"orbit/internal/audio"
	"orbit/internal/auth"
	"orbit/internal/platform"
)

func TestParseEventsDevKeys(t *testing.T) {
	var raw []rawEvent
	json.Unmarshal([]byte(`[{"t":"keydown","k":"ctrl"},{"t":"keyup","k":"ctrl"},{"t":"key","k":"ctrl+/"},
		{"t":"key","k":"ctrl+backquote"},{"t":"paste","s":"a\nb"}]`), &raw)
	got, err := parseEvents(raw)
	want := []platform.InputEvent{{Kind: "keydown", Keys: []platform.Key{{VK: 0x11}}}, {Kind: "keyup", Keys: []platform.Key{{VK: 0x11}}},
		{Kind: "key", Keys: []platform.Key{{VK: 0x11}, {VK: 0xBF}}}, {Kind: "key", Keys: []platform.Key{{VK: 0x11}, {VK: 0xC0}}},
		{Kind: "paste", Text: "a\nb"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("parseEvents = %+v, %v", got, err)
	}
	json.Unmarshal([]byte(`[{"t":"paste","s":""}]`), &raw)
	if _, err := parseEvents(raw); err == nil {
		t.Error("empty paste accepted")
	}
}

// controlSession starts a control session for the phone with an open stream; end cancels the stream.
func controlSession(t *testing.T, f *feat) (tok string, end func(), done chan *httptest.ResponseRecorder) {
	t.Helper()
	stubConsent(t, true)
	w := as(phonePeer, f.srv.screenSession, "POST", "/api/screen/session", `{"monitor":0,"control":true}`, nil)
	var out struct{ Session string }
	json.Unmarshal(w.Body.Bytes(), &out)
	if out.Session == "" {
		t.Fatalf("session: %d %s", w.Code, w.Body)
	}
	cancel, done := openStream(f, phonePeer, out.Session)
	waitUntil(t, func() bool { return f.streaming(out.Session) })
	return out.Session, cancel, done
}

func TestScreenPasteAndHeldKeys(t *testing.T) {
	stubBanner(t)
	fs := &fakeScreen{}
	f := newFeat(t, func(o *Options) { o.Screen = fs })
	tok, end, done := controlSession(t, f)
	code := "func main() {\n\tfmt.Println(\"hi\")\n}"
	body, _ := json.Marshal(map[string]any{"events": []map[string]string{{"t": "text", "s": "x"}, {"t": "paste", "s": code}, {"t": "keydown", "k": "ctrl"}}})
	if w := as(phonePeer, f.srv.screenInput, "POST", "/api/screen/input?session="+tok, string(body), nil); w.Code != 200 {
		t.Fatalf("input: %d %s", w.Code, w.Body)
	}
	f.desk.mu.Lock()
	clip := f.desk.clip
	f.desk.mu.Unlock()
	if clip != code {
		t.Fatalf("clipboard %q", clip)
	}
	fs.mu.Lock()
	kinds := []string{}
	for _, b := range fs.inputs {
		for _, e := range b {
			kinds = append(kinds, e.Kind)
		}
	}
	fs.mu.Unlock()
	// The paste is one Ctrl+V between the events around it, in order.
	if want := []string{"text", "key", "keydown"}; !reflect.DeepEqual(kinds, want) || len(fs.inputs) != 3 {
		t.Fatalf("injected %v in %d batches", kinds, len(fs.inputs))
	}
	if f.srv.clip.remember(clipHash(code)) {
		t.Fatal("pasted text would be synced back out")
	}
	// The viewer goes away with Ctrl still down: it is released.
	end()
	<-done
	waitUntil(t, func() bool {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		last := fs.inputs[len(fs.inputs)-1]
		return len(last) == 1 && last[0].Kind == "keyup" && reflect.DeepEqual(last[0].Keys, []platform.Key{{VK: 0x11}})
	})
}

type fakePlayer struct {
	mu   sync.Mutex
	got  []byte
	odd  bool // a write of an odd length (half a sample)
	once sync.Once
	done chan struct{}
}

func (p *fakePlayer) Write(b []byte) {
	p.mu.Lock()
	p.got = append(p.got, b...)
	p.odd = p.odd || len(b)%2 != 0
	p.mu.Unlock()
}
func (p *fakePlayer) Stop()                 { p.once.Do(func() { close(p.done) }) }
func (p *fakePlayer) Done() <-chan struct{} { return p.done }
func (p *fakePlayer) n() int                { p.mu.Lock(); defer p.mu.Unlock(); return len(p.got) }

func TestScreenMic(t *testing.T) {
	banner := stubBanner(t)
	fs := &fakeScreen{}
	f := newFeat(t, func(o *Options) { o.Screen = fs })
	player := &fakePlayer{done: make(chan struct{})}
	cable := ""
	oldV, oldP := audioVirtualMic, audioPlayback
	audioVirtualMic = func() (string, string) { return cable, "CABLE Input (VB-Audio Virtual Cable)" }
	audioPlayback = func(id string) (audio.Player, error) { return player, nil }
	t.Cleanup(func() { audioVirtualMic, audioPlayback = oldV, oldP })

	tok, end, done := controlSession(t, f)
	defer func() { end(); <-done }()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.srv.screenMic(w, r.WithContext(auth.WithPeer(r.Context(), phonePeer)))
	}))
	defer ts.Close()

	// No virtual cable: refused with the install hint.
	resp, err := http.Post(ts.URL+"/api/screen/mic?session="+tok, micContentType, strings.NewReader("ab"))
	if err != nil || resp.StatusCode != 409 {
		t.Fatalf("without a cable: %v %v", resp, err)
	}
	resp.Body.Close()
	cable = "cable1"
	if resp, _ := http.Post(ts.URL+"/api/screen/mic?session=nope", micContentType, strings.NewReader("ab")); resp.StatusCode != 403 {
		t.Fatalf("without a session: %d", resp.StatusCode)
	}

	// Streams: the response arrives at once, audio plays in whole samples, the banner says so.
	pr, pw := io.Pipe()
	defer pw.Close()
	resp, err = http.Post(ts.URL+"/api/screen/mic?session="+tok, micContentType, pr)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("mic: %v %v", resp, err)
	}
	for _, n := range []int{3, 5, 8} {
		pw.Write(make([]byte, n))
	}
	waitUntil(t, func() bool { return player.n() == 16 })
	if player.odd {
		t.Fatal("played half a sample")
	}
	waitUntil(t, func() bool { return strings.HasSuffix(banner.get(), "their mic is on") })
	// The session ends: the mic stops and the response finishes.
	f.srv.StopScreenSessions()
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatalf("response: %v", err)
	}
	<-player.Done()
}
