// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// Pure parts of Linux screen view and control (PROTOCOL 15; screen_linux.go, portal_linux.go, uinput_linux.go,
// x11_linux.go), untagged so every build tests them: backend choice, xrandr/xdpyinfo parsing, monitor ordering,
// the Windows virtual-key → evdev keycode and → X keysym tables, US-layout text over evdev, xdg-desktop-portal
// request/session paths and response codes, the restore-token file, the capture command lines (ffmpeg x11grab,
// GStreamer ximagesrc / pipewiresrc), xdotool command batches, and the latest-frame triple buffer.

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Screen backends.
const (
	screenPortal = "portal" // Wayland: xdg-desktop-portal ScreenCast/RemoteDesktop + PipeWire
	screenX11    = "x11"    // X11: ffmpeg x11grab + xdotool
)

// screenBackendFrom picks the backend from the environment: ORBIT_SCREEN=x11|portal overrides (testing, or an X11
// desktop that sets odd variables), else the session kind. "" = no graphical session.
func screenBackendFrom(getenv func(string) string) string {
	switch strings.ToLower(strings.TrimSpace(getenv("ORBIT_SCREEN"))) {
	case "x11":
		return screenX11
	case "portal", "wayland":
		return screenPortal
	}
	switch sessionKindFrom(getenv) {
	case SessionWayland:
		return screenPortal
	case SessionX11:
		return screenX11
	}
	return ""
}

// ---- monitors ------------------------------------------------------------------------------------------

// xrandrLine matches one monitor of `xrandr --listmonitors`: " 0: +*eDP-1 1920/344x1080/194+0+0  eDP-1"
// ('+' = automatic, '*' = primary; a negative offset prints as "+-1280").
var xrandrLine = regexp.MustCompile(`^\s*\d+:\s+([+*]*)(\S+)\s+(\d+)/\d+x(\d+)/\d+([+-]-?\d+)([+-]-?\d+)`)

// parseXrandrMonitors reads `xrandr --listmonitors`, ordered by orderMonitors.
func parseXrandrMonitors(out string) []Monitor {
	var ms []Monitor
	for line := range strings.SplitSeq(out, "\n") {
		g := xrandrLine.FindStringSubmatch(line)
		if g == nil {
			continue
		}
		w, _ := strconv.Atoi(g[3])
		h, _ := strconv.Atoi(g[4])
		x, _ := strconv.Atoi(strings.TrimPrefix(g[5], "+"))
		y, _ := strconv.Atoi(strings.TrimPrefix(g[6], "+"))
		if w > 0 && h > 0 {
			ms = append(ms, Monitor{X: x, Y: y, Width: w, Height: h, Primary: strings.Contains(g[1], "*")})
		}
	}
	return orderMonitors(ms)
}

var xdpyDims = regexp.MustCompile(`dimensions:\s+(\d+)x(\d+) pixels`)

// parseXdpyinfoSize reads the screen size from `xdpyinfo` (the fallback when xrandr has no monitor list).
func parseXdpyinfoSize(out string) (w, h int, ok bool) {
	g := xdpyDims.FindStringSubmatch(out)
	if g == nil {
		return 0, 0, false
	}
	w, _ = strconv.Atoi(g[1])
	h, _ = strconv.Atoi(g[2])
	return w, h, w > 0 && h > 0
}

// compareMonitors orders primary first, then left to right, then top to bottom.
func compareMonitors(a, b Monitor) int {
	if a.Primary != b.Primary {
		if a.Primary {
			return -1
		}
		return 1
	}
	if a.X != b.X {
		return cmp.Compare(a.X, b.X)
	}
	return cmp.Compare(a.Y, b.Y)
}

// markPrimary leaves exactly one primary: the first one marked, else the one at the origin, else the first.
func markPrimary(ms []Monitor) {
	if len(ms) == 0 {
		return
	}
	p := slices.IndexFunc(ms, func(m Monitor) bool { return m.Primary })
	if p < 0 {
		p = max(slices.IndexFunc(ms, func(m Monitor) bool { return m.X == 0 && m.Y == 0 }), 0)
	}
	for i := range ms {
		ms[i].Primary = i == p
	}
}

