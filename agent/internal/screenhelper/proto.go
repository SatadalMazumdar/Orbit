// SPDX-License-Identifier: GPL-3.0-or-later

// Package screenhelper is Orbit's elevated screen helper for admin mode (PROTOCOL 48.4): a copy of Orbit that
// Windows runs as SYSTEM on the user's desktop, so remote viewers see and control elevated windows and UAC prompts
// (the secure desktop). The normal Orbit talks to it over a local named pipe with the small request/response
// protocol in this file; the helper captures and injects input through the platform package, following the input
// desktop. Everything here is platform independent; the Windows plumbing (task, session, pipe) is in platform.
package screenhelper

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Version is the wire protocol's version; a helper set up by another Orbit version answers with its own and is only
// used when they match.
const Version = 1

// Requests (client → helper): op byte, uint32 little-endian payload length, payload.
const (
	opHello    byte = 1 // {"v"} → {"v","pid"}
	opMonitors byte = 2 // → [Monitor]
	opOpen     byte = 3 // {"m","scale"} → {}: this connection now captures m
	opGrab     byte = 4 // → frame (binary, see writeFrame)
	opCursor   byte = 5 // {"hide"} → {}
	opInput    byte = 6 // {"m","events"} → {}
)

// Answers (helper → client): status byte, uint32 length, payload (JSON, a frame, or an error message).
const (
	stOK      byte = 0
	stErr     byte = 1
	stBlocked byte = 2 // the OS refused the input (platform.ErrInputBlocked)
)

const (
	maxRequest = 1 << 20  // a request: an input batch at most
	maxAnswer  = 64 << 20 // a frame: 8K × 4 bytes × rows, with room
	stripeRows = 16       // frames travel as stripes of this many rows; unchanged stripes aren't sent
)

// ErrProtocol: the other end spoke something else (or an incompatible version).
var ErrProtocol = errors.New("screen helper: protocol error")

func writeMsg(w io.Writer, kind byte, payload []byte) error {
	var hdr [5]byte
	hdr[0] = kind
	binary.LittleEndian.PutUint32(hdr[1:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) == 0 {
		return nil
	}
	_, err := w.Write(payload)
	return err
}

// readMsg reads one message into buf (grown as needed) and returns its kind and payload.
func readMsg(r io.Reader, limit int, buf []byte) (byte, []byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, buf, err
	}
	n := int(binary.LittleEndian.Uint32(hdr[1:]))
	if n > limit {
		return 0, buf, fmt.Errorf("%w: message of %d bytes", ErrProtocol, n)
	}
	if cap(buf) < n {
		buf = make([]byte, n)
	}
	buf = buf[:n]
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, buf, err
	}
	return hdr[0], buf, nil
}

func writeJSON(w io.Writer, kind byte, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeMsg(w, kind, b)
}

// ---- frames ------------------------------------------------------------------------------------------------

// Frame layout: W, H uint32; flags byte (1 = BGRA); then one byte per stripe of stripeRows rows (1 = changed);
// then the changed stripes' rows, W*4 bytes each, top to bottom. The first frame of a connection, and any frame
// whose size changed, has every stripe changed.

// frameEncoder keeps the last frame sent to skip unchanged stripes.
type frameEncoder struct {
	prev []byte
	w, h int
	bgra bool
	out  []byte
}

// encode builds the answer for a frame of w×h pixels (rows stride bytes apart in pix).
func (e *frameEncoder) encode(pix []byte, stride, w, h int, bgra bool) []byte {
	row := w * 4
	full := e.w != w || e.h != h || e.bgra != bgra || len(e.prev) != row*h
	if full {
		e.prev = make([]byte, row*h)
		e.w, e.h, e.bgra = w, h, bgra
	}
	stripes := (h + stripeRows - 1) / stripeRows
	out := append(e.out[:0], 0, 0, 0, 0, 0, 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(out[0:], uint32(w))
	binary.LittleEndian.PutUint32(out[4:], uint32(h))
	if bgra {
		out[8] = 1
	}
	flags := len(out)
	out = append(out, make([]byte, stripes)...)
	for s := range stripes {
		y0, y1 := s*stripeRows, min((s+1)*stripeRows, h)
		changed := full
		for y := y0; y < y1 && !changed; y++ {
			changed = !bytes.Equal(pix[y*stride:y*stride+row], e.prev[y*row:(y+1)*row])
		}
		if !changed {
			continue
		}
		out[flags+s] = 1
		for y := y0; y < y1; y++ {
			src := pix[y*stride : y*stride+row]
			copy(e.prev[y*row:], src)
			out = append(out, src...)
		}
	}
	e.out = out
	return out
}

// frameDecoder applies answers onto the frame the client holds.
type frameDecoder struct {
	pix  []byte
	w, h int
	bgra bool
}

func (d *frameDecoder) decode(b []byte) error {
	if len(b) < 9 {
		return fmt.Errorf("%w: short frame", ErrProtocol)
	}
	w, h := int(binary.LittleEndian.Uint32(b[0:])), int(binary.LittleEndian.Uint32(b[4:]))
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return fmt.Errorf("%w: frame of %dx%d", ErrProtocol, w, h)
	}
	row := w * 4
	if d.w != w || d.h != h {
		d.pix = make([]byte, row*h)
		d.w, d.h = w, h
	}
	d.bgra = b[8] == 1
	stripes := (h + stripeRows - 1) / stripeRows
	if len(b) < 9+stripes {
		return fmt.Errorf("%w: short frame", ErrProtocol)
	}
	flags, data := b[9:9+stripes], b[9+stripes:]
	for s, f := range flags {
		if f == 0 {
			continue
		}
		y0, y1 := s*stripeRows, min((s+1)*stripeRows, h)
		n := (y1 - y0) * row
		if len(data) < n {
			return fmt.Errorf("%w: short frame", ErrProtocol)
		}
		copy(d.pix[y0*row:], data[:n])
		data = data[n:]
	}
	if len(data) != 0 {
		return fmt.Errorf("%w: frame has %d bytes too many", ErrProtocol, len(data))
	}
	return nil
}
