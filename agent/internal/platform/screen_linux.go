// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

// Screen view and control on Linux (PROTOCOL 15). The backend follows the desktop session (screenBackendFrom):
//
//   - Wayland (portal_linux.go): one xdg-desktop-portal session per process, RemoteDesktop with ScreenCast sources
//     (or ScreenCast alone), shared by capture and input, its restore token kept in DataDir()/screen-portal.json so
//     the consent dialog shows once; closed after portalIdle without use and reopened on demand. Frames come from
//     the session's PipeWire streams through gst-launch-1.0 (pipewiresrc on the portal's PipeWire fd); input goes
//     through the RemoteDesktop Notify* methods, else /dev/uinput (uinput_linux.go).
//   - X11 (x11_linux.go): monitors from xrandr, frames from ffmpeg x11grab (GStreamer ximagesrc without ffmpeg),
//     input through xdotool, else /dev/uinput.
//
// Capture runs in a child process that writes fixed-size B G R x frames to a pipe; procGrabber reads them on its
// own goroutine and hands out the latest one (frameSlots). Children are killed on Close (and when Orbit dies:
// Pdeathsig).

import (
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

var errNoGraphicalSession = fmt.Errorf("screen control needs a graphical desktop session (neither WAYLAND_DISPLAY nor DISPLAY is set): %w",
	ErrUnsupported)

const (
	captureFPS     = 25               // X11 capture rate
	firstFrameWait = 8 * time.Second  // a capture process's first frame
	grabWait       = 2 * time.Second  // GrabRaw waiting for a first frame after a restart
	restartGap     = 2 * time.Second  // a dead capture process is restarted at most this often
	killWait       = 3 * time.Second  // Close waits this long for a killed process
	inputTimeout   = 10 * time.Second // one input tool run (plus typing time)
	monitorsTTL    = 2 * time.Second  // X11 monitor list cache (the server asks every second while streaming)
	toolProbeTTL   = 30 * time.Second // a missing tool is looked up again after this
)

func screenBackend() string { return screenBackendFrom(os.Getenv) }

// Monitors lists the displays, primary first, then left to right. On Wayland they are the monitors shared in the
// portal session, which starts it (the consent dialog the first time).
func Monitors() ([]Monitor, error) {
	switch screenBackend() {
	case screenPortal:
		return portalMonitors()
	case screenX11:
		return x11Monitors()
	}
	return nil, errNoGraphicalSession
}

// OpenScreen starts capturing m at scale (0 < scale <= 1); frames are round(W*scale) × round(H*scale).
func OpenScreen(m Monitor, scale float64) (Grabber, error) {
	if m.Width <= 0 || m.Height <= 0 || scale <= 0 || scale > 1 {
		return nil, errors.New("invalid monitor or scale")
	}
	w, h := scaledSize(m, scale)
	switch screenBackend() {
	case screenPortal:
		return portalOpen(m, w, h)
	case screenX11:
		return x11Open(m, w, h)
	}
	return nil, errNoGraphicalSession
}

// SendInputEvents injects evs in order; move coordinates are 0..1 of m.
func SendInputEvents(m Monitor, evs []InputEvent) error {
	if len(evs) == 0 {
		return nil
	}
	switch screenBackend() {
	case screenPortal:
		return portalInput(m, evs)
	case screenX11:
		return x11Input(m, evs)
	}
	return errNoGraphicalSession
}

// ---- tools ---------------------------------------------------------------------------------------------

var toolCache struct {
	sync.Mutex
	m map[string]toolProbe
}

type toolProbe struct {
	ok bool
	at time.Time
}

// haveTool reports whether a program (or a probe of it) works, cached; misses are probed again after toolProbeTTL
// (the user may install the package while Orbit runs).
func haveTool(key string, probe func() bool) bool {
	toolCache.Lock()
	p, ok := toolCache.m[key]
	toolCache.Unlock()
	if ok && (p.ok || time.Since(p.at) < toolProbeTTL) {
		return p.ok
	}
	r := probe()
	toolCache.Lock()
	if toolCache.m == nil {
		toolCache.m = map[string]toolProbe{}
	}
	toolCache.m[key] = toolProbe{r, time.Now()}
	toolCache.Unlock()
	return r
}

func onPath(name string) bool {
	return haveTool("path:"+name, func() bool { _, err := exec.LookPath(name); return err == nil })
}

// gstElement reports whether GStreamer has an element (gst-inspect-1.0 ships with gst-launch-1.0).
func gstElement(name string) bool {
	return haveTool("gst:"+name, func() bool {
		if _, err := exec.LookPath("gst-inspect-1.0"); err != nil {
			return onPath("gst-launch-1.0") // can't tell: let the pipeline say
		}
		cmd := exec.Command("gst-inspect-1.0", "--exists", name)
		done := make(chan error, 1)
		if err := cmd.Start(); err != nil {
			return false
		}
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			return err == nil
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			return false
		}
	})
}