// orderMonitors marks the primary, sorts (compareMonitors) and numbers the monitors.
func orderMonitors(ms []Monitor) []Monitor {
	markPrimary(ms)
	slices.SortStableFunc(ms, compareMonitors)
	for i := range ms {
		ms[i].Index = i
	}
	return ms
}

// monitorBounds is the bounding box of all monitors (the X root window; the compositor's layout on Wayland).
func monitorBounds(ms []Monitor) (x, y, w, h int) {
	if len(ms) == 0 {
		return 0, 0, 1, 1
	}
	x0, y0, x1, y1 := math.MaxInt, math.MaxInt, math.MinInt, math.MinInt
	for _, m := range ms {
		x0, y0 = min(x0, m.X), min(y0, m.Y)
		x1, y1 = max(x1, m.X+m.Width), max(y1, m.Y+m.Height)
	}
	return x0, y0, max(x1-x0, 1), max(y1-y0, 1)
}

// sameMonitor finds m in ms by position and size, then by index.
func sameMonitor(ms []Monitor, m Monitor) int {
	if i := slices.IndexFunc(ms, func(o Monitor) bool {
		return o.X == m.X && o.Y == m.Y && o.Width == m.Width && o.Height == m.Height
	}); i >= 0 {
		return i
	}
	if m.Index >= 0 && m.Index < len(ms) {
		return m.Index
	}
	return -1
}

// scaledSize is the frame size for m at scale: round(W*scale) × round(H*scale), at least 1×1.
func scaledSize(m Monitor, scale float64) (w, h int) {
	return max(1, int(math.Round(float64(m.Width)*scale))), max(1, int(math.Round(float64(m.Height)*scale)))
}

// movePixel maps a move (x, y in 0..1 of m) to a desktop pixel through the pixel grid like the Windows build
// (x = 1 is the last pixel, not past it).
func movePixel(m Monitor, x, y float64) (px, py int) {
	x, y = min(max(x, 0), 1), min(max(y, 0), 1)
	return m.X + int(math.Round(x*float64(max(m.Width, 1)-1))), m.Y + int(math.Round(y*float64(max(m.Height, 1)-1)))
}

// absAxis maps a desktop coordinate inside [lo, lo+size) onto a 0..65535 absolute axis (uinput's pointer covers the
// whole desktop).
func absAxis(v, lo, size int) int32 {
	if size <= 1 {
		return 0
	}
	f := float64(v-lo) / float64(size-1)
	return int32(math.Round(min(max(f, 0), 1) * 65535))
}

// ---- portal --------------------------------------------------------------------------------------------

// portalStream is one PipeWire stream of a portal session: a monitor the user shared. X/Y/W/H are logical
// (compositor) coordinates; HasPos is false when the portal didn't send a position.
type portalStream struct {
	Node       uint32
	X, Y, W, H int
	HasPos     bool
}

// orderPortalStreams sorts streams like monitors (primary first: the one at the origin, else the portal's first)
// and returns their monitors.
func orderPortalStreams(ss []portalStream) []Monitor {
	type pair struct {
		s portalStream
		m Monitor
	}
	ps := make([]pair, len(ss))
	ms := make([]Monitor, len(ss))
	for i, s := range ss {
		ms[i] = Monitor{X: s.X, Y: s.Y, Width: s.W, Height: s.H}
	}
	markPrimary(ms)
	for i := range ss {
		ps[i] = pair{ss[i], ms[i]}
	}
	slices.SortStableFunc(ps, func(a, b pair) int { return compareMonitors(a.m, b.m) })
	for i := range ps {
		ss[i], ms[i] = ps[i].s, ps[i].m
		ms[i].Index = i
	}
	return ms
}

// portalSender is a bus unique name as the portal puts it in object paths: ":1.42" → "1_42".
func portalSender(unique string) string {
	return strings.ReplaceAll(strings.TrimPrefix(unique, ":"), ".", "_")
}

// portalRequestPath is the Request object the portal creates for handle_token (subscribe before calling).
func portalRequestPath(unique, token string) string {
	return "/org/freedesktop/portal/desktop/request/" + portalSender(unique) + "/" + token
}

// portalSessionPath is the Session object the portal creates for session_handle_token.
func portalSessionPath(unique, token string) string {
	return "/org/freedesktop/portal/desktop/session/" + portalSender(unique) + "/" + token
}

