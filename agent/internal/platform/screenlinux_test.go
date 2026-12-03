// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestScreenBackendFrom(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{}, ""},
		{map[string]string{"WAYLAND_DISPLAY": "wayland-0", "DISPLAY": ":0"}, screenPortal},
		{map[string]string{"DISPLAY": ":0"}, screenX11},
		{map[string]string{"XDG_SESSION_TYPE": "x11", "WAYLAND_DISPLAY": "wayland-0"}, screenX11},
		{map[string]string{"XDG_SESSION_TYPE": "tty"}, ""},
		{map[string]string{"ORBIT_SCREEN": "x11", "WAYLAND_DISPLAY": "wayland-0"}, screenX11},
		{map[string]string{"ORBIT_SCREEN": "portal", "DISPLAY": ":0"}, screenPortal},
		{map[string]string{"ORBIT_SCREEN": "bogus", "DISPLAY": ":0"}, screenX11},
	} {
		if got := screenBackendFrom(envOf(c.env)); got != c.want {
			t.Errorf("%v: got %q, want %q", c.env, got, c.want)
		}
	}
}

func TestParseXrandrMonitors(t *testing.T) {
	out := "Monitors: 3\n" +
		" 0: +HDMI-1 2560/597x1440/336+1920+0  HDMI-1\n" +
		" 1: +*eDP-1 1920/344x1080/194+0+360  eDP-1\n" +
		" 2: +DP-2 1280/300x1024/250+-1280+0  DP-2\n"
	got := parseXrandrMonitors(out)
	want := []Monitor{
		{Index: 0, X: 0, Y: 360, Width: 1920, Height: 1080, Primary: true},
		{Index: 1, X: -1280, Y: 0, Width: 1280, Height: 1024},
		{Index: 2, X: 1920, Y: 0, Width: 2560, Height: 1440},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	// No primary marked (XWayland under WSLg): the one at the origin is.
	got = parseXrandrMonitors("Monitors: 2\n 0: +rdp-0 1920/508x1080/286+0+1080  rdp-0\n 1: +rdp-2 1920/598x1080/336+0+0  rdp-2\n")
	if len(got) != 2 || !got[0].Primary || got[0].Y != 0 || got[1].Y != 1080 || got[1].Primary || got[1].Index != 1 {
		t.Fatalf("no-primary order: %+v", got)
	}
	if got := parseXrandrMonitors("Can't open display\n"); len(got) != 0 {
		t.Fatalf("garbage: %+v", got)
	}
}

func TestParseXdpyinfoSize(t *testing.T) {
	w, h, ok := parseXdpyinfoSize("screen #0:\n  dimensions:    1920x2160 pixels (508x571 millimeters)\n")
	if !ok || w != 1920 || h != 2160 {
		t.Fatalf("got %d %d %v", w, h, ok)
	}
	if _, _, ok := parseXdpyinfoSize("nothing"); ok {
		t.Fatal("parsed garbage")
	}
}

func TestMonitorGeometry(t *testing.T) {
	ms := []Monitor{{X: -1280, Y: 0, Width: 1280, Height: 1024}, {X: 0, Y: 0, Width: 1920, Height: 1080}}
	if x, y, w, h := monitorBounds(ms); x != -1280 || y != 0 || w != 3200 || h != 1080 {
		t.Fatalf("bounds %d %d %d %d", x, y, w, h)
	}
	m := Monitor{X: 100, Y: 50, Width: 1920, Height: 1080}
	if x, y := movePixel(m, 1, 1); x != 100+1919 || y != 50+1079 {
		t.Fatalf("movePixel(1,1) = %d %d", x, y)
	}
	if x, y := movePixel(m, -3, 0.5); x != 100 || y != 50+540 {
		t.Fatalf("movePixel clamp = %d %d", x, y)
	}
	if a := absAxis(-1280, -1280, 3200); a != 0 {
		t.Fatalf("absAxis lo = %d", a)
	}
	if a := absAxis(1919, -1280, 3200); a != 65535 {
		t.Fatalf("absAxis hi = %d", a)
	}
	if w, h := scaledSize(Monitor{Width: 1920, Height: 1080}, 0.5); w != 960 || h != 540 {
		t.Fatalf("scaledSize %d %d", w, h)
	}
	if w, h := scaledSize(Monitor{Width: 1, Height: 1}, 0.1); w != 1 || h != 1 {
		t.Fatalf("scaledSize min %d %d", w, h)
	}
	if i := sameMonitor(ms, Monitor{Index: 1, X: 0, Y: 0, Width: 1920, Height: 1080}); i != 1 {
		t.Fatalf("sameMonitor = %d", i)
	}
	if i := sameMonitor(ms, Monitor{Index: 0, X: 5}); i != 0 {
		t.Fatalf("sameMonitor by index = %d", i)
	}
	if i := sameMonitor(ms, Monitor{Index: 7, X: 5}); i != -1 {
		t.Fatalf("sameMonitor gone = %d", i)
	}
}

func TestOrderPortalStreams(t *testing.T) {
	ss := []portalStream{
		{Node: 50, X: 1920, Y: 0, W: 2560, H: 1440, HasPos: true},
		{Node: 51, X: 0, Y: 0, W: 1920, H: 1080, HasPos: true},
	}
	ms := orderPortalStreams(ss)
	if ss[0].Node != 51 || ss[1].Node != 50 {
		t.Fatalf("streams not reordered: %+v", ss)
	}
	want := []Monitor{{Index: 0, Width: 1920, Height: 1080, Primary: true}, {Index: 1, X: 1920, Width: 2560, Height: 1440}}
	if !reflect.DeepEqual(ms, want) {
		t.Fatalf("got %+v", ms)
	}
	// Without positions the portal's order stays and the first is primary.
	ss = []portalStream{{Node: 7, W: 800, H: 600}, {Node: 8, W: 1024, H: 768}}
	ms = orderPortalStreams(ss)
	if ss[0].Node != 7 || !ms[0].Primary || ms[1].Primary || ms[1].Width != 1024 {
		t.Fatalf("no positions: %+v %+v", ss, ms)
	}
}

func TestPortalPaths(t *testing.T) {
	if got := portalRequestPath(":1.42", "orbit_ab"); got != "/org/freedesktop/portal/desktop/request/1_42/orbit_ab" {
		t.Fatal(got)
	}
	if got := portalSessionPath(":1.7", "s1"); got != "/org/freedesktop/portal/desktop/session/1_7/s1" {
		t.Fatal(got)
	}
	a, b := newPortalToken(), newPortalToken()
	if a == b || !regexp.MustCompile(`^[A-Za-z0-9_]+$`).MatchString(a) {
		t.Fatalf("tokens %q %q", a, b)
	}
}

func TestPortalResponseErr(t *testing.T) {
	if portalResponseErr(0) != nil {
		t.Fatal("0 is success")
	}
	if !errors.Is(portalResponseErr(1), errPortalCancelled) {
		t.Fatal("1 is cancelled")
	}
	if err := portalResponseErr(2); err == nil || !strings.Contains(err.Error(), "2") {
		t.Fatal(err)
	}
	if portalCursorMode(7) != portalCursorEmbedded || portalCursorMode(5) != portalCursorHidden ||
		portalCursorMode(4) != portalCursorMetadata || portalCursorMode(0) != 0 {
		t.Fatal("cursor modes")
	}
}

func TestPortalTokenFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "screen-portal.json")
	if got := loadPortalToken(p); got != (portalToken{}) {
		t.Fatalf("missing file: %+v", got)
	}
	tok := portalToken{Kind: "remote", Token: "abc-123"}
	if err := savePortalToken(p, tok); err != nil {
		t.Fatal(err)
	}
	if got := loadPortalToken(p); got != tok {
		t.Fatalf("round trip: %+v", got)
	}
	if fi, err := os.Stat(p); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("mode: %v %v", fi.Mode(), err)
	}
	if err := savePortalToken(p, portalToken{Kind: "remote"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an empty token should remove the file")
	}
	if err := savePortalToken(p, portalToken{}); err != nil {
		t.Fatal("removing a missing file:", err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(p)); len(entries) != 0 {
		t.Fatalf("temp files left: %v", entries)
	}
}

func TestCaptureArgs(t *testing.T) {
	m := Monitor{X: 1920, Y: 0, Width: 2560, Height: 1440}
	got := strings.Join(ffmpegX11Args(":0", m, 1280, 720, 25, true), " ")
	want := "-nostdin -hide_banner -loglevel error -f x11grab -draw_mouse 1 -framerate 25 -video_size 2560x1440 " +
		"-i :0+1920,0 -vf scale=1280:720:flags=area -pix_fmt bgr0 -f rawvideo -"
	if got != want {
		t.Fatalf("ffmpeg:\n%s\n%s", got, want)
	}
	if got := strings.Join(ffmpegX11Args(":1", m, 2560, 1440, 20, false), " "); strings.Contains(got, "-vf") ||
		!strings.Contains(got, "-draw_mouse 0") || !strings.Contains(got, "-i :1+1920,0") {
		t.Fatalf("ffmpeg unscaled: %s", got)
	}
	got = strings.Join(gstPipewireArgs(57, 960, 540, 3, 4), " ")
	want = "-q pipewiresrc fd=3 path=57 always-copy=true do-timestamp=true ! videoconvert ! videoscale ! " +
		"video/x-raw,format=BGRx,width=960,height=540 ! queue leaky=downstream max-size-buffers=1 max-size-bytes=0 " +
		"max-size-time=0 ! fdsink fd=4 sync=false"
	if got != want {
		t.Fatalf("pipewire:\n%s\n%s", got, want)
	}
	got = strings.Join(gstXimageArgs(":0", m, 1280, 720, 25, false, 3), " ")
	for _, s := range []string{"ximagesrc display-name=:0", "show-pointer=false", "startx=1920 starty=0 endx=4479 endy=1439",
		"framerate=25/1", "format=BGRx,width=1280,height=720", "fdsink fd=3"} {
		if !strings.Contains(got, s) {
			t.Fatalf("ximagesrc args %q lack %q", got, s)
		}
	}
}

func TestFrameSlots(t *testing.T) {
	s := newFrameSlots()
	if _, ok := s.take(); ok {
		t.Fatal("a frame before any was published")
	}
	distinct := func() {
		t.Helper()
		if s.writing == s.ready || s.writing == s.held || (s.ready >= 0 && s.ready == s.held) {
			t.Fatalf("slots overlap: held %d ready %d writing %d", s.held, s.ready, s.writing)
		}
	}
	fill := func(b byte) {
		buf := s.writeBuf(4)
		buf[0] = b
		s.publish()
		distinct()
	}
	fill(1)
	if b, ok := s.take(); !ok || b[0] != 1 {
		t.Fatal("first frame")
	}
	distinct()
	fill(2)
	fill(3) // overwrites the unread 2
	if b, _ := s.take(); b[0] != 3 {
		t.Fatalf("latest = %d", b[0])
	}
	if b, _ := s.take(); b[0] != 3 {
		t.Fatal("take without a new frame returns the held one")
	}
	for i := range 20 {
		fill(byte(10 + i))
		if i%3 == 0 {
			if b, _ := s.take(); b[0] != byte(10+i) {
				t.Fatalf("frame %d: %d", i, b[0])
			}
			distinct()
		}
	}
}

func TestKeyTables(t *testing.T) {
	// Every key ParseKeys can produce has an evdev code and an X keysym.
	var all []Key
	for name := range namedKeys {
		k, err := ParseKeys(name)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, k...)
	}
	for _, s := range []string{"a", "z", "0", "9", "f1", "f12", "f13", "f24"} {
		k, _ := ParseKeys(s)
		all = append(all, k...)
	}
	for _, k := range all {
		if _, ok := evdevKey(k); !ok {
			t.Errorf("no evdev code for VK %#x", k.VK)
		}
		if _, ok := x11Keysym(k); !ok {
			t.Errorf("no keysym for VK %#x", k.VK)
		}
	}
	codes := map[string]uint16{"a": 30, "q": 16, "m": 50, "1": 2, "0": 11, "enter": 28, "esc": 1, "tab": 15, "space": 57,
		"backspace": 14, "ctrl": 29, "alt": 56, "shift": 42, "win": 125, "delete": 111, "home": 102, "pageup": 104,
		"up": 103, "left": 105, "f1": 59, "f10": 68, "f11": 87, "f12": 88, "f13": 183, "f24": 194, "volumeup": 115,
		"mute": 113, "playpause": 164, "next": 163, "prev": 165, "slash": 53, "`": 41, "'": 40, "menu": 127,
		"printscreen": 99, "capslock": 58}
	syms := map[string]string{"a": "a", "z": "z", "5": "5", "enter": "Return", "ctrl": "Control_L", "win": "Super_L",
		"pagedown": "Next", "f5": "F5", "f24": "F24", "volumedown": "XF86AudioLowerVolume", "[": "bracketleft",
		"'": "apostrophe", "esc": "Escape", "backspace": "BackSpace"}
	for name, want := range codes {
		k, _ := ParseKeys(name)
		if got, _ := evdevKey(k[0]); got != want {
			t.Errorf("evdev %s = %d, want %d", name, got, want)
		}
	}
	for name, want := range syms {
		k, _ := ParseKeys(name)
		if got, _ := x11Keysym(k[0]); got != want {
			t.Errorf("keysym %s = %q, want %q", name, got, want)
		}
	}
	// Extended variants from a keyboard grab, and the scan code fallback.
	for _, c := range []struct {
		k    Key
		code uint16
		sym  string
	}{{Key{0x0D, true}, 96, "KP_Enter"}, {Key{0x11, true}, 97, "Control_R"}, {Key{0x12, true}, 100, "Alt_R"},
		{Key{0xA1, false}, 54, "Shift_R"}, {Key{0x60, false}, 82, "KP_0"}} {
		if got, _ := evdevKey(c.k); got != c.code {
			t.Errorf("evdev %+v = %d", c.k, got)
		}
		if got, _ := x11Keysym(c.k); got != c.sym {
			t.Errorf("keysym %+v = %q", c.k, got)
		}
	}
	if c, ok := evdevKeyScan(Key{VK: 0xFF}, 30); !ok || c != 30 {
		t.Errorf("scan fallback = %d %v", c, ok)
	}
	if _, ok := evdevKeyScan(Key{VK: 0xFF, Ext: true}, 30); ok {
		t.Error("extended scan codes aren't evdev codes")
	}
}

