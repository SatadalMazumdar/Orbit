// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/adb"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// A phone's screen on this PC, over ADB (PROTOCOL 24). Local dashboard only: the user's own adb pairs and connects
// to the phone's Wireless debugging, screenrecord streams H.264 (cut into 20.6 video records here) and the
// injector inside the Orbit APK (started by adb as the shell user) turns clicks and keys into touches.

// Swapped by tests.
var (
	adbFinder                 = adb.DefaultFinder
	adbExec          adb.Exec = platform.HiddenCommandContext
	mirrorFlushAfter          = 40 * time.Millisecond  // a stream this quiet: the last picture is whole (a still screen sends nothing more)
	mirrorSizeWait            = 2 * time.Second        // how long the stream waits for the injector's first size
	mirrorQuickExit           = 5 * time.Second        // screenrecord gone this soon without a picture = it refused its options
	mirrorRetryWait           = time.Second            // between failed screenrecord starts
	mirrorTakeover            = 5 * time.Second        // a new viewer waits this long for the old mirror of the phone to end
	mirrorInputWrite          = 3 * time.Second        // a write into the injector blocked this long: it's stuck
	mirrorReconnect           = 6 * time.Second        // a remembered endpoint not in `adb devices`: one adb connect, this long
	mirrorTick                = 250 * time.Millisecond // keep-alives and info records are looked at this often
	mirrorLostTries           = 3                      // reconnects in a row after the phone's connection dropped mid-stream
	adbPort                   = adb.ServerPort         // Orbit's own adb server (tests: 0, adb's default)
)

const (
	mirrorDefaultKbps = 6000
	mirrorDefaultMax  = 1600
	maxMirrorEvents   = 256
	maxMirrorText     = 4096
	maxNotches        = 20.0
)

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/devices/{id}/adb", s.localOnly(s.getAdb))
		s.mux.Handle("POST /api/devices/{id}/adb/pair", s.localOnly(s.postAdbPair))
		s.mux.Handle("POST /api/devices/{id}/adb/connect", s.localOnly(s.postAdbConnect))
		s.mux.Handle("GET /api/devices/{id}/mirror/stream", s.localOnly(s.mirrorStream))
		s.mux.Handle("POST /api/devices/{id}/mirror/input", s.localOnly(s.mirrorInput))
	})
}

// ---- state ---------------------------------------------------------------------------------------------------

type mirrorState struct {
	mu   sync.Mutex
	byID map[string]*mirror // phone device id → its running mirror (one per phone)
	ver  map[string]string  // adb path → its version
}

// mirror is one phone's running mirror: the stream's lifetime and the injector's stdin.
type mirror struct {
	dev    string
	serial string
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	wg     sync.WaitGroup
	events chan injEvent

	inMu  sync.Mutex
	in    io.WriteCloser // the injector's stdin; nil = no input (inWhy says why)
	inWhy string

	qMu     sync.Mutex  // one question to the injector at a time (mirror_apps.go)
	replies chan string // the injector's answer lines (app, launched, exists, …); dropped when nobody asks
	pushMu  sync.Mutex  // one file onto the phone at a time (a free name, then the copy)
	iconMu  sync.Mutex
	icons   map[string][]byte // package → its PNG (nil = it has none), while the mirror lives
}

func (s *Server) adbClient() adb.Client {
	return adb.Client{Path: adbFinder().Find(s.cfg.Get().AdbPath), Exec: adbExec, Port: adbPort}
}

// adbVersion caches `adb version` per binary.
func (s *Server) adbVersion(ctx context.Context, c adb.Client) string {
	ms := &s.ext().mirror
	ms.mu.Lock()
	v, ok := ms.ver[c.Path]
	ms.mu.Unlock()
	if ok {
		return v
	}
	v, err := c.Version(ctx)
	if err != nil {
		return ""
	}
	ms.mu.Lock()
	if ms.ver == nil {
		ms.ver = map[string]string{}
	}
	ms.ver[c.Path] = v
	ms.mu.Unlock()
	return v
}

func (s *Server) mirrorOf(dev string) *mirror {
	ms := &s.ext().mirror
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return ms.byID[dev]
}