// newPortalToken makes a handle token (object path element: letters, digits, '_').
func newPortalToken() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "orbit_" + hex.EncodeToString(b[:])
}

var errPortalCancelled = errors.New("screen sharing was declined on this PC (the sharing dialog was cancelled)")

// portalResponseErr turns a Request.Response code into an error (0 = success, 1 = the user cancelled, 2 = other).
func portalResponseErr(code uint32) error {
	switch code {
	case 0:
		return nil
	case 1:
		return errPortalCancelled
	}
	return fmt.Errorf("the screen sharing portal refused the request (response %d)", code)
}

// Portal constants (org.freedesktop.portal.ScreenCast / RemoteDesktop).
const (
	portalDeviceKeyboard = 1
	portalDevicePointer  = 2
	portalSourceMonitor  = 1
	portalCursorHidden   = 1
	portalCursorEmbedded = 2
	portalCursorMetadata = 4
	portalPersistAlways  = 2
)

// portalCursorMode picks the cursor mode from AvailableCursorModes: drawn into the frames when possible.
func portalCursorMode(available uint32) uint32 {
	switch {
	case available&portalCursorEmbedded != 0:
		return portalCursorEmbedded
	case available&portalCursorHidden != 0:
		return portalCursorHidden
	case available&portalCursorMetadata != 0:
		return portalCursorMetadata
	}
	return 0
}

// portalToken is the restore token of the last portal session, so the consent dialog isn't shown every time.
// Kind is the interface it belongs to ("remote" = RemoteDesktop, "screencast" = ScreenCast); tokens are single use.
type portalToken struct {
	Kind  string `json:"kind"`
	Token string `json:"token"`
}

// loadPortalToken reads the token file; zero when missing or unreadable.
func loadPortalToken(path string) portalToken {
	var t portalToken
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &t) == nil {
		return t
	}
	return portalToken{}
}

// savePortalToken writes the token file (0600) atomically; an empty token removes it.
func savePortalToken(path string, t portalToken) error {
	if t.Token == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".screen-portal-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if err == nil {
		err = f.Chmod(0o600)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// ---- capture command lines -----------------------------------------------------------------------------

// ffmpegX11Args captures m from the X display (DISPLAY value) at fps, scaled to w×h, as raw B G R x frames on
// stdout.
func ffmpegX11Args(display string, m Monitor, w, h, fps int, cursor bool) []string {
	a := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-f", "x11grab", "-draw_mouse", boolDigit(cursor),
		"-framerate", strconv.Itoa(fps), "-video_size", fmt.Sprintf("%dx%d", m.Width, m.Height),
		"-i", fmt.Sprintf("%s+%d,%d", display, m.X, m.Y)}
	if w != m.Width || h != m.Height {
		a = append(a, "-vf", fmt.Sprintf("scale=%d:%d:flags=area", w, h))
	}
	return append(a, "-pix_fmt", "bgr0", "-f", "rawvideo", "-")
}

// gstXimageArgs is the GStreamer fallback for X11 (no ffmpeg): ximagesrc → B G R x frames on fd outFD.
func gstXimageArgs(display string, m Monitor, w, h, fps int, cursor bool, outFD int) []string {
	return []string{"-q", "ximagesrc", "display-name=" + display, "use-damage=false", "show-pointer=" + boolWord(cursor),
		"startx=" + strconv.Itoa(m.X), "starty=" + strconv.Itoa(m.Y),
		"endx=" + strconv.Itoa(m.X+m.Width-1), "endy=" + strconv.Itoa(m.Y+m.Height-1),
		"!", fmt.Sprintf("video/x-raw,framerate=%d/1", fps),
		"!", "videoconvert", "!", "videoscale",
		"!", fmt.Sprintf("video/x-raw,format=BGRx,width=%d,height=%d", w, h),
		"!", "fdsink", "fd=" + strconv.Itoa(outFD), "sync=false"}
}

