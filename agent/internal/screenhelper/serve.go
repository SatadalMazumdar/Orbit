// SPDX-License-Identifier: GPL-3.0-or-later

package screenhelper

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"runtime"

	"orbit/internal/platform"
)

// Backend captures and injects input in the helper (platform's, following the input desktop; tests use fakes).
type Backend interface {
	Monitors() ([]platform.Monitor, error)
	Open(m platform.Monitor, scale float64) (platform.Grabber, error)
	Input(m platform.Monitor, evs []platform.InputEvent) error
}

type openReq struct {
	M     platform.Monitor `json:"m"`
	Scale float64          `json:"scale"`
}

type inputReq struct {
	M      platform.Monitor      `json:"m"`
	Events []platform.InputEvent `json:"events"`
}

type hello struct {
	V   int `json:"v"`
	PID int `json:"pid,omitempty"`
}

// Serve answers one client connection until it closes. The connection is served on one locked OS thread: GDI
// objects and the thread's desktop (switched to the input desktop by the backend) belong to it. The thread is
// thrown away afterwards (never unlocked), so a switched desktop doesn't leak into other goroutines.
func Serve(rw io.ReadWriter, b Backend) error {
	runtime.LockOSThread()
	var g platform.Grabber
	defer func() {
		if g != nil {
			g.Close()
		}
	}()
	var enc frameEncoder
	var buf []byte
	greeted := false
	for {
		op, p, err := readMsg(rw, maxRequest, buf)
		buf = p
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		if !greeted && op != opHello {
			return fmt.Errorf("%w: no hello", ErrProtocol)
		}
		var werr error
		switch op {
		case opHello:
			var h hello
			if json.Unmarshal(p, &h) != nil || h.V != Version {
				writeMsg(rw, stErr, []byte(fmt.Sprintf("the screen helper speaks version %d", Version)))
				return fmt.Errorf("%w: client version %d", ErrProtocol, h.V)
			}
			greeted = true
			werr = writeJSON(rw, stOK, hello{V: Version, PID: os.Getpid()})
		case opMonitors:
			mons, err := b.Monitors()
			if err != nil {
				werr = writeMsg(rw, stErr, []byte(err.Error()))
			} else {
				werr = writeJSON(rw, stOK, mons)
			}
		case opOpen:
			var o openReq
			if err := json.Unmarshal(p, &o); err != nil {
				return fmt.Errorf("%w: %v", ErrProtocol, err)
			}
			if g != nil {
				g.Close()
				g = nil
			}
			enc = frameEncoder{}
			ng, err := b.Open(o.M, o.Scale)
			if err != nil {
				werr = writeMsg(rw, stErr, []byte(err.Error()))
			} else {
				g = ng
				werr = writeMsg(rw, stOK, nil)
			}
		case opGrab:
			if g == nil {
				werr = writeMsg(rw, stErr, []byte("no screen opened"))
				break
			}
			f, err := grab(g)
			if err != nil {
				werr = writeMsg(rw, stErr, []byte(err.Error()))
			} else {
				werr = writeMsg(rw, stOK, enc.encode(f.Pix, f.Stride, f.W, f.H, f.BGRA))
			}
		case opCursor:
			var c struct {
				Hide bool `json:"hide"`
			}
			json.Unmarshal(p, &c)
			if h, ok := g.(platform.CursorHider); ok {
				h.HideCursor(c.Hide)
			}
			werr = writeMsg(rw, stOK, nil)
		case opInput:
			var in inputReq
			if err := json.Unmarshal(p, &in); err != nil {
				return fmt.Errorf("%w: %v", ErrProtocol, err)
			}
			switch err := b.Input(in.M, in.Events); {
			case err == nil:
				werr = writeMsg(rw, stOK, nil)
			case errors.Is(err, platform.ErrInputBlocked):
				werr = writeMsg(rw, stBlocked, []byte(err.Error()))
			default:
				werr = writeMsg(rw, stErr, []byte(err.Error()))
			}
		default:
			return fmt.Errorf("%w: op %d", ErrProtocol, op)
		}
		if werr != nil {
			return werr
		}
	}
}

// grab takes a frame without converting it when the grabber can.
func grab(g platform.Grabber) (platform.Frame, error) {
	if rg, ok := g.(platform.RawGrabber); ok {
		return rg.GrabRaw()
	}
	img, err := g.Grab()
	if err != nil {
		return platform.Frame{}, err
	}
	return rgbaFrame(img), nil
}

func rgbaFrame(img *image.RGBA) platform.Frame {
	b := img.Bounds()
	return platform.Frame{Pix: img.Pix, Stride: img.Stride, W: b.Dx(), H: b.Dy()}
}