// startMirror makes m the phone's mirror; a running one ends first (the newest viewer wins).
func (s *Server) startMirror(parent context.Context, dev, serial string) *mirror {
	ctx, cancel := context.WithCancel(parent)
	m := &mirror{dev: dev, serial: serial, ctx: ctx, cancel: cancel, done: make(chan struct{}), events: make(chan injEvent, 32), inWhy: "starting",
		replies: make(chan string, 256)}
	ms := &s.ext().mirror
	ms.mu.Lock()
	if ms.byID == nil {
		ms.byID = map[string]*mirror{}
	}
	old := ms.byID[dev]
	ms.byID[dev] = m
	ms.mu.Unlock()
	if old != nil {
		old.cancel()
		select {
		case <-old.done:
		case <-time.After(mirrorTakeover):
		}
	}
	return m
}

// endMirror stops the mirror's processes and waits for them (no orphans left behind).
func (s *Server) endMirror(m *mirror) {
	m.cancel()
	m.setInput(nil, "the mirror ended")
	m.wg.Wait()
	ms := &s.ext().mirror
	ms.mu.Lock()
	if ms.byID[m.dev] == m {
		delete(ms.byID, m.dev)
	}
	ms.mu.Unlock()
	close(m.done)
}

// stopMirror ends the phone's mirror, if any (DELETE …/adb).
func (s *Server) stopMirror(dev string) {
	if m := s.mirrorOf(dev); m != nil {
		m.cancel()
		select {
		case <-m.done:
		case <-time.After(mirrorTakeover):
		}
	}
}

func (m *mirror) setInput(in io.WriteCloser, why string) {
	m.inMu.Lock()
	old := m.in
	m.in, m.inWhy = in, why
	m.inMu.Unlock()
	if old != nil && old != in {
		old.Close()
	}
}

var errNoInput = errors.New("no input")

// inputIdle: no injector is attached (it ended or never started), so a new one may start.
func (m *mirror) inputIdle() bool {
	m.inMu.Lock()
	defer m.inMu.Unlock()
	return m.in == nil && m.inWhy != "starting"
}

// send writes injector lines; a write that blocks too long closes the pipe (the injector is stuck).
func (m *mirror) send(lines []string) error {
	m.inMu.Lock()
	defer m.inMu.Unlock()
	if m.in == nil {
		return fmt.Errorf("%w: %s", errNoInput, m.inWhy)
	}
	if len(lines) == 0 {
		return nil
	}
	in := m.in
	t := time.AfterFunc(mirrorInputWrite, func() { in.Close() })
	_, err := io.WriteString(in, strings.Join(lines, "\n")+"\n")
	if !t.Stop() && err == nil {
		err = errors.New("the phone stopped taking input")
	}
	if err != nil {
		m.in, m.inWhy = nil, "the phone stopped taking input"
		in.Close()
	}
	return err
}

// ---- phones and their address ----------------------------------------------------------------------------

// adbPhone is the {id} device when it's a phone; else the reply is written.
func (s *Server) adbPhone(w http.ResponseWriter, r *http.Request) (model.Device, bool) {
	d, ok := s.reg.Device(r.PathValue("id"))
	switch {
	case !ok:
		writeErr(w, http.StatusNotFound, "unknown device")
	case d.Kind != "phone" || d.Source == "accessory" || d.ParentID != "" || d.Source == "self":
		writeErr(w, http.StatusBadRequest, "only an Android phone's screen can be shown here")
	default:
		return d, true
	}
	return model.Device{}, false
}

// phoneHost: the phone's Tailscale IP, else its home-network IP, else "".
func phoneHost(d model.Device) string {
	ip := func(s string) string {
		a, err := netip.ParseAddr(strings.TrimSpace(s))
		if err != nil || a.Zone() != "" || a.IsUnspecified() || a.IsLoopback() {
			return ""
		}
		return a.Unmap().String()
	}
	var ts, lan string
	if n := d.Network; n != nil {
		ts, lan = ip(n.TailscaleIP), ip(n.LanIP)
	}
	if h := ip(d.Host); ts == "" && h != "" {
		if a, _ := netip.ParseAddr(h); IsTailscale(a) {
			ts = h
		} else if lan == "" {
			lan = h
		}
	}
	if ts != "" {
		return ts
	}
	return lan
}

// ---- setup: GET / DELETE …/adb, POST …/adb/pair, …/adb/connect ---------------------------------------------

type adbStatus struct {
	Adb       string `json:"adb"`
	Version   string `json:"version"`
	Serial    string `json:"serial"`
	Connected bool   `json:"connected"`
	State     string `json:"state"` // adb's word for it: device | offline | unauthorized | "" (not listed)
	Host      string `json:"host"`
	Mirroring bool   `json:"mirroring"`
	Error     string `json:"error,omitempty"`
}