// gstPipewireArgs reads portal stream node through the PipeWire remote on fd pwFD and writes B G R x frames of w×h
// on fd outFD. The leaky queue drops frames rather than stall PipeWire when Orbit reads slowly.
func gstPipewireArgs(node uint32, w, h, pwFD, outFD int) []string {
	return []string{"-q", "pipewiresrc", "fd=" + strconv.Itoa(pwFD), "path=" + strconv.FormatUint(uint64(node), 10),
		"always-copy=true", "do-timestamp=true",
		"!", "videoconvert", "!", "videoscale",
		"!", fmt.Sprintf("video/x-raw,format=BGRx,width=%d,height=%d", w, h),
		"!", "queue", "leaky=downstream", "max-size-buffers=1", "max-size-bytes=0", "max-size-time=0",
		"!", "fdsink", "fd=" + strconv.Itoa(outFD), "sync=false"}
}

func boolDigit(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func boolWord(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// capTail keeps the last bytes a capture process wrote to stderr, for its error message.
type capTail struct{ b []byte }

func (t *capTail) Write(p []byte) (int, error) {
	const keep = 2048
	t.b = append(t.b, p...)
	if len(t.b) > keep {
		t.b = append(t.b[:0], t.b[len(t.b)-keep:]...)
	}
	return len(p), nil
}

// String is the last non-empty line, trimmed.
func (t *capTail) String() string {
	s := strings.TrimSpace(string(t.b))
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[i+1:])
	}
	return s
}

// ---- latest-frame buffer -------------------------------------------------------------------------------

// frameSlots is a triple buffer between a reader that fills frames and a grabber that hands out the latest one:
// the reader writes slot `writing` without a lock, publish makes it `ready`, take moves `ready` to `held` (what the
// caller reads until its next take). The three are always distinct. Callers serialise publish/take with a mutex.
type frameSlots struct {
	bufs                   [3][]byte
	held, ready, writing   int
	published, takenFrames int
}

func newFrameSlots() frameSlots { return frameSlots{held: -1, ready: -1} }

// writeBuf is the slot the reader fills next (size bytes).
func (s *frameSlots) writeBuf(size int) []byte {
	if len(s.bufs[s.writing]) != size {
		s.bufs[s.writing] = make([]byte, size)
	}
	return s.bufs[s.writing]
}

// publish marks the written slot as the latest frame; the reader moves on to a slot nobody holds.
func (s *frameSlots) publish() {
	old := s.ready
	s.ready = s.writing
	if old >= 0 {
		s.writing = old
	} else {
		for i := range 3 {
			if i != s.ready && i != s.held {
				s.writing = i
				break
			}
		}
	}
	s.published++
}

// take returns the latest frame (the held one again when nothing new was published); ok is false before the first.
func (s *frameSlots) take() (buf []byte, ok bool) {
	if s.ready >= 0 {
		s.held, s.ready = s.ready, -1
		s.takenFrames++
	}
	if s.held < 0 {
		return nil, false
	}
	return s.bufs[s.held], true
}

// ---- keys ----------------------------------------------------------------------------------------------

// Linux evdev key codes (linux/input-event-codes.h) used below.
const (
	evKeyEsc        = 1
	evKeyBackspace  = 14
	evKeyTab        = 15
	evKeyEnter      = 28
	evKeyLeftCtrl   = 29
	evKeyLeftShift  = 42
	evKeyRightShift = 54
	evKeyLeftAlt    = 56
	evKeySpace      = 57
	evKeyKPEnter    = 96
	evKeyRightCtrl  = 97
	evKeyRightAlt   = 100
	evKeyLeftMeta   = 125
	evKeyRightMeta  = 126
	evBtnLeft       = 0x110
	evBtnRight      = 0x111
	evBtnMiddle     = 0x112
)

