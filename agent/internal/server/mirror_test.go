// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/adb"
	"orbit/internal/config"
	"orbit/internal/model"
)

// ---- pure helpers ----------------------------------------------------------------------------------------------

func TestInjectorLines(t *testing.T) {
	got, err := injectorLines([]mirrorEvent{
		{T: "down", X: 0.5, Y: 0.25}, {T: "move", X: -1, Y: 2}, {T: "up", X: 0.123456, Y: 1},
		{T: "scroll", X: 0.5, Y: 0.5, DY: 1}, {T: "scroll", X: 0.1, Y: 0.2, DX: -100, DY: 0.5}, {T: "scroll"},
		{T: "key", K: "back"}, {T: "key", K: "volume_down"}, {T: "text", S: "hi \"you\"\n<é>😀"}, {T: "text"}, {T: "rotate"},
	})
	want := []string{"down 0.5000 0.2500", "move 0.0000 1.0000", "up 0.1235 1.0000", "scroll 0.5000 0.5000 0.00 1.00",
		"scroll 0.1000 0.2000 -20.00 0.50", "key back", "key volume_down", `text "hi \"you\"\n<é>😀"`, "rotate"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("lines:\n%q %v\nwant\n%q", got, err, want)
	}
	for _, bad := range [][]mirrorEvent{
		{{T: "key", K: "reboot"}}, {{T: "key", K: "back\nreboot"}}, {{T: "shell", S: "reboot"}}, {{T: "text", S: strings.Repeat("x", 4097)}},
		make([]mirrorEvent, maxMirrorEvents+1),
	} {
		if l, err := injectorLines(bad); err == nil {
			t.Errorf("%+v accepted: %q", bad[0], l)
		}
	}
	// whatever is typed stays one line
	l, _ := injectorLines([]mirrorEvent{{T: "text", S: "a\r\nb c"}})
	if len(l) != 1 || strings.ContainsAny(l[0], "\r\n") {
		t.Errorf("text spans lines: %q", l)
	}
}

func TestParseInjectorLine(t *testing.T) {
	for line, want := range map[string]injEvent{
		"ready": {kind: "ready"}, "size 1080 2400 0": {kind: "size", w: 1080, h: 2400}, "size 2400 1080 3\r": {kind: "size", w: 2400, h: 1080, rot: 3},
		"error rotate unsupported: x": {kind: "error", msg: "rotate unsupported: x"},
	} {
		if got, ok := parseInjectorLine(line); !ok || got != want {
			t.Errorf("%q: %+v %v", line, got, ok)
		}
	}
	for _, line := range []string{"pong", "", "size 1 2", "size 0 2400 0", "size 1080 2400 4", "size a b c", "ready now", "error", "WARNING: linker"} {
		if got, ok := parseInjectorLine(line); ok {
			t.Errorf("%q parsed: %+v", line, got)
		}
	}
}

func TestFitWithinAndHost(t *testing.T) {
	for _, c := range [][5]int{{1080, 2400, 1600, 720, 1600}, {2400, 1080, 1600, 1600, 720}, {1080, 2400, 4096, 1080, 2400}, {1081, 2341, 1600, 738, 1600},
		{0, 0, 1600, 0, 0}, {720, 1600, 320, 144, 320}} {
		if w, h := fitWithin(c[0], c[1], c[2]); w != c[3] || h != c[4] {
			t.Errorf("fit %v: %dx%d", c, w, h)
		}
	}
	for _, c := range []struct {
		d    model.Device
		want string
	}{
		{model.Device{Host: "100.64.9.1", Network: &model.Network{TailscaleIP: "100.64.9.1", LanIP: "192.168.1.5"}}, "100.64.9.1"},
		{model.Device{Network: &model.Network{LanIP: "192.168.1.5"}}, "192.168.1.5"},
		{model.Device{Host: "100.64.102.1", Network: &model.Network{LanIP: "192.168.1.5"}}, "100.64.102.1"},
		{model.Device{Host: "phone.tail.net"}, ""},
		{model.Device{Network: &model.Network{TailscaleIP: "1.2.3.4;reboot", LanIP: "127.0.0.1"}}, ""},
	} {
		if got := phoneHost(c.d); got != c.want {
			t.Errorf("phoneHost(%+v) = %q", c.d, got)
		}
	}
	if g := injectorGone("", "Exception in thread main java.lang.ClassNotFoundException: dev.orbit.app.mirror.Injector", false); !strings.Contains(g, "too old") {
		t.Errorf("old app: %q", g)
	}
}