// getAdb: is adb here, which endpoint is remembered and is it connected (a remembered one not listed is
// connected again once: adb forgets them when its server restarts).
func (s *Server) getAdb(w http.ResponseWriter, r *http.Request) {
	d, found := s.adbPhone(w, r)
	if !found {
		return
	}
	c := s.adbClient()
	st := adbStatus{Adb: c.Path, Serial: s.cfg.Get().Adb[d.ID], Host: phoneHost(d), Mirroring: s.mirrorOf(d.ID) != nil}
	if c.Path != "" {
		st.Version = s.adbVersion(r.Context(), c)
		if st.Serial != "" {
			state, err := c.State(r.Context(), st.Serial)
			if err == nil && state == "" {
				ctx, cancel := context.WithTimeout(r.Context(), mirrorReconnect)
				if c.Connect(ctx, st.Serial) == nil {
					state, err = c.State(r.Context(), st.Serial)
				}
				cancel()
			}
			if err != nil {
				st.Error = err.Error()
			}
			st.State, st.Connected = state, state == "device"
		}
	}
	writeJSON(w, http.StatusOK, st)
}

// adbReady: adb and the phone's address, else the reply is written (409).
func (s *Server) adbReady(w http.ResponseWriter, d model.Device) (adb.Client, string, bool) {
	c := s.adbClient()
	host := phoneHost(d)
	switch {
	case c.Path == "":
		writeErr(w, http.StatusConflict, "adb isn't on this PC — install Android platform-tools")
	case host == "":
		writeErr(w, http.StatusConflict, nameOrID(d)+" has no IP address Orbit knows of yet")
	default:
		return c, host, true
	}
	return c, "", false
}

func nameOrID(d model.Device) string {
	if d.Name != "" {
		return d.Name
	}
	return "The phone"
}

// postAdbPair: {"port":37099,"code":"123456"} → adb pair <host>:<port> <code>.
func (s *Server) postAdbPair(w http.ResponseWriter, r *http.Request) {
	d, found := s.adbPhone(w, r)
	if !found {
		return
	}
	var in struct {
		Port int             `json:"port"`
		Code json.RawMessage `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	code := strings.Trim(string(bytes.TrimSpace(in.Code)), `"`)
	if !adb.ValidCode(code) {
		writeErr(w, http.StatusBadRequest, "the pairing code is the six digits on the phone")
		return
	}
	c, host, ready := s.adbReady(w, d)
	if !ready {
		return
	}
	ep, err := adb.Endpoint(host, in.Port)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := c.Pair(r.Context(), ep, code); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	logf("adb: paired with %s", nameOrID(d))
	ok(w)
}

// postAdbConnect: {"port":41237} → adb connect <host>:<port>; remembered on success.
func (s *Server) postAdbConnect(w http.ResponseWriter, r *http.Request) {
	d, found := s.adbPhone(w, r)
	if !found {
		return
	}
	var in struct {
		Port int `json:"port"`
	}
	if !decode(w, r, &in) {
		return
	}
	c, host, ready := s.adbReady(w, d)
	if !ready {
		return
	}
	ep, err := adb.Endpoint(host, in.Port)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := c.Connect(r.Context(), ep); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	state, _ := c.State(r.Context(), ep)
	if state == "unauthorized" {
		writeErr(w, http.StatusBadGateway, "the phone hasn't allowed this PC — pair it first (Pair device with pairing code)")
		return
	}
	old := ""
	if _, err := s.cfg.Update(func(cf *config.Config) error {
		old = cf.Adb[d.ID]
		if cf.Adb == nil {
			cf.Adb = map[string]string{}
		}
		cf.Adb[d.ID] = ep
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "couldn't save config: "+err.Error())
		return
	}
	if old != "" && old != ep {
		go c.Disconnect(context.Background(), old)
	}
	logf("adb: connected to %s", nameOrID(d))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "serial": ep, "state": state})
}

// deleteDeviceSub serves DELETE /api/devices/manual/{id} and DELETE /api/devices/{id}/adb: net/http can't register
// both (neither pattern is more specific), so one pattern takes both. A manual device keeps the old meaning.
func (s *Server) deleteDeviceSub(w http.ResponseWriter, r *http.Request) {
	a, b := r.PathValue("a"), r.PathValue("b")
	switch {
	case a == "manual":
		r.SetPathValue("id", b)
		s.deleteManual(w, r)
	case b == "adb":
		r.SetPathValue("id", a)
		s.deleteAdb(w, r)
	default:
		writeErr(w, http.StatusNotFound, "not found")
	}
}