// vkEvdev maps the Windows virtual keys (ParseKeys and a keyboard grab) to evdev key codes, US positions.
var vkEvdev = map[uint16]uint16{
	// letters
	'A': 30, 'B': 48, 'C': 46, 'D': 32, 'E': 18, 'F': 33, 'G': 34, 'H': 35, 'I': 23, 'J': 36, 'K': 37, 'L': 38, 'M': 50,
	'N': 49, 'O': 24, 'P': 25, 'Q': 16, 'R': 19, 'S': 31, 'T': 20, 'U': 22, 'V': 47, 'W': 17, 'X': 45, 'Y': 21, 'Z': 44,
	// digits
	'1': 2, '2': 3, '3': 4, '4': 5, '5': 6, '6': 7, '7': 8, '8': 9, '9': 10, '0': 11,
	// editing and navigation
	0x08: evKeyBackspace, 0x09: evKeyTab, 0x0D: evKeyEnter, 0x1B: evKeyEsc, 0x20: evKeySpace, 0x13: 119, // Pause
	0x14: 58, 0x21: 104, 0x22: 109, 0x23: 107, 0x24: 102, 0x25: 105, 0x26: 103, 0x27: 106, 0x28: 108, 0x2C: 99,
	0x2D: 110, 0x2E: 111, 0x5D: 127, // Menu = KEY_COMPOSE
	// modifiers (generic = left)
	0x10: evKeyLeftShift, 0x11: evKeyLeftCtrl, 0x12: evKeyLeftAlt, 0x5B: evKeyLeftMeta, 0x5C: evKeyRightMeta,
	0xA0: evKeyLeftShift, 0xA1: evKeyRightShift, 0xA2: evKeyLeftCtrl, 0xA3: evKeyRightCtrl, 0xA4: evKeyLeftAlt,
	0xA5: evKeyRightAlt,
	// numpad
	0x60: 82, 0x61: 79, 0x62: 80, 0x63: 81, 0x64: 75, 0x65: 76, 0x66: 77, 0x67: 71, 0x68: 72, 0x69: 73,
	0x6A: 55, 0x6B: 78, 0x6C: 121, 0x6D: 74, 0x6E: 83, 0x6F: 98, 0x90: 69, 0x91: 70,
	// F1–F24
	0x70: 59, 0x71: 60, 0x72: 61, 0x73: 62, 0x74: 63, 0x75: 64, 0x76: 65, 0x77: 66, 0x78: 67, 0x79: 68, 0x7A: 87,
	0x7B: 88, 0x7C: 183, 0x7D: 184, 0x7E: 185, 0x7F: 186, 0x80: 187, 0x81: 188, 0x82: 189, 0x83: 190, 0x84: 191,
	0x85: 192, 0x86: 193, 0x87: 194,
	// OEM punctuation (US positions) and the ISO key next to left Shift
	0xBA: 39, 0xBB: 13, 0xBC: 51, 0xBD: 12, 0xBE: 52, 0xBF: 53, 0xC0: 41, 0xDB: 26, 0xDC: 43, 0xDD: 27, 0xDE: 40,
	0xE2: 86,
	// browser, volume, media, launch
	0xA6: 158, 0xA7: 159, 0xA8: 173, 0xA9: 128, 0xAA: 217, 0xAB: 156, 0xAC: 172, 0xAD: 113, 0xAE: 114, 0xAF: 115,
	0xB0: 163, 0xB1: 165, 0xB2: 166, 0xB3: 164, 0xB4: 155, 0x5F: 142,
}

// evdevKey maps a virtual key to its evdev code; Ext picks the right-hand Ctrl/Alt and the keypad Enter.
func evdevKey(k Key) (uint16, bool) {
	if k.Ext {
		switch k.VK {
		case 0x0D:
			return evKeyKPEnter, true
		case 0x11:
			return evKeyRightCtrl, true
		case 0x12:
			return evKeyRightAlt, true
		}
	}
	c, ok := vkEvdev[k.VK]
	return c, ok
}

// evdevKeyScan is evdevKey with a keyboard grab's scan code as the fallback: evdev codes 1–88 are the PC/AT set 1
// scan codes of the main block.
func evdevKeyScan(k Key, scan uint16) (uint16, bool) {
	if c, ok := evdevKey(k); ok {
		return c, true
	}
	if !k.Ext && scan >= 1 && scan <= 88 {
		return scan, true
	}
	return 0, false
}