// ---- capture process -----------------------------------------------------------------------------------

// launchFunc starts one capture process (cursor: draw the pointer) and returns it with the reader of its frames.
type launchFunc func(cursor bool) (*exec.Cmd, io.ReadCloser, *capTail, error)

// startCapture runs name with args; the frames come on stdout when outFD is 1, else on fd outFD (a pipe placed
// after extra in ExtraFiles, so outFD must be 3+len(extra)). extra files are the child's: closed here after start.
func startCapture(name string, args []string, extra []*os.File, outFD int) (*exec.Cmd, io.ReadCloser, *capTail, error) {
	closeExtra := func() {
		for _, f := range extra {
			f.Close()
		}
	}
	cmd := exec.Command(name, args...)
	tail := &capTail{}
	cmd.Stderr = tail
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	cmd.ExtraFiles = extra
	var out io.ReadCloser
	var w *os.File
	if outFD == 1 {
		p, err := cmd.StdoutPipe()
		if err != nil {
			closeExtra()
			return nil, nil, nil, err
		}
		out = p
	} else {
		if outFD != 3+len(extra) {
			closeExtra()
			return nil, nil, nil, fmt.Errorf("capture: fd %d isn't the next free one", outFD)
		}
		r, pw, err := os.Pipe()
		if err != nil {
			closeExtra()
			return nil, nil, nil, err
		}
		cmd.ExtraFiles = append(cmd.ExtraFiles, pw)
		out, w = r, pw
	}
	err := cmd.Start()
	closeExtra()
	if w != nil {
		w.Close()
	}
	if err != nil {
		out.Close()
		return nil, nil, nil, fmt.Errorf("couldn't start %s: %w", name, err)
	}
	return cmd, out, tail, nil
}

// grabRun is one capture process and its reader goroutine.
type grabRun struct {
	cmd      *exec.Cmd
	out      io.ReadCloser
	tail     *capTail
	first    chan struct{} // closed at the first frame
	done     chan struct{} // closed when the process exited and the reader stopped
	gotFirst bool          // guarded by procGrabber.mu
	err      error         // why it ended; read after done
}

func (r *grabRun) ended() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// stop kills the process and waits (bounded) for the reader.
func (r *grabRun) stop() {
	if r.cmd.Process != nil {
		_ = r.cmd.Process.Kill()
	}
	select {
	case <-r.done:
	case <-time.After(killWait):
	}
}

// procGrabber hands out the latest frame of a capture process, restarting it when it dies.
type procGrabber struct {
	w, h    int
	launch  launchFunc
	release func() // after Close (nil = none)
	canHide bool   // HideCursor restarts the process without the pointer

	mu      sync.Mutex
	slots   frameSlots
	run     *grabRun
	hide    bool
	closed  bool
	started time.Time
	lastErr error
	rgba    *image.RGBA
}

var (
	_ RawGrabber  = (*procGrabber)(nil)
	_ CursorHider = (*procGrabber)(nil)
)

// newProcGrabber starts the first capture process and waits for its first frame (or its death, whose stderr makes
// the error), so a missing plugin or a refused display fails OpenScreen with a clear message.
func newProcGrabber(w, h int, launch launchFunc, release func(), canHide bool) (*procGrabber, error) {
	g := &procGrabber{w: w, h: h, launch: launch, release: release, canHide: canHide, slots: newFrameSlots()}
	g.mu.Lock()
	r, err := g.startLocked()
	g.mu.Unlock()
	if err == nil {
		select {
		case <-r.first:
		case <-r.done:
			err = r.err
		case <-time.After(firstFrameWait):
			// still starting (a slow PipeWire negotiation): GrabRaw waits again
		}
	}
	if err != nil {
		g.Close()
		return nil, err
	}
	return g, nil
}