// deleteAdb: end the mirror, disconnect and forget the endpoint.
func (s *Server) deleteAdb(w http.ResponseWriter, r *http.Request) {
	d, found := s.adbPhone(w, r)
	if !found {
		return
	}
	s.stopMirror(d.ID)
	serial := s.cfg.Get().Adb[d.ID]
	if c := s.adbClient(); serial != "" && c.Path != "" {
		c.Disconnect(r.Context(), serial)
	}
	if serial != "" {
		if _, err := s.cfg.Update(func(cf *config.Config) error { delete(cf.Adb, d.ID); return nil }); err != nil {
			writeErr(w, http.StatusInternalServerError, "couldn't save config: "+err.Error())
			return
		}
	}
	ok(w)
}

// ---- input: POST …/mirror/input ----------------------------------------------------------------------------

// mirrorEvent is one input event of the viewer (PROTOCOL 24).
type mirrorEvent struct {
	T  string  `json:"t"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	DX float64 `json:"dx"`
	DY float64 `json:"dy"`
	K  string  `json:"k"`
	S  string  `json:"s"`
}

var mirrorKeys = map[string]bool{
	"back": true, "home": true, "recents": true, "power": true, "volume_up": true, "volume_down": true, "enter": true, "del": true,
	"tab": true, "esc": true, "left": true, "right": true, "up": true, "down": true, "menu": true, "notifications": true,
}

func unit(v float64) string {
	if math.IsNaN(v) {
		v = 0
	}
	return strconv.FormatFloat(min(max(v, 0), 1), 'f', 4, 64)
}

func notches(v float64) string {
	if math.IsNaN(v) {
		v = 0
	}
	return strconv.FormatFloat(min(max(v, -maxNotches), maxNotches), 'f', 2, 64)
}

// injectorLines turns events into the injector's lines (PROTOCOL 24), all or nothing.
func injectorLines(evs []mirrorEvent) ([]string, error) {
	if len(evs) > maxMirrorEvents {
		return nil, fmt.Errorf("at most %d events at a time", maxMirrorEvents)
	}
	out := make([]string, 0, len(evs))
	for i, e := range evs {
		switch e.T {
		case "down", "move", "up":
			out = append(out, e.T+" "+unit(e.X)+" "+unit(e.Y))
		case "scroll":
			if e.DX == 0 && e.DY == 0 {
				continue
			}
			out = append(out, "scroll "+unit(e.X)+" "+unit(e.Y)+" "+notches(e.DX)+" "+notches(e.DY))
		case "key":
			if !mirrorKeys[e.K] {
				return nil, fmt.Errorf("event %d: unknown key %q", i, e.K)
			}
			out = append(out, "key "+e.K)
		case "text":
			if len(e.S) > maxMirrorText {
				return nil, fmt.Errorf("event %d: text is at most 4 KB", i)
			}
			if e.S == "" {
				continue
			}
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			enc.Encode(e.S) // one line: newlines are escaped
			out = append(out, "text "+strings.TrimRight(b.String(), "\n"))
		case "rotate":
			out = append(out, "rotate")
		default:
			return nil, fmt.Errorf("event %d: unknown type %q", i, e.T)
		}
	}
	return out, nil
}

func (s *Server) mirrorInput(w http.ResponseWriter, r *http.Request) {
	m := s.mirrorOf(r.PathValue("id"))
	if m == nil {
		writeErr(w, http.StatusConflict, "the phone's screen isn't open")
		return
	}
	var in struct {
		Events []mirrorEvent `json:"events"`
	}
	if !decode(w, r, &in) {
		return
	}
	lines, err := injectorLines(in.Events)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := m.send(lines); err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, errNoInput) {
			code = http.StatusConflict
		}
		writeErr(w, code, strings.TrimPrefix(err.Error(), errNoInput.Error()+": "))
		return
	}
	ok(w)
}

// ---- the injector --------------------------------------------------------------------------------------------

type injEvent struct {
	kind string // ready | size | error | gone (no input: msg says why)
	w, h int
	rot  int
	msg  string
}

// parseInjectorLine reads one line of the injector's stdout; ok=false for anything else (pong, noise).
func parseInjectorLine(l string) (injEvent, bool) {
	l = strings.TrimSpace(l)
	verb, rest, _ := strings.Cut(l, " ")
	switch verb {
	case "ready":
		return injEvent{kind: "ready"}, rest == ""
	case "size":
		f := strings.Fields(rest)
		if len(f) != 3 {
			return injEvent{}, false
		}
		w, e1 := strconv.Atoi(f[0])
		h, e2 := strconv.Atoi(f[1])
		rot, e3 := strconv.Atoi(f[2])
		if e1 != nil || e2 != nil || e3 != nil || w < 16 || h < 16 || w > 16384 || h > 16384 || rot < 0 || rot > 3 {
			return injEvent{}, false
		}
		return injEvent{kind: "size", w: w, h: h, rot: rot}, true
	case "error":
		msg := strings.TrimSpace(rest)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return injEvent{kind: "error", msg: cleanTitle(msg)}, msg != ""
	}
	return injEvent{}, false
}

// injectorGone: why input stopped, from what the injector last said.
func injectorGone(lastErr, stderr string, readyOK bool) string {
	low := strings.ToLower(stderr + " " + lastErr)
	switch {
	case strings.Contains(low, "classnotfound") || strings.Contains(low, "could not find class") || strings.Contains(low, "could not find or load"):
		return "the Orbit app on the phone is too old for input — update it (the screen still shows)"
	case lastErr != "" && !readyOK:
		return "input didn't start on the phone: " + lastErr
	case !readyOK:
		if l := firstText(stderr); l != "" {
			return "input didn't start on the phone: " + l
		}
		return "input didn't start on the phone"
	}
	return "the phone stopped taking input"
}

func firstText(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			if len(l) > 200 {
				l = l[:200]
			}
			return cleanTitle(l)
		}
	}
	return ""
}

func (m *mirror) emit(e injEvent) {
	select {
	case m.events <- e:
	case <-m.ctx.Done():
	}
}

// runInjector starts the injector, hands its stdin to input and its events to the stream, until it exits or the
// mirror ends.
func (m *mirror) runInjector(c adb.Client) {
	defer m.wg.Done()
	gone := func(why string) {
		m.setInput(nil, why)
		m.emit(injEvent{kind: "gone", msg: why})
	}
	apk, err := c.PackagePath(m.ctx, m.serial)
	if err != nil {
		if m.ctx.Err() != nil {
			return
		}
		if errors.Is(err, adb.ErrNotInstalled) {
			gone("the Orbit app isn't on the phone, so this is view only — install it for touch and keys")
		} else {
			gone("input isn't available: " + err.Error())
		}
		return
	}
	cmd, err := c.Injector(m.ctx, m.serial, apk)
	if err != nil {
		gone("input isn't available: " + err.Error())
		return
	}
	stdin, err1 := cmd.StdinPipe()
	stdout, err2 := cmd.StdoutPipe()
	var stderr capBuf
	cmd.Stderr = &stderr
	if err := errors.Join(err1, err2); err != nil {
		gone("input isn't available: " + err.Error())
		return
	}
	if err := cmd.Start(); err != nil {
		gone("input isn't available: " + err.Error())
		return
	}
	m.setInput(stdin, "")
	lastErr, ready := "", false
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 4096), 64<<10)
	for sc.Scan() {
		if isInjectorReply(sc.Text()) {
			m.reply(sc.Text())
			continue
		}
		e, ok := parseInjectorLine(sc.Text())
		if !ok {
			continue
		}
		switch e.kind {
		case "ready":
			ready = true
		case "error":
			lastErr = e.msg
			logf("mirror: phone input: %s", e.msg)
		}
		m.emit(e)
	}
	stdin.Close()
	io.Copy(io.Discard, stdout)
	cmd.Wait()
	if m.ctx.Err() == nil {
		gone(injectorGone(lastErr, stderr.String(), ready))
	}
}

// capBuf keeps the first 16 KB written.
type capBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (c *capBuf) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := 16<<10 - c.b.Len(); room > 0 {
		c.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (c *capBuf) String() string { c.mu.Lock(); defer c.mu.Unlock(); return c.b.String() }

// ---- the stream: GET …/mirror/stream ----------------------------------------------------------------------

// fitWithin scales w×h down to fit max on its long side, both even (screenrecord's --size).
func fitWithin(w, h, maxSide int) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	if long := max(w, h); long > maxSide {
		w, h = int(float64(w)*float64(maxSide)/float64(long)), int(float64(h)*float64(maxSide)/float64(long))
	}
	return max(2, w&^1), max(2, h&^1)
}

func intParam(v string, def, lo, hi int) int {
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return min(max(n, lo), hi)
}

func (s *Server) mirrorStream(w http.ResponseWriter, r *http.Request) {
	d, found := s.adbPhone(w, r)
	if !found {
		return
	}
	serial := s.cfg.Get().Adb[d.ID]
	c := s.adbClient()
	switch {
	case c.Path == "":
		writeErr(w, http.StatusConflict, "adb isn't on this PC — install Android platform-tools")
		return
	case serial == "":
		writeErr(w, http.StatusConflict, "not connected — set up Wireless debugging first")
		return
	}
	state, err := c.State(r.Context(), serial)
	if err == nil && state == "" {
		ctx, cancel := context.WithTimeout(r.Context(), mirrorReconnect)
		if c.Connect(ctx, serial) == nil {
			state, err = c.State(r.Context(), serial)
		}
		cancel()
	}
	if err != nil || state != "device" {
		msg := "not connected — check Wireless debugging on the phone"
		if state == "unauthorized" {
			msg = "the phone hasn't allowed this PC — pair it again"
		} else if err != nil {
			msg = "adb: " + err.Error()
		}
		writeErr(w, http.StatusConflict, msg)
		return
	}
	q := r.URL.Query()
	m := s.startMirror(r.Context(), d.ID, serial)
	defer s.endMirror(m)
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", videoType)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	rc.Flush()
	run := &mirrorRun{m: m, c: c, w: w, rc: rc, kbps: intParam(q.Get("kbps"), mirrorDefaultKbps, 500, 40000),
		maxSide: intParam(q.Get("max"), mirrorDefaultMax, 320, 4096), input: false, why: "starting"}
	logf("mirror: %s started", nameOrID(d))
	defer logf("mirror: %s ended", nameOrID(d))
	m.wg.Add(1)
	go m.runInjector(c)
	run.run(m.ctx)
}

// mirrorRun is one viewer's stream.
type mirrorRun struct {
	m       *mirror
	c       adb.Client
	w       io.Writer
	rc      *http.ResponseController
	kbps    int
	maxSide int

	sizeW, sizeH, rot int // the phone's screen from the injector (0 = not known)
	input             bool
	why               string // why there's no input

	opts    adb.RecordOpts // what the running screenrecord was started with
	sps     []byte         // the SPS of the last config sent in this screenrecord run (nil = none yet)
	t0      time.Time
	wrote   time.Time
	secAt   time.Time
	frames  int
	bytes   int
	pending bool // bytes since the last AU: flush when the stream goes quiet
}

type recEnd int

const (
	recGone    recEnd = iota // the viewer left
	recRestart               // start screenrecord again now (size change, broken stream)
	recExited                // screenrecord exited by itself
)

func (r *mirrorRun) write(typ, flags byte, parts ...[]byte) bool {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	r.rc.SetWriteDeadline(time.Now().Add(frameWrite))
	if _, err := r.w.Write(recHeader(typ, flags, n)); err != nil {
		return false
	}
	for _, p := range parts {
		if _, err := r.w.Write(p); err != nil {
			return false
		}
	}
	if r.rc.Flush() != nil {
		return false
	}
	r.wrote, r.bytes = time.Now(), r.bytes+n+8
	return true
}

func (r *mirrorRun) info(v map[string]any) bool {
	b, _ := json.Marshal(v)
	return r.write(recInfo, 0, b)
}

// event handles one injector event; false when the viewer is gone, restart when screenrecord must follow a new size.
func (r *mirrorRun) event(e injEvent) (alive, restart bool) {
	switch e.kind {
	case "ready":
		r.input, r.why = true, ""
		return r.info(map[string]any{"input": true}), false
	case "size":
		changed := e.w != r.sizeW || e.h != r.sizeH
		r.sizeW, r.sizeH, r.rot = e.w, e.h, e.rot
		if !changed {
			return true, false
		}
		w, h := fitWithin(e.w, e.h, r.maxSide)
		return true, w != r.opts.W || h != r.opts.H
	case "error":
		return r.info(map[string]any{"error": e.msg}), false
	case "gone":
		r.input, r.why = false, e.msg
		return r.info(map[string]any{"input": false, "why": e.msg}), false
	}
	return true, false
}

// tick: keep-alive and the once-a-second info record; false when the viewer is gone.
func (r *mirrorRun) tick(now time.Time) bool {
	if el := now.Sub(r.secAt); el >= time.Second {
		v := map[string]any{"fps": int(math.Round(float64(r.frames) / el.Seconds())), "kbps": int(float64(r.bytes) * 8 / 1000 / el.Seconds()), "input": r.input}
		if !r.input && r.why != "" {
			v["why"] = r.why
		}
		r.frames, r.bytes, r.secAt = 0, 0, now
		if !r.info(v) {
			return false
		}
	}
	if now.Sub(r.wrote) >= videoKeep {
		return r.write(recKeep, 0)
	}
	return true
}

// wait passes d while handling injector events and keep-alives; false when the viewer is gone.
func (r *mirrorRun) wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	tk := time.NewTicker(mirrorTick)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		case e := <-r.m.events:
			if alive, _ := r.event(e); !alive {
				return false
			}
		case now := <-tk.C:
			if !r.tick(now) {
				return false
			}
		}
	}
}

// waitSize waits a little for the injector's first size (or its failure), so screenrecord starts fitted.
func (r *mirrorRun) waitSize(ctx context.Context) bool {
	t := time.NewTimer(mirrorSizeWait)
	defer t.Stop()
	for r.sizeW == 0 {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		case e := <-r.m.events:
			if alive, _ := r.event(e); !alive {
				return false
			}
			if e.kind == "gone" {
				return true
			}
		}
	}
	return true
}

func (r *mirrorRun) run(ctx context.Context) {
	now := time.Now()
	r.t0, r.wrote, r.secAt = now, now, now
	r.c.StopRecorder(ctx, r.m.serial) // one left over from a cut stream holds the phone's encoder
	if !r.waitSize(ctx) {
		return
	}
	timeLimit, noSize, fails, lost := true, false, 0, 0
	for ctx.Err() == nil {
		r.opts = adb.RecordOpts{Kbps: r.kbps, TimeLimit: timeLimit}
		if !noSize {
			r.opts.W, r.opts.H = fitWithin(r.sizeW, r.sizeH, r.maxSide)
		}
		start := time.Now()
		end, frames, out := r.record(ctx)
		switch {
		case end == recGone:
			return
		case end == recRestart || frames > 0:
			fails, lost = 0, 0
			continue
		case adb.Lost(out): // the connection dropped (adb's server restarted, Wi-Fi blinked): connect again
			if lost++; lost > mirrorLostTries {
				r.fatal("Lost the connection to the phone. Check that Wireless debugging is still on, then reconnect.", out)
				return
			}
			logf("mirror: the connection to the phone dropped (%s), reconnecting", firstText(out))
			r.info(map[string]any{"error": "Reconnecting to the phone…"})
			if !r.reconnect(ctx) {
				return
			}
			continue
		case adb.Crashed(out): // screenrecord crashed on the phone: clear any left over and try again (counts)
			r.c.StopRecorder(ctx, r.m.serial)
		case time.Since(start) < mirrorQuickExit && timeLimit: // older Androids: --time-limit must be 1–180
			timeLimit = false
			continue
		case time.Since(start) < mirrorQuickExit && !noSize && r.opts.W > 0:
			noSize = true
			continue
		}
		if fails++; fails >= 3 {
			msg := "The phone’s screen recorder didn’t start."
			if adb.Crashed(out) {
				msg = "The phone’s screen recorder keeps crashing. Unlock the phone, close other screen recorders, then reconnect."
			}
			r.fatal(msg, out)
			return
		}
		if !r.wait(ctx, mirrorRetryWait) {
			return
		}
	}
}

// fatal ends the stream with msg (the viewer shows it with Reconnect); adb's own words go to the log.
func (r *mirrorRun) fatal(msg, out string) {
	if l := firstText(out); l != "" {
		logf("mirror: %s (%s)", msg, l)
	} else {
		logf("mirror: %s", msg)
	}
	r.info(map[string]any{"error": msg, "fatal": true})
}

// reconnect waits a moment, connects to the phone again and restarts input if it went with the connection; false
// when the viewer left.
func (r *mirrorRun) reconnect(ctx context.Context) bool {
	if !r.wait(ctx, mirrorRetryWait) {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, mirrorReconnect)
	err := r.c.Connect(cctx, r.m.serial)
	cancel()
	if err != nil {
		logf("mirror: reconnecting: %v", err)
		return ctx.Err() == nil
	}
	if !r.input && r.m.inputIdle() {
		r.m.wg.Add(1)
		go r.m.runInjector(r.c)
	}
	return ctx.Err() == nil
}

// record runs screenrecord once and streams what it sends: a config (from the SPS) before the first key frame,
// then frames. It returns how it ended, the pictures sent and (when none) the start of its output.
func (r *mirrorRun) record(ctx context.Context) (end recEnd, frames int, head string) {
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd, err := r.c.ScreenRecord(rctx, r.m.serial, r.opts)
	if err != nil {
		return recExited, 0, err.Error()
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return recExited, 0, err.Error()
	}
	var stderr capBuf
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return recExited, 0, err.Error()
	}
	chunks := make(chan []byte, 16)
	go func() {
		defer close(chunks)
		for {
			b := make([]byte, 64<<10)
			n, err := stdout.Read(b)
			if n > 0 {
				select {
				case chunks <- b[:n]:
				case <-rctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	defer func() {
		cancel()
		for range chunks {
		}
		cmd.Wait()
		if frames == 0 {
			head += stderr.String()
		}
	}()
	var sp adb.Splitter
	var raw []byte // the first bytes, for the message when nothing decodable came
	r.sps = nil
	idle := time.NewTimer(time.Hour)
	defer idle.Stop()
	tk := time.NewTicker(mirrorTick)
	defer tk.Stop()
	send := func(aus []adb.AU) bool {
		for _, au := range aus {
			sent, ok := r.frame(au)
			if !ok {
				return false
			}
			if sent {
				frames++
			}
		}
		return true
	}
	for {
		select {
		case <-ctx.Done():
			return recGone, frames, ""
		case b, ok := <-chunks:
			if !ok {
				if !send(sp.Flush()) {
					return recGone, frames, ""
				}
				return recExited, frames, string(raw)
			}
			if len(raw) < 2048 {
				raw = append(raw, b[:min(len(b), 2048-len(raw))]...)
			}
			aus, broken := sp.Write(b)
			if !send(aus) {
				return recGone, frames, ""
			}
			if broken { // a picture went out cut short: start over with a key frame
				logf("mirror: H.264 stream out of step, restarting the recorder")
				return recRestart, frames, ""
			}
			idle.Reset(mirrorFlushAfter)
		case <-idle.C:
			if !send(sp.Flush()) {
				return recGone, frames, ""
			}
		case e := <-r.m.events:
			alive, restart := r.event(e)
			if !alive {
				return recGone, frames, ""
			}
			if restart {
				return recRestart, frames, ""
			}
		case now := <-tk.C:
			if !r.tick(now) {
				return recGone, frames, ""
			}
		}
	}
}

type mirrorConfig struct {
	Codec   string   `json:"codec"`
	W       int      `json:"w"`
	H       int      `json:"h"`
	FPS     int      `json:"fps"`
	Kbps    int      `json:"kbps"`
	Encoder string   `json:"encoder"`
	HW      bool     `json:"hw"`
	Target  struct{} `json:"target"`
	Rot     int      `json:"rot"`
}

// frame sends one access unit (a config first when its SPS is new); sent=false when it was held back (nothing to
// decode it with yet), ok=false when the viewer is gone.
func (r *mirrorRun) frame(au adb.AU) (sent, ok bool) {
	if au.SPS == nil {
		return false, true
	}
	if r.sps == nil || !bytes.Equal(au.SPS, r.sps) {
		if !au.Key {
			return false, true // wait for the key frame that goes with it
		}
		w, h, err := adb.SPSSize(au.SPS)
		if err != nil {
			return false, true
		}
		codec := platform.AVCCodec(au.Data)
		if codec == "" {
			codec = fmt.Sprintf("avc1.%02X%02X%02X", au.SPS[1], au.SPS[2], au.SPS[3])
		}
		b, _ := json.Marshal(mirrorConfig{Codec: codec, W: w, H: h, FPS: 60, Kbps: r.kbps, Encoder: "Android screenrecord", HW: true, Rot: r.rot})
		if !r.write(recConfig, 0, b) {
			return false, false
		}
		r.sps = au.SPS
	}
	var ms [4]byte
	binary.BigEndian.PutUint32(ms[:], uint32(time.Since(r.t0).Milliseconds()))
	flags := byte(0)
	if au.Key {
		flags = 1
	}
	if !r.write(recFrame, flags, ms[:], au.Data) {
		return false, false
	}
	r.frames++
	return true, true
}