// vkKeysym maps virtual keys to X keysym names (xdotool). Letters and digits are computed in x11Keysym.
var vkKeysym = map[uint16]string{
	0x08: "BackSpace", 0x09: "Tab", 0x0D: "Return", 0x1B: "Escape", 0x20: "space", 0x13: "Pause", 0x14: "Caps_Lock",
	0x21: "Prior", 0x22: "Next", 0x23: "End", 0x24: "Home", 0x25: "Left", 0x26: "Up", 0x27: "Right", 0x28: "Down",
	0x2C: "Print", 0x2D: "Insert", 0x2E: "Delete", 0x5D: "Menu",
	0x10: "Shift_L", 0x11: "Control_L", 0x12: "Alt_L", 0x5B: "Super_L", 0x5C: "Super_R",
	0xA0: "Shift_L", 0xA1: "Shift_R", 0xA2: "Control_L", 0xA3: "Control_R", 0xA4: "Alt_L", 0xA5: "Alt_R",
	0x60: "KP_0", 0x61: "KP_1", 0x62: "KP_2", 0x63: "KP_3", 0x64: "KP_4", 0x65: "KP_5", 0x66: "KP_6", 0x67: "KP_7",
	0x68: "KP_8", 0x69: "KP_9", 0x6A: "KP_Multiply", 0x6B: "KP_Add", 0x6C: "KP_Separator", 0x6D: "KP_Subtract",
	0x6E: "KP_Decimal", 0x6F: "KP_Divide", 0x90: "Num_Lock", 0x91: "Scroll_Lock",
	0xBA: "semicolon", 0xBB: "equal", 0xBC: "comma", 0xBD: "minus", 0xBE: "period", 0xBF: "slash", 0xC0: "grave",
	0xDB: "bracketleft", 0xDC: "backslash", 0xDD: "bracketright", 0xDE: "apostrophe", 0xE2: "less",
	0xA6: "XF86Back", 0xA7: "XF86Forward", 0xA8: "XF86Refresh", 0xA9: "XF86Stop", 0xAA: "XF86Search",
	0xAB: "XF86Favorites", 0xAC: "XF86HomePage", 0xAD: "XF86AudioMute", 0xAE: "XF86AudioLowerVolume",
	0xAF: "XF86AudioRaiseVolume", 0xB0: "XF86AudioNext", 0xB1: "XF86AudioPrev", 0xB2: "XF86AudioStop",
	0xB3: "XF86AudioPlay", 0xB4: "XF86Mail", 0x5F: "XF86Sleep",
}

// x11Keysym maps a virtual key to its X keysym name; Ext picks the right-hand Ctrl/Alt and the keypad Enter.
func x11Keysym(k Key) (string, bool) {
	switch {
	case k.VK >= 'A' && k.VK <= 'Z':
		return string(rune(k.VK - 'A' + 'a')), true
	case k.VK >= '0' && k.VK <= '9':
		return string(rune(k.VK)), true
	case k.VK >= 0x70 && k.VK <= 0x87:
		return "F" + strconv.Itoa(int(k.VK-0x70+1)), true
	}
	if k.Ext {
		switch k.VK {
		case 0x0D:
			return "KP_Enter", true
		case 0x11:
			return "Control_R", true
		case 0x12:
			return "Alt_R", true
		}
	}
	s, ok := vkKeysym[k.VK]
	return s, ok
}

// usShifted: the characters typed with Shift on a US keyboard, by their unshifted key.
var usShifted = map[rune]rune{
	'!': '1', '@': '2', '#': '3', '$': '4', '%': '5', '^': '6', '&': '7', '*': '8', '(': '9', ')': '0',
	'_': '-', '+': '=', '{': '[', '}': ']', '|': '\\', ':': ';', '"': '\'', '~': '`', '<': ',', '>': '.', '?': '/',
}

var usPunct = map[rune]uint16{'-': 12, '=': 13, '[': 26, ']': 27, '\\': 43, ';': 39, '\'': 40, '`': 41, ',': 51,
	'.': 52, '/': 53, ' ': evKeySpace, '\n': evKeyEnter, '\t': evKeyTab}

// usKey maps a character to the evdev key that types it on a US layout (uinput has no Unicode): ok is false for
// characters a US keyboard has no key for.
func usKey(r rune) (code uint16, shift, ok bool) {
	switch {
	case r >= 'a' && r <= 'z':
		code, ok = vkEvdev[uint16(r-'a'+'A')]
		return code, false, ok
	case r >= 'A' && r <= 'Z':
		code, ok = vkEvdev[uint16(r)]
		return code, true, ok
	case r >= '0' && r <= '9':
		code, ok = vkEvdev[uint16(r)]
		return code, false, ok
	}
	if base, s := usShifted[r]; s {
		c, _, ok := usKey(base)
		return c, true, ok
	}
	code, ok = usPunct[r]
	return code, false, ok
}

