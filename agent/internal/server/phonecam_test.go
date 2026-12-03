// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const camCfg = `{"codec":"avc1.42e01f","w":1280,"h":720,"fps":30,"kbps":2500,"encoder":"c2.android.avc.encoder","hw":true,"facing":"back","torch":false,"rotation":90,"torchAvailable":true}`

// camRec builds one 20.6 record.
func camRec(typ, flags byte, payload []byte) []byte {
	b := []byte{'O', 'V', typ, flags, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(b[4:], uint32(len(payload)))
	return append(b, payload...)
}

// camFrameRec is a frame record whose payload starts with a marker byte after captureMs.
func camFrameRec(key bool, mark byte, size int) []byte {
	p := make([]byte, 4+max(size, 1))
	p[4] = mark
	var f byte
	if key {
		f = 1
	}
	return camRec(camFrame, f, p)
}

func TestReadCamRecord(t *testing.T) {
	big := make([]byte, 8)
	copy(big, "OV\x02\x01")
	binary.BigEndian.PutUint32(big[4:], camRecMax+1)
	for _, c := range []struct {
		name string
		in   []byte
		saw  bool
		err  error
	}{
		{"config", camRec(camConfig, 0, []byte(camCfg)), false, nil},
		{"keep-alive", camRec(camKeepAlive, 0, nil), true, nil},
		{"frame", camFrameRec(true, 1, 10), true, nil},
		{"frame before config", camFrameRec(true, 1, 10), false, errCamMalformed},
		{"bad magic", append([]byte("XV"), camRec(camConfig, 0, []byte(camCfg))[2:]...), false, errCamMalformed},
		{"over 4 MB", big, true, errCamMalformed},
		{"unknown type", camRec(9, 0, []byte("x")), true, errCamMalformed},
		{"keep-alive with payload", camRec(camKeepAlive, 0, []byte("x")), true, errCamMalformed},
		{"short frame", camRec(camFrame, 1, []byte{0, 0, 0, 0}), true, errCamMalformed},
		{"too wide", camRec(camConfig, 0, []byte(strings.Replace(camCfg, `"w":1280`, `"w":3840`, 1))), false, errCamMalformed},
		{"too fast", camRec(camConfig, 0, []byte(strings.Replace(camCfg, `"fps":30`, `"fps":120`, 1))), false, errCamMalformed},
		{"too many kbps", camRec(camConfig, 0, []byte(strings.Replace(camCfg, `"kbps":2500`, `"kbps":9000`, 1))), false, errCamMalformed},
		{"bad rotation", camRec(camConfig, 0, []byte(strings.Replace(camCfg, `"rotation":90`, `"rotation":45`, 1))), false, errCamMalformed},
		{"not h264", camRec(camConfig, 0, []byte(strings.Replace(camCfg, `avc1.42e01f`, `hvc1.1`, 1))), false, errCamMalformed},
		{"portrait 1080x1920", camRec(camConfig, 0, []byte(strings.Replace(strings.Replace(camCfg, `"w":1280`, `"w":1080`, 1), `"h":720`, `"h":1920`, 1))), false, nil},
		{"not JSON", camRec(camConfig, 0, []byte("{")), false, errCamMalformed},
		{"cut short", camRec(camConfig, 0, []byte(camCfg))[:20], false, io.ErrUnexpectedEOF},
	} {
		_, _, rec, err := readCamRecord(bytes.NewReader(c.in), c.saw)
		if !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
		if err == nil && !bytes.Equal(rec, c.in) {
			t.Errorf("%s: relayed record differs", c.name)
		}
	}
}

// marks lists the frame markers (and "C" for a config) of records.
func marks(recs [][]byte) string {
	var b strings.Builder
	for _, r := range recs {
		switch r[2] {
		case camConfig:
			b.WriteByte('C')
		case camFrame:
			b.WriteByte(r[12])
		case camKeepAlive:
			b.WriteByte('.')
		}
	}
	return b.String()
}

// A viewer gets the config at once, then frames from the next key frame; a slow one skips to the next key frame
// (config again) instead of queueing; a config change waits for its key frame.
func TestCamRelay(t *testing.T) {
	c := newCamRelay()
	cfg := camRec(camConfig, 0, []byte(camCfg))
	c.publish(camConfig, 0, cfg)
	c.publish(camFrame, 1, camFrameRec(true, 'K', 10))
	c.publish(camFrame, 0, camFrameRec(false, 'a', 10))

	v := c.join()
	if got := marks(c.take(v)); got != "C" {
		t.Fatalf("join: %q, want the config only", got)
	}
	c.publish(camFrame, 0, camFrameRec(false, 'b', 10)) // not a key frame: skipped
	c.publish(camKeepAlive, 0, camRec(camKeepAlive, 0, nil))
	c.publish(camFrame, 1, camFrameRec(true, 'L', 10))
	c.publish(camFrame, 0, camFrameRec(false, 'c', 10))
	if got := marks(c.take(v)); got != ".Lc" {
		t.Fatalf("after join: %q", got)
	}

	// slow viewer: never takes; the queue overflows, is dropped, deltas are skipped until the next key frame
	for i := 0; i < camViewerRecs+5; i++ {
		c.publish(camFrame, 0, camFrameRec(false, 'd', 100))
	}
	c.publish(camFrame, 0, camFrameRec(false, 'e', 100))
	c.publish(camFrame, 1, camFrameRec(true, 'M', 100))
	c.publish(camFrame, 0, camFrameRec(false, 'f', 100))
	got := marks(c.take(v))
	if got != "CMf" {
		t.Fatalf("slow viewer: %q, want CMf (config replayed, from the key frame)", got)
	}
	// by bytes too
	for i := 0; i < 3; i++ {
		c.publish(camFrame, 0, camFrameRec(false, 'g', camViewerBytes/2))
	}
	if q := c.take(v); len(q) > 2 {
		t.Fatalf("queued %d big frames", len(q))
	}
	c.publish(camFrame, 0, camFrameRec(false, 'h', 10))
	if got := marks(c.take(v)); got != "" {
		t.Fatalf("after byte overflow: %q", got)
	}

	// a new config goes out right before its key frame
	c.publish(camFrame, 1, camFrameRec(true, 'N', 10))
	c.take(v)
	cfg2 := camRec(camConfig, 0, []byte(strings.Replace(camCfg, `"facing":"back"`, `"facing":"front"`, 1)))
	c.publish(camConfig, 0, cfg2)
	c.publish(camFrame, 0, camFrameRec(false, 'i', 10))
	c.publish(camFrame, 1, camFrameRec(true, 'O', 10))
	q := c.take(v)
	if marks(q) != "CO" || !bytes.Equal(q[0], cfg2) {
		t.Fatalf("config change: %q", marks(q))
	}

	// at most camMaxViewers; closing ends them
	for i := 1; i < camMaxViewers; i++ {
		if c.join() == nil {
			t.Fatalf("viewer %d refused", i)
		}
	}
	if c.join() != nil {
		t.Fatal("too many viewers")
	}
	c.close()
	select {
	case <-c.done:
	default:
		t.Fatal("not closed")
	}
}

// The camera end to end: the dashboard asks (ticket), the phone uploads records, this PC's viewer gets the config,
// then frames from the next key frame; the viewer ends with the phone's stream.
func TestCameraStream(t *testing.T) {
	e := newLinkEnv(t)
	e.req("POST", "/api/devices/ph1/link", local, "session", `{"kind":"camera","op":"start"}`)
	msgs := e.mediaLinks(t)
	if len(msgs) != 1 {
		t.Fatalf("msgs %+v", msgs)
	}
	stream := e.grant(t, "camera", msgs[0].Ticket, false)
	pw, done := e.startUpload("/api/phone/link/camera?stream=" + stream)
	pw.Write(camRec(camConfig, 0, []byte(camCfg)))
	pw.Write(camFrameRec(true, 'K', 50))
	pw.Write(camRec(camKeepAlive, 0, nil)) // read only after K was relayed: the viewer joins after K
	waitUntil(t, func() bool { return e.srv.plink().camera("ph1") != nil })

	if w := e.req("POST", "/api/devices/ph1/link", local, "session", `{"kind":"camera","op":"torch","on":true}`); w.Code != 200 {
		t.Fatalf("torch: %d %s", w.Code, w.Body)
	}
	if m := e.mediaLinks(t); len(m) != 1 || m[0].Op != "torch" || m[0].On == nil || !*m[0].On {
		t.Fatalf("torch msg %+v", m)
	}

	rec := &syncRec{hdr: http.Header{}}
	viewerDone := make(chan struct{})
	go func() {
		r := httptestRequest("GET", "/api/devices/ph1/camera", e.session())
		e.srv.Handler().ServeHTTP(rec, r)
		close(viewerDone)
	}()
	waitUntil(t, func() bool { return len(rec.bytes()) > 0 })
	pw.Write(camFrameRec(false, 'a', 50))
	pw.Write(camFrameRec(true, 'L', 50))
	pw.Write(camFrameRec(false, 'b', 50))
	waitUntil(t, func() bool { return bytes.Count(rec.bytes(), []byte("OV")) >= 3 })
	pw.Close()
	if w := <-done; w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	select {
	case <-viewerDone:
	case <-time.After(3 * time.Second):
		t.Fatal("viewer still open after the phone's stream ended")
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/x-orbit-video" {
		t.Fatalf("viewer content type %q", ct)
	}
	var recs [][]byte
	for b := rec.bytes(); len(b) >= 8; {
		n := 8 + int(binary.BigEndian.Uint32(b[4:]))
		recs = append(recs, b[:n])
		b = b[n:]
	}
	if got := strings.ReplaceAll(marks(recs), ".", ""); got != "CLb" { // a keep-alive may land while waiting for the key frame
		t.Fatalf("viewer got %q, want CLb", got)
	}
	if w := e.req("GET", "/api/devices/ph1/camera", local, "session", ""); w.Code != 404 {
		t.Fatalf("camera after the end: %d", w.Code)
	}

	// a malformed stream is dropped with 400
	msgsOK := func() string {
		e.req("POST", "/api/devices/ph1/link", local, "session", `{"kind":"camera","op":"start"}`)
		return e.mediaLinks(t)[0].Ticket
	}
	stream = e.grant(t, "camera", msgsOK(), false)
	pw, done = e.startUpload("/api/phone/link/camera?stream=" + stream)
	go func() { pw.Write(camFrameRec(true, 'K', 10)); pw.Close() }() // a frame before any config
	if w := <-done; w.Code != 400 {
		t.Fatalf("malformed: %d", w.Code)
	}
}

// httptestRequest is a dashboard request on this PC with the session cookie.
func httptestRequest(method, path, cookie string) *http.Request {
	r, _ := http.NewRequest(method, "http://127.0.0.1:47800"+path, nil)
	r.RemoteAddr = local
	r.Host = "127.0.0.1:47800"
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	return r
}