// startLocked launches a capture process and its reader. g.mu is held.
func (g *procGrabber) startLocked() (*grabRun, error) {
	g.started = time.Now()
	cmd, out, tail, err := g.launch(!g.hide)
	if err != nil {
		g.lastErr = err
		return nil, err
	}
	r := &grabRun{cmd: cmd, out: out, tail: tail, first: make(chan struct{}), done: make(chan struct{})}
	g.run = r
	go g.read(r)
	return r, nil
}

// read copies whole frames into the write slot and publishes them until the process ends.
func (g *procGrabber) read(r *grabRun) {
	size := g.w * g.h * 4
	var rerr error
	for {
		g.mu.Lock()
		buf := g.slots.writeBuf(size) // only this goroutine writes this slot; publish/take move the others
		g.mu.Unlock()
		if _, rerr = io.ReadFull(r.out, buf); rerr != nil {
			break
		}
		g.mu.Lock()
		g.slots.publish()
		first := !r.gotFirst
		r.gotFirst = true
		g.mu.Unlock()
		if first {
			close(r.first)
		}
	}
	r.out.Close()
	werr := r.cmd.Wait()
	msg := r.tail.String()
	switch {
	case msg != "":
		r.err = fmt.Errorf("%s: %s", r.cmd.Args[0], msg)
	case werr != nil:
		r.err = fmt.Errorf("%s: %v", r.cmd.Args[0], werr)
	case rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF:
		r.err = rerr
	default:
		r.err = fmt.Errorf("%s stopped", r.cmd.Args[0])
	}
	close(r.done)
}

// GrabRaw returns the latest frame (B G R x, valid until the next grab). ErrCaptureLost: the capture process died
// (it is restarted on a later call).
func (g *procGrabber) GrabRaw() (Frame, error) {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return Frame{}, errors.New("grabber closed")
	}
	r := g.run
	if r != nil && r.ended() {
		g.run, g.lastErr, r = nil, r.err, nil
	}
	if r == nil {
		if time.Since(g.started) < restartGap {
			err := g.lastErr
			g.mu.Unlock()
			return Frame{}, fmt.Errorf("%w: %v", ErrCaptureLost, err)
		}
		var err error
		if r, err = g.startLocked(); err != nil {
			g.mu.Unlock()
			return Frame{}, fmt.Errorf("%w: %v", ErrCaptureLost, err)
		}
	}
	got := r.gotFirst
	g.mu.Unlock()
	if !got {
		select {
		case <-r.first:
		case <-r.done:
			return Frame{}, fmt.Errorf("%w: %v", ErrCaptureLost, r.err)
		case <-time.After(grabWait):
			return Frame{}, errors.New("the screen capture hasn't sent a picture yet")
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	buf, ok := g.slots.take()
	if !ok {
		return Frame{}, errors.New("the screen capture hasn't sent a picture yet")
	}
	return Frame{Pix: buf, Stride: g.w * 4, W: g.w, H: g.h, BGRA: true}, nil
}

// Grab returns the latest frame as RGBA (the image is reused by the next Grab).
func (g *procGrabber) Grab() (*image.RGBA, error) {
	f, err := g.GrabRaw()
	if err != nil {
		return nil, err
	}
	if g.rgba == nil {
		g.rgba = image.NewRGBA(image.Rect(0, 0, g.w, g.h))
	}
	g.rgba.Pix = frameToRGBA(g.rgba.Pix, f)
	return g.rgba, nil
}

// HideCursor restarts the capture without (or with) the pointer when the backend draws it per process (X11); the
// portal draws it into its streams for the whole session, so there it stays.
func (g *procGrabber) HideCursor(hide bool) {
	if !g.canHide {
		return
	}
	g.mu.Lock()
	if g.closed || g.hide == hide {
		g.mu.Unlock()
		return
	}
	g.hide = hide
	r := g.run
	g.run = nil
	g.started = time.Time{} // restart on the next grab, no gap
	g.mu.Unlock()
	if r != nil {
		r.stop()
	}
}

func (g *procGrabber) Close() {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	g.closed = true
	r := g.run
	g.run = nil
	g.mu.Unlock()
	if r != nil {
		r.stop()
	}
	if g.release != nil {
		g.release()
	}
}

// runTool runs an input tool with a deadline, stdin as its input; the error carries its stderr.
func runTool(timeout time.Duration, stdin string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	tail := &capTail{}
	cmd.Stderr = tail
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("couldn't start %s: %w", name, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			if s := tail.String(); s != "" {
				return fmt.Errorf("%s: %s", name, s)
			}
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		<-done
		return fmt.Errorf("%s didn't finish within %v", name, timeout)
	}
}