// textKeysym is the X keysym that types r (the portal's NotifyKeyboardKeysym): Latin-1 directly, other characters
// as 0x01000000 + code point, Enter/Tab/Backspace as their function keysyms; 0 for other control characters.
func textKeysym(r rune) uint32 {
	switch r {
	case '\n', '\r':
		return 0xff0d
	case '\t':
		return 0xff09
	case '\b':
		return 0xff08
	}
	switch {
	case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r > utf8.MaxRune || r == utf8.RuneError:
		return 0
	case r < 0x100:
		return uint32(r)
	}
	return 0x01000000 + uint32(r)
}

// normalizeNewlines turns CRLF and lone CR into LF (a pasted Windows text types one Enter per line).
func normalizeNewlines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// ---- xdotool -------------------------------------------------------------------------------------------

// xdoRun is one xdotool invocation; Stdin is the text its last command (type --file -) reads.
type xdoRun struct {
	Args  []string
	Stdin string
}

var xdoButtons = map[string]string{"left": "1", "middle": "2", "right": "3"}

// xdotoolRuns turns events into as few xdotool invocations as possible: commands chain in one invocation, except
// that `type` takes every argument after it, so text ends an invocation (and is read from stdin, never parsed as
// options). Keys without an X keysym are skipped.
func xdotoolRuns(m Monitor, evs []InputEvent) []xdoRun {
	var runs []xdoRun
	var cur []string
	flush := func(text string, typing bool) {
		if typing {
			cur = append(cur, "type", "--delay", "4", "--file", "-")
		}
		if len(cur) > 0 {
			runs = append(runs, xdoRun{Args: cur, Stdin: text})
		}
		cur = nil
	}
	button := func(name string) string {
		if b, ok := xdoButtons[name]; ok {
			return b
		}
		return "1"
	}
	syms := func(keys []Key) []string {
		var out []string
		for _, k := range keys {
			if s, ok := x11Keysym(k); ok {
				out = append(out, s)
			}
		}
		return out
	}
	for _, e := range evs {
		switch e.Kind {
		case "move":
			x, y := movePixel(m, e.X, e.Y)
			cur = append(cur, "mousemove", strconv.Itoa(x), strconv.Itoa(y))
		case "rel":
			if e.DX != 0 || e.DY != 0 {
				cur = append(cur, "mousemove_relative", "--", strconv.Itoa(e.DX), strconv.Itoa(e.DY))
			}
		case "down":
			cur = append(cur, "mousedown", button(e.Button))
		case "up":
			cur = append(cur, "mouseup", button(e.Button))
		case "click":
			cur = append(cur, "click", "--repeat", strconv.Itoa(min(max(e.Count, 1), 2)), button(e.Button))
		case "scroll":
			// Windows signs: dy > 0 = wheel up (X button 4), dx > 0 = right (button 7).
			for _, s := range [][2]int{{e.DY, 4}, {-e.DY, 5}, {e.DX, 7}, {-e.DX, 6}} {
				if s[0] > 0 {
					cur = append(cur, "click", "--repeat", strconv.Itoa(min(s[0], 100)), strconv.Itoa(s[1]))
				}
			}
		case "text":
			if t := normalizeNewlines(e.Text); t != "" {
				flush(t, true)
			}
		case "vk":
			if len(e.Keys) > 0 {
				if s, ok := x11Keysym(e.Keys[0]); ok {
					cur = append(cur, map[bool]string{false: "keydown", true: "keyup"}[e.Up], s)
				}
			}
		case "key":
			if s := syms(e.Keys); len(s) > 0 {
				cur = append(cur, "key", strings.Join(s, "+"))
			}
		case "keydown":
			if s := syms(e.Keys); len(s) > 0 {
				cur = append(append(cur, "keydown"), s...)
			}
		case "keyup":
			if s := syms(e.Keys); len(s) > 0 {
				slices.Reverse(s)
				cur = append(append(cur, "keyup"), s...)
			}
		}
	}
	flush("", false)
	return runs
}