func TestUSKey(t *testing.T) {
	for _, c := range []struct {
		r     rune
		code  uint16
		shift bool
	}{{'a', 30, false}, {'A', 30, true}, {'7', 8, false}, {'&', 8, true}, {'!', 2, true}, {')', 11, true},
		{'_', 12, true}, {'?', 53, true}, {'"', 40, true}, {' ', 57, false}, {'\n', 28, false}, {'~', 41, true}} {
		code, shift, ok := usKey(c.r)
		if !ok || code != c.code || shift != c.shift {
			t.Errorf("%q = %d %v %v", c.r, code, shift, ok)
		}
	}
	for _, r := range []rune{'é', '€', '中', '\x01'} {
		if _, _, ok := usKey(r); ok {
			t.Errorf("%q has no US key", r)
		}
	}
}

func TestTextKeysym(t *testing.T) {
	for r, want := range map[rune]uint32{'a': 0x61, 'Z': 0x5a, ' ': 0x20, 'é': 0xe9, '€': 0x010020ac, '中': 0x01004e2d,
		'\n': 0xff0d, '\t': 0xff09, '\x01': 0, 0x7f: 0, 0x85: 0} {
		if got := textKeysym(r); got != want {
			t.Errorf("%q = %#x, want %#x", r, got, want)
		}
	}
	if normalizeNewlines("a\r\nb\rc\n") != "a\nb\nc\n" {
		t.Error("newlines")
	}
}