// ---- a fake adb (this test binary as a helper process) -------------------------------------------------------

type fakeADB struct {
	dir string
}

func (f fakeADB) path(n string) string { return filepath.Join(f.dir, n) }
func (f fakeADB) touch(n string)       { os.WriteFile(f.path(n), nil, 0o600) }
func (f fakeADB) read(n string) string { b, _ := os.ReadFile(f.path(n)); return string(b) }

// calls: every adb run, one line each.
func (f fakeADB) calls() []string {
	return strings.FieldsFunc(f.read("log"), func(r rune) bool { return r == '\n' })
}

func useFakeADB(t *testing.T) fakeADB {
	f := fakeADB{dir: t.TempDir()}
	oldF, oldE := adbFinder, adbExec
	t.Cleanup(func() { adbFinder, adbExec = oldF, oldE })
	adbFinder = func() adb.Finder {
		return adb.Finder{GOOS: "linux", LookPath: func(string) (string, error) { return "/fake/adb", nil }, IsFile: func(p string) bool { return p == "/fake/adb" }}
	}
	adbExec = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		if name != "/fake/adb" {
			t.Errorf("ran %q", name)
		}
		cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestHelperFakeADB$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "ORBIT_FAKE_ADB_DIR="+f.dir)
		cmd.WaitDelay = time.Second
		return cmd
	}
	return f
}

// testSPS: a baseline SPS for w×h (cropped to it).
func testSPS(w, h int) []byte {
	var bits []byte
	n := 0
	put := func(v uint, k int) {
		for i := k - 1; i >= 0; i-- {
			if n%8 == 0 {
				bits = append(bits, 0)
			}
			if v>>i&1 == 1 {
				bits[len(bits)-1] |= 1 << (7 - n%8)
			}
			n++
		}
	}
	ue := func(v uint) {
		v++
		k := 0
		for x := v; x > 1; x >>= 1 {
			k++
		}
		put(0, k)
		put(v, k+1)
	}
	wm, hm := (w+15)/16, (h+15)/16
	put(66, 8)
	put(0xc0, 8)
	put(40, 8)
	ue(0)
	ue(0)
	ue(2)
	ue(1)
	put(0, 1)
	ue(uint(wm - 1))
	ue(uint(hm - 1))
	put(1, 1)
	put(1, 1)
	put(1, 1) // cropping
	ue(0)
	ue(uint(wm*16-w) / 2)
	ue(0)
	ue(uint(hm*16-h) / 2)
	put(0, 1)
	put(1, 1)
	return append([]byte{0x67}, bits...) // no 00 00 runs in these
}

func TestHelperFakeADB(t *testing.T) {
	dir := os.Getenv("ORBIT_FAKE_ADB_DIR")
	if dir == "" {
		t.Skip("helper")
	}
	f := fakeADB{dir: dir}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	line := strings.Join(args, " ")
	os.WriteFile(f.path("port"), []byte(os.Getenv("ANDROID_ADB_SERVER_PORT")), 0o600)
	lf, _ := os.OpenFile(f.path("log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	fmt.Fprintln(lf, line)
	lf.Close()
	devices := func() []string { return strings.FieldsFunc(f.read("devices"), func(r rune) bool { return r == '\n' }) }
	switch {
	case line == "version":
		fmt.Print("Android Debug Bridge version 1.0.41\nVersion 35.0.2-12147458\n")
	case line == "devices -l":
		fmt.Println("List of devices attached")
		for _, d := range devices() {
			fmt.Println(d + " device product:x model:Pixel_7 transport_id:1")
		}
	case strings.HasPrefix(line, "pair "):
		if args[2] != "123456" {
			fmt.Println("Failed: Wrong password or connection was dropped.")
			os.Exit(1)
		}
		fmt.Println("Successfully paired to " + args[1] + " [guid=adb-1]")
	case strings.HasPrefix(line, "connect "):
		if strings.HasSuffix(args[1], ":1") {
			fmt.Println("failed to connect to '" + args[1] + "': Connection refused")
			return
		}
		os.WriteFile(f.path("devices"), []byte(strings.Join(append(devices(), args[1]), "\n")), 0o600)
		fmt.Println("connected to " + args[1])
	case strings.HasPrefix(line, "disconnect "):
		os.WriteFile(f.path("devices"), []byte(strings.Join(slices.DeleteFunc(devices(), func(d string) bool { return d == args[1] }), "\n")), 0o600)
		fmt.Println("disconnected " + args[1])
	case len(args) == 6 && args[2] == "shell" && strings.Join(args[3:], " ") == "pm path dev.orbit":
		if _, err := os.Stat(f.path("noapp")); err == nil {
			os.Exit(1)
		}
		fmt.Println("package:/data/app/~~a==/dev.orbit-b==/base.apk")
	case len(args) == 7 && args[2] == "shell" && args[3] == "CLASSPATH=/data/app/~~a==/dev.orbit-b==/base.apk" && strings.Join(args[4:], " ") == "app_process / dev.orbit.app.mirror.Injector":
		fmt.Println("ready")
		fmt.Println("size 1080 2400 0")
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			lf, _ := os.OpenFile(f.path("input"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			fmt.Fprintln(lf, in.Text())
			lf.Close()
			switch in.Text() {
			case "rotate":
				fmt.Println("size 2400 1080 1")
			case "key power":
				fmt.Println("error power unsupported here")
			default:
				fakeInjectorAsk(f, in.Text())
			}
		}
	case len(args) == 5 && args[2] == "push":
		if _, err := os.Stat(f.path("nospace")); err == nil {
			fmt.Println("adb: error: failed to copy '" + args[3] + "' to '" + args[4] + "': remote No space left on device")
			os.Exit(1)
		}
		b, err := os.ReadFile(args[3])
		if err != nil {
			fmt.Println("adb: error: cannot stat '" + args[3] + "'")
			os.Exit(1)
		}
		os.MkdirAll(f.path("phone"), 0o700)
		os.WriteFile(filepath.Join(f.path("phone"), strings.TrimPrefix(args[4], adb.DownloadDir)), b, 0o600)
		fmt.Println(args[3] + ": 1 file pushed, 0 skipped.")
	case len(args) > 4 && args[2] == "exec-out" && args[3] == "screenrecord":
		if _, err := os.Stat(f.path("drop")); err == nil { // another adb restarted the server: the phone is gone
			os.Remove(f.path("drop"))
			os.WriteFile(f.path("devices"), nil, 0o600)
			fmt.Fprintln(os.Stderr, "* daemon not running; starting now at tcp:5037")
			fmt.Fprintln(os.Stderr, "error: device '"+args[1]+"' not found")
			os.Exit(1)
		}
		if slices.Contains(args, "--time-limit") {
			if _, err := os.Stat(f.path("notl")); err == nil {
				fmt.Println("Time limit must be between 1 and 180 seconds")
				os.Exit(1)
			}
		}
		w, h := 1080, 2400
		if i := slices.Index(args, "--size"); i > 0 {
			ws, hs, _ := strings.Cut(args[i+1], "x")
			w, _ = strconv.Atoi(ws)
			h, _ = strconv.Atoi(hs)
		}
		out := bufio.NewWriter(os.Stdout)
		nal := func(b ...byte) { out.Write([]byte{0, 0, 0, 1}); out.Write(b) }
		nal(testSPS(w, h)...)
		nal(0x68, 0xce, 0x38, 0x80)
		nal(0x65, 0x88, 0x84, 0x21)
		out.Flush()
		for i := range 3 {
			time.Sleep(20 * time.Millisecond)
			nal(0x41, 0x9a, byte(i+1))
			out.Flush()
		}
		if _, err := os.Stat(f.path("short")); err == nil {
			return // an old Android's 3-minute limit, quickly
		}
		time.Sleep(time.Minute)
	default:
		fmt.Fprintln(os.Stderr, "error: unknown command "+line)
		os.Exit(1)
	}
}

// ---- endpoints -------------------------------------------------------------------------------------------------

func TestAdbSetup(t *testing.T) {
	e := newEnv(t, nil)
	e.phone(t, "android-1")
	// no adb on this PC
	old := adbFinder
	adbFinder = func() adb.Finder { return adb.Finder{GOOS: "linux", IsFile: func(string) bool { return false }} }
	w := e.req("GET", "/api/devices/android-1/adb", local, testKey, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"adb":""`) || !strings.Contains(w.Body.String(), `"host":"100.64.9.1"`) {
		t.Fatalf("no adb: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/devices/android-1/adb/pair", local, testKey, `{"port":37099,"code":"123456"}`); w.Code != 409 {
		t.Errorf("pair without adb: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/devices/android-1/mirror/stream", local, testKey, ""); w.Code != 409 {
		t.Errorf("stream without adb: %d %s", w.Code, w.Body)
	}
	adbFinder = old

	f := useFakeADB(t)
	// only phones, only this PC
	if w := e.req("GET", "/api/devices/m:1/adb", local, testKey, ""); w.Code != 400 {
		t.Errorf("not a phone: %d", w.Code)
	}
	if w := e.req("GET", "/api/devices/nope/adb", local, testKey, ""); w.Code != 404 {
		t.Errorf("unknown: %d", w.Code)
	}
	if w := e.req("GET", "/api/devices/android-1/adb", tsPeer, testKey, ""); w.Code != 403 {
		t.Errorf("remote: %d", w.Code)
	}
	var st adbStatus
	w = e.req("GET", "/api/devices/android-1/adb", local, testKey, "")
	if json.Unmarshal(w.Body.Bytes(), &st) != nil || st.Adb != "/fake/adb" || st.Version != "35.0.2-12147458" || st.Connected || st.Serial != "" {
		t.Fatalf("status: %s", w.Body)
	}
	// pairing: strict code and port; nothing odd reaches adb
	for body, code := range map[string]int{
		`{"port":37099,"code":"12345"}`: 400, `{"port":37099,"code":"12345;"}`: 400, `{"port":0,"code":"123456"}`: 400, `{"port":70000,"code":"123456"}`: 400,
		`{"port":"1;reboot","code":"123456"}`: 400, `{"port":37099,"code":"654321"}`: 502, `{"port":37099,"code":"123456"}`: 200, `{"port":37099,"code":123456}`: 200,
	} {
		if w := e.req("POST", "/api/devices/android-1/adb/pair", local, testKey, body); w.Code != code {
			t.Errorf("pair %s: %d %s", body, w.Code, w.Body)
		}
	}
	if w := e.req("POST", "/api/devices/android-1/adb/connect", local, testKey, `{"port":1}`); w.Code != 502 || !strings.Contains(w.Body.String(), "couldn't connect") {
		t.Errorf("connect refused: %d %s", w.Code, w.Body)
	}
	if e.cfg.Get().Adb["android-1"] != "" {
		t.Error("a failed connect was remembered")
	}
	if w := e.req("POST", "/api/devices/android-1/adb/connect", local, testKey, `{"port":41237}`); w.Code != 200 {
		t.Fatalf("connect: %d %s", w.Code, w.Body)
	}
	if got := e.cfg.Get().Adb["android-1"]; got != "100.64.9.1:41237" {
		t.Errorf("remembered %q", got)
	}
	w = e.req("GET", "/api/devices/android-1/adb", local, testKey, "")
	if json.Unmarshal(w.Body.Bytes(), &st) != nil || !st.Connected || st.Serial != "100.64.9.1:41237" || st.State != "device" {
		t.Fatalf("connected status: %s", w.Body)
	}
	// adb's server restarted (forgot the connection): GET connects again by itself
	os.WriteFile(f.path("devices"), nil, 0o600)
	w = e.req("GET", "/api/devices/android-1/adb", local, testKey, "")
	if json.Unmarshal(w.Body.Bytes(), &st) != nil || !st.Connected {
		t.Fatalf("reconnect: %s", w.Body)
	}
	if w := e.req("DELETE", "/api/devices/android-1/adb", local, testKey, ""); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if _, ok := e.cfg.Get().Adb["android-1"]; ok {
		t.Error("not forgotten")
	}
	want := []string{"version", "pair 100.64.9.1:37099 654321", "pair 100.64.9.1:37099 123456", "pair 100.64.9.1:37099 123456", "connect 100.64.9.1:1",
		"connect 100.64.9.1:41237", "devices -l", "devices -l", "devices -l", "connect 100.64.9.1:41237", "devices -l", "disconnect 100.64.9.1:41237"}
	got := f.calls()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("adb ran:\n%q\nwant\n%q", got, want)
	}
	// the adb path setting: adb itself or its folder, nothing else
	if w := e.req("PUT", "/api/config", local, testKey, `{"adbPath":"/usr/bin/sh"}`); w.Code != 400 {
		t.Errorf("adbPath sh: %d", w.Code)
	}
	if w := e.req("PUT", "/api/config", local, testKey, `{"adbPath":"/fake"}`); w.Code != 200 || e.cfg.Get().AdbPath != "/fake/adb" {
		t.Errorf("adbPath folder: %d %s %q", w.Code, w.Body, e.cfg.Get().AdbPath)
	}
	if w := e.req("PUT", "/api/config", local, testKey, `{"adbPath":""}`); w.Code != 200 || e.cfg.Get().AdbPath != "" {
		t.Errorf("adbPath clear: %d", w.Code)
	}
}

func TestConfigAdbValidation(t *testing.T) {
	s := config.Memory(config.Config{AdbPath: "relative/adb", Adb: map[string]string{"p1": "100.64.0.1:5555", "p2": "1.2.3.4;reboot:5", "": "1.2.3.4:5"}})
	c := s.Get()
	if c.AdbPath != "" || len(c.Adb) != 1 || c.Adb["p1"] != "100.64.0.1:5555" {
		t.Errorf("validated: %q %v", c.AdbPath, c.Adb)
	}
	c.Adb["p1"] = "changed"
	if s.Get().Adb["p1"] != "100.64.0.1:5555" {
		t.Error("Get shares the map")
	}
}

// ---- the stream --------------------------------------------------------------------------------------------

// pipeRW is a streaming ResponseWriter: the body comes out of r.
type pipeRW struct {
	h    http.Header
	code chan int
	w    *io.PipeWriter
	once sync.Once
}

func (p *pipeRW) Header() http.Header         { return p.h }
func (p *pipeRW) WriteHeader(c int)           { p.once.Do(func() { p.code <- c }) }
func (p *pipeRW) Write(b []byte) (int, error) { p.WriteHeader(200); return p.w.Write(b) }
func (p *pipeRW) Flush()                      {}

type mrec struct {
	typ, flags byte
	body       []byte
}

// openMirror starts GET …/mirror/stream; records arrive on the channel until cancel.
func openMirror(t *testing.T, e *env, query string) (code int, recs chan mrec, stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest("GET", "http://127.0.0.1:47800/api/devices/android-1/mirror/stream"+query, nil).WithContext(ctx)
	r.RemoteAddr = local
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: e.session()})
	pr, pw := io.Pipe()
	w := &pipeRW{h: http.Header{}, code: make(chan int, 1), w: pw}
	done := make(chan struct{})
	go func() {
		e.srv.Handler().ServeHTTP(w, r)
		w.WriteHeader(0)
		pw.Close()
		close(done)
	}()
	recs = make(chan mrec, 256)
	go func() {
		defer close(recs)
		for {
			var h [8]byte
			if _, err := io.ReadFull(pr, h[:]); err != nil {
				return
			}
			if h[0] != 'O' || h[1] != 'V' {
				t.Errorf("bad record header % x", h)
				return
			}
			b := make([]byte, binary.BigEndian.Uint32(h[4:]))
			if _, err := io.ReadFull(pr, b); err != nil {
				return
			}
			recs <- mrec{h[2], h[3], b}
		}
	}()
	code = <-w.code
	return code, recs, func() {
		cancel()
		pr.Close()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("the stream didn't end")
		}
	}
}

// mirrorNext waits for a record of type typ (skipping others; infos go to seen).
func mirrorNext(t *testing.T, recs chan mrec, typ byte, seen *[]map[string]any) mrec {
	t.Helper()
	tm := time.After(10 * time.Second)
	for {
		select {
		case r, ok := <-recs:
			if !ok {
				t.Fatalf("stream ended waiting for type %d", typ)
			}
			if r.typ == recInfo && seen != nil {
				var m map[string]any
				json.Unmarshal(r.body, &m)
				*seen = append(*seen, m)
			}
			if r.typ == typ {
				return r
			}
		case <-tm:
			t.Fatalf("no record of type %d", typ)
		}
	}
}

func shortMirrorTimes(t *testing.T) {
	old := [4]time.Duration{mirrorSizeWait, mirrorRetryWait, videoKeep, mirrorFlushAfter}
	mirrorSizeWait, mirrorRetryWait, videoKeep = 3*time.Second, 50*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { mirrorSizeWait, mirrorRetryWait, videoKeep, mirrorFlushAfter = old[0], old[1], old[2], old[3] })
}

func connectFake(t *testing.T, e *env) {
	t.Helper()
	if w := e.req("POST", "/api/devices/android-1/adb/connect", local, testKey, `{"port":41237}`); w.Code != 200 {
		t.Fatalf("connect: %d %s", w.Code, w.Body)
	}
}

func TestMirrorStream(t *testing.T) {
	shortMirrorTimes(t)
	e := newEnv(t, nil)
	e.phone(t, "android-1")
	f := useFakeADB(t)
	if w := e.req("GET", "/api/devices/android-1/mirror/stream", local, testKey, ""); w.Code != 409 {
		t.Fatalf("not connected: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/devices/android-1/mirror/input", local, testKey, `{"events":[{"t":"key","k":"home"}]}`); w.Code != 409 {
		t.Errorf("input without a stream: %d", w.Code)
	}
	connectFake(t, e)
	code, recs, stop := openMirror(t, e, "?kbps=4000&max=1600")
	defer stop()
	if code != 200 {
		t.Fatalf("stream: %d", code)
	}
	var infos []map[string]any
	cfg := mirrorNext(t, recs, recConfig, &infos)
	var c struct {
		Codec, Encoder string
		W, H, Kbps     int
		HW             bool
		Target         map[string]any
	}
	if json.Unmarshal(cfg.body, &c) != nil || c.Codec != "avc1.42C028" || c.W != 720 || c.H != 1600 || c.Encoder != "Android screenrecord" || !c.HW || c.Target == nil || c.Kbps != 4000 {
		t.Fatalf("config: %s", cfg.body)
	}
	key := mirrorNext(t, recs, recFrame, &infos)
	au := key.body[4:]
	if key.flags&1 == 0 || !strings.HasPrefix(string(au), "\x00\x00\x00\x01\x67") || !strings.Contains(string(au), "\x00\x00\x00\x01\x65\x88") {
		t.Fatalf("key frame: % x", key.body)
	}
	for i := range 3 { // P frames, the last one flushed when the stream goes quiet
		p := mirrorNext(t, recs, recFrame, &infos)
		if p.flags&1 != 0 || string(p.body[4:]) != "\x00\x00\x00\x01\x41\x9a"+string(rune(i+1)) {
			t.Fatalf("P frame %d: % x", i, p.body)
		}
	}
	// the injector: size first (screenrecord fitted to it), then input in order
	if !slices.ContainsFunc(f.calls(), func(l string) bool {
		return l == "-s 100.64.9.1:41237 exec-out screenrecord --output-format=h264 --bit-rate 4000000 --size 720x1600 --time-limit 0 -"
	}) {
		t.Errorf("screenrecord args: %q", f.calls())
	}
	w := e.req("POST", "/api/devices/android-1/mirror/input", local, testKey,
		`{"events":[{"t":"down","x":0.5,"y":0.5},{"t":"move","x":0.6,"y":0.5},{"t":"up","x":0.6,"y":0.5},{"t":"text","s":"hé\n"},{"t":"key","k":"back"},{"t":"key","k":"power"}]}`)
	if w.Code != 200 {
		t.Fatalf("input: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/devices/android-1/mirror/input", local, testKey, `{"events":[{"t":"key","k":"reboot"}]}`); w.Code != 400 {
		t.Errorf("bad key: %d", w.Code)
	}
	// an injector error is surfaced in an info record
	for deadline := time.Now().Add(10 * time.Second); ; {
		mirrorNext(t, recs, recInfo, &infos)
		if slices.ContainsFunc(infos, func(m map[string]any) bool { return m["error"] == "power unsupported here" }) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no error info: %v", infos)
		}
	}
	if got := f.read("input"); got != "down 0.5000 0.5000\nmove 0.6000 0.5000\nup 0.6000 0.5000\ntext \"hé\\n\"\nkey back\nkey power\n" {
		t.Errorf("injector got %q", got)
	}
	// rotation: a new size → screenrecord again, fitted the other way, a new config + key frame
	if w := e.req("POST", "/api/devices/android-1/mirror/input", local, testKey, `{"events":[{"t":"rotate"}]}`); w.Code != 200 {
		t.Fatalf("rotate: %d", w.Code)
	}
	cfg = mirrorNext(t, recs, recConfig, &infos)
	if json.Unmarshal(cfg.body, &c) != nil || c.W != 1600 || c.H != 720 {
		t.Fatalf("rotated config: %s", cfg.body)
	}
	if k := mirrorNext(t, recs, recFrame, nil); k.flags&1 == 0 {
		t.Fatal("no key frame after the new config")
	}
	// one mirror per phone: a second viewer takes over, the first one's stream ends
	code2, recs2, stop2 := openMirror(t, e, "")
	defer stop2()
	if code2 != 200 {
		t.Fatalf("second: %d", code2)
	}
	for range recs { // drains until the first stream ends
	}
	mirrorNext(t, recs2, recConfig, nil)
	stop2()
	stop()
	if m := e.srv.mirrorOf("android-1"); m != nil {
		t.Error("mirror left registered")
	}
	if w := e.req("POST", "/api/devices/android-1/mirror/input", local, testKey, `{"events":[{"t":"key","k":"home"}]}`); w.Code != 409 {
		t.Errorf("input after the end: %d", w.Code)
	}
}

func TestMirrorFallbacks(t *testing.T) {
	shortMirrorTimes(t)
	e := newEnv(t, nil)
	e.phone(t, "android-1")
	f := useFakeADB(t)
	connectFake(t, e)
	f.touch("notl")  // an older Android refuses --time-limit 0
	f.touch("noapp") // and Orbit isn't installed: view only
	f.touch("short") // and screenrecord stops by itself
	code, recs, stop := openMirror(t, e, "")
	defer stop()
	if code != 200 {
		t.Fatalf("stream: %d", code)
	}
	var infos []map[string]any
	var c struct{ W, H int }
	cfg := mirrorNext(t, recs, recConfig, &infos)
	if json.Unmarshal(cfg.body, &c) != nil || c.W != 1080 || c.H != 2400 {
		t.Fatalf("config (no size known: the display's own): %s", cfg.body)
	}
	mirrorNext(t, recs, recFrame, &infos)
	cfg = mirrorNext(t, recs, recConfig, &infos) // it stopped: started again, a new config
	mirrorNext(t, recs, recFrame, &infos)
	if !slices.ContainsFunc(infos, func(m map[string]any) bool {
		return m["input"] == false && strings.Contains(fmt.Sprint(m["why"]), "isn't on the phone")
	}) {
		t.Errorf("no view-only info: %v", infos)
	}
	if w := e.req("POST", "/api/devices/android-1/mirror/input", local, testKey, `{"events":[{"t":"key","k":"home"}]}`); w.Code != 409 || !strings.Contains(w.Body.String(), "view only") {
		t.Errorf("input while view only: %d %s", w.Code, w.Body)
	}
	calls := f.calls()
	first := slices.IndexFunc(calls, func(l string) bool { return strings.Contains(l, "exec-out screenrecord") })
	if first < 0 || !strings.HasSuffix(calls[first], "--bit-rate 6000000 --time-limit 0 -") ||
		!slices.Contains(calls, "-s 100.64.9.1:41237 exec-out screenrecord --output-format=h264 --bit-rate 6000000 -") {
		t.Errorf("time limit retry: %q", calls)
	}
}

// The phone's connection drops under a running mirror (another adb on the PC restarted the server): the stream
// connects again and carries on instead of failing, on Orbit's own adb server port.
func TestMirrorReconnectsAfterDrop(t *testing.T) {
	shortMirrorTimes(t)
	e := newEnv(t, nil)
	e.phone(t, "android-1")
	f := useFakeADB(t)
	connectFake(t, e)
	f.touch("drop")
	code, recs, stop := openMirror(t, e, "")
	defer stop()
	if code != 200 {
		t.Fatalf("stream: %d", code)
	}
	var infos []map[string]any
	mirrorNext(t, recs, recConfig, &infos)
	mirrorNext(t, recs, recFrame, &infos)
	if slices.ContainsFunc(infos, func(m map[string]any) bool { return m["fatal"] == true }) {
		t.Fatalf("fatal after a drop: %v", infos)
	}
	calls := f.calls()
	if n := len(slices.DeleteFunc(slices.Clone(calls), func(l string) bool { return !strings.HasPrefix(l, "connect ") })); n < 2 {
		t.Errorf("no reconnect: %q", calls)
	}
	if p := f.read("port"); p != strconv.Itoa(adb.ServerPort) {
		t.Errorf("adb server port %q, want %d", p, adb.ServerPort)
	}
}