func TestXdotoolRuns(t *testing.T) {
	m := Monitor{X: 1920, Y: 0, Width: 1000, Height: 500}
	ctrlC, _ := ParseKeys("ctrl+c")
	evs := []InputEvent{
		{Kind: "move", X: 0.5, Y: 1},
		{Kind: "click", Button: "right", Count: 2},
		{Kind: "rel", DX: -5, DY: 3},
		{Kind: "scroll", DY: 2, DX: -1},
		{Kind: "key", Keys: ctrlC},
		{Kind: "text", Text: "mousemove 1 2\r\n"},
		{Kind: "keydown", Keys: ctrlC},
		{Kind: "keyup", Keys: ctrlC},
		{Kind: "vk", Keys: []Key{{VK: 0x12, Ext: true}}, Up: true},
		{Kind: "down", Button: "middle"},
		{Kind: "up"},
	}
	got := xdotoolRuns(m, evs)
	want := []xdoRun{
		{Args: []string{"mousemove", "2420", "499", "click", "--repeat", "2", "3", "mousemove_relative", "--", "-5", "3",
			"click", "--repeat", "2", "4", "click", "--repeat", "1", "6", "key", "Control_L+c",
			"type", "--delay", "4", "--file", "-"}, Stdin: "mousemove 1 2\n"},
		{Args: []string{"keydown", "Control_L", "c", "keyup", "c", "Control_L", "keyup", "Alt_R", "mousedown", "2",
			"mouseup", "1"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if got := xdotoolRuns(m, []InputEvent{{Kind: "key", Keys: []Key{{VK: 0xFF}}}}); len(got) != 0 {
		t.Fatalf("unknown keys should be skipped: %q", got)
	}
}

func TestCapTail(t *testing.T) {
	var c capTail
	c.Write([]byte("first line\n"))
	c.Write([]byte(strings.Repeat("x", 3000) + "\nlast: boom \n"))
	if c.String() != "last: boom" || len(c.b) > 2048 {
		t.Fatalf("%q (%d bytes)", c.String(), len(c.b))
	}
}
