// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"orbit/internal/platform"
)

// Changed-tiles screen stream (PROTOCOL 20.5): each frame carries only the 64×64 blocks that changed since
// the last one, merged per block row into runs and JPEG-encoded one run at a time. The raw capture is compared
// as the grabber holds it; only dirty regions are converted to RGBA and encoded.

const (
	tilesType   = "application/x-orbit-tiles"
	tileBlock   = 64
	tileFullPct = 55 // more dirty than this → one full frame
	tileIdleFPS = 3
	tileHeadLen = 14 // "OT" · ver · flags · w · h · count · captureMs
	tileRecLen  = 12 // x · y · w · h · len
)

// Stream pacing; tests shorten them.
var (
	tileKeep = 2 * time.Second // an empty frame this often keeps the stream alive
	tileIdle = 3 * time.Second // without change for this long: capture at tileIdleFPS
)

// appendTileHeader appends a frame header.
func appendTileHeader(b []byte, full bool, w, h, tiles int, ms uint32) []byte {
	flags := byte(0)
	if full {
		flags = 1
	}
	b = append(b, 'O', 'T', 1, flags)
	b = binary.BigEndian.AppendUint16(b, uint16(w))
	b = binary.BigEndian.AppendUint16(b, uint16(h))
	b = binary.BigEndian.AppendUint16(b, uint16(tiles))
	return binary.BigEndian.AppendUint32(b, ms)
}

// appendTileRec appends one tile's header; its JPEG (n bytes) follows.
func appendTileRec(b []byte, r image.Rectangle, n int) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(r.Min.X))
	b = binary.BigEndian.AppendUint16(b, uint16(r.Min.Y))
	b = binary.BigEndian.AppendUint16(b, uint16(r.Dx()))
	b = binary.BigEndian.AppendUint16(b, uint16(r.Dy()))
	return binary.BigEndian.AppendUint32(b, uint32(n))
}

// mergeRuns turns a bw×bh grid of dirty blocks into one rectangle per run of dirty blocks in a block row,
// clipped to the w×h frame. runs is reused.
func mergeRuns(dirty []bool, bw, bh, w, h int, runs []image.Rectangle) []image.Rectangle {
	runs = runs[:0]
	for by := range bh {
		row := dirty[by*bw : (by+1)*bw]
		for bx := 0; bx < bw; bx++ {
			if !row[bx] {
				continue
			}
			x0 := bx
			for bx+1 < bw && row[bx+1] {
				bx++
			}
			runs = append(runs, image.Rect(x0*tileBlock, by*tileBlock, min((bx+1)*tileBlock, w), min((by+1)*tileBlock, h)))
		}
	}
	return runs
}

// fullFrame reports whether n of total dirty blocks are better sent as one full frame.
func fullFrame(n, total int) bool { return n*100 > tileFullPct*total }

// frameBuf collects one frame. Flush makes image/jpeg write straight into it (no bufio.Writer per tile).
type frameBuf struct{ b []byte }

func (f *frameBuf) Write(p []byte) (int, error) { f.b = append(f.b, p...); return len(p), nil }
func (f *frameBuf) WriteByte(c byte) error      { f.b = append(f.b, c); return nil }
func (f *frameBuf) Flush() error                { return nil }

// tiler holds the last sent frame and builds the next one. All buffers live as long as the stream.
type tiler struct {
	w, h, bw, bh int
	quality      int
	prev         []byte      // last sent raw pixels, w*4 bytes per row
	img          *image.RGBA // RGBA of the regions sent (the rest is stale)
	dirty        []bool
	runs         []image.Rectangle
	out          frameBuf
}

func (t *tiler) reset(w, h int) {
	t.w, t.h, t.bw, t.bh = w, h, (w+tileBlock-1)/tileBlock, (h+tileBlock-1)/tileBlock
	t.prev = make([]byte, w*h*4)
	t.img = image.NewRGBA(image.Rect(0, 0, w, h))
	t.dirty = make([]bool, t.bw*t.bh)
}

// diff marks the blocks of f that differ from prev and returns how many.
func (t *tiler) diff(f platform.Frame) int {
	n := 0
	clear(t.dirty)
	for by := range t.bh {
		row := t.dirty[by*t.bw : (by+1)*t.bw]
		for y := by * tileBlock; y < min((by+1)*tileBlock, t.h); y++ {
			cur, old := f.Pix[y*f.Stride:y*f.Stride+t.w*4], t.prev[y*t.w*4:(y+1)*t.w*4]
			for bx := range row {
				if row[bx] {
					continue
				}
				a, b := bx*tileBlock*4, min((bx+1)*tileBlock, t.w)*4
				if !bytes.Equal(cur[a:b], old[a:b]) {
					row[bx] = true
					n++
				}
			}
		}
	}
	return n
}

// take copies r of f into prev and, converted to RGBA, into img.
func (t *tiler) take(f platform.Frame, r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		src := f.Pix[y*f.Stride+r.Min.X*4 : y*f.Stride+r.Max.X*4]
		copy(t.prev[y*t.w*4+r.Min.X*4:], src)
		dst := t.img.Pix[y*t.img.Stride+r.Min.X*4 : y*t.img.Stride+r.Max.X*4]
		if !f.BGRA {
			copy(dst, src)
			continue
		}
		for i := 0; i+3 < len(src); i += 4 {
			s, d := src[i:i+4:i+4], dst[i:i+4:i+4]
			d[0], d[1], d[2], d[3] = s[2], s[1], s[0], 0xFF
		}
	}
}

// frame builds the frame for f into t.out (first frame and resizes are full) → its tile count; 0 = unchanged.
func (t *tiler) frame(f platform.Frame, ms uint32) (int, error) {
	full := t.prev == nil || f.W != t.w || f.H != t.h
	if full {
		t.reset(f.W, f.H)
	} else if n := t.diff(f); n == 0 {
		return 0, nil
	} else {
		full = fullFrame(n, len(t.dirty))
	}
	if full {
		t.runs = append(t.runs[:0], image.Rect(0, 0, t.w, t.h))
	} else {
		t.runs = mergeRuns(t.dirty, t.bw, t.bh, t.w, t.h, t.runs)
	}
	t.out.b = appendTileHeader(t.out.b[:0], full, t.w, t.h, len(t.runs), ms)
	opt := &jpeg.Options{Quality: t.quality}
	for _, r := range t.runs {
		t.take(f, r)
		at := len(t.out.b)
		t.out.b = appendTileRec(t.out.b, r, 0)
		if err := jpeg.Encode(&t.out, t.img.SubImage(r), opt); err != nil {
			t.prev = nil // resend everything next time
			return 0, err
		}
		binary.BigEndian.PutUint32(t.out.b[at+8:], uint32(len(t.out.b)-at-tileRecLen))
	}
	return len(t.runs), nil
}

// empty builds a keep-alive frame (no tiles) into t.out.
func (t *tiler) empty(ms uint32) { t.out.b = appendTileHeader(t.out.b[:0], false, t.w, t.h, 0, ms) }

// grabFrame captures one frame, raw when the grabber can.
func grabFrame(g platform.Grabber) (platform.Frame, error) {
	if rg, ok := g.(platform.RawGrabber); ok {
		return rg.GrabRaw()
	}
	img, err := g.Grab()
	if err != nil {
		return platform.Frame{}, err
	}
	return platform.Frame{Pix: img.Pix, Stride: img.Stride, W: img.Rect.Dx(), H: img.Rect.Dy()}, nil
}

// grabDue: capture at full rate while the screen changes, at tileIdleFPS once it has been still for tileIdle.
func grabDue(now, changed, grabbed time.Time) bool {
	return now.Sub(changed) < tileIdle || now.Sub(grabbed) >= time.Second/tileIdleFPS
}

func captureMs(t time.Time) uint32 { return uint32(t.UnixMilli()) }

// writeChunk writes and flushes one frame; false when the client is gone.
func writeChunk(w io.Writer, rc *http.ResponseController, b []byte) bool {
	rc.SetWriteDeadline(time.Now().Add(frameWrite))
	if _, err := w.Write(b); err != nil {
		return false
	}
	return rc.Flush() == nil
}

// streamTiles writes tile frames until the client goes away, screen control is turned off, or a write fails.
// input holds the time (UnixNano) of the session's last remote input: it ends the idle rate at once.
func (s *Server) streamTiles(ctx context.Context, w io.Writer, rc *http.ResponseController, g *platform.Grabber,
	m platform.Monitor, scale float64, fps, quality int, input *atomic.Int64) {
	tick := time.NewTicker(time.Second / time.Duration(fps))
	defer tick.Stop()
	t := &tiler{quality: quality}
	var sent, grabbed, checked time.Time
	changed := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		if now.Sub(checked) >= time.Second {
			checked = now
			reopened, ok := s.recheck(g, &m, scale)
			if !ok {
				return
			}
			if reopened {
				t.prev = nil
			}
		}
		if in := input.Load(); in > changed.UnixNano() {
			changed = time.Unix(0, in)
		}
		if grabDue(now, changed, grabbed) {
			grabbed = now
			if f, err := grabFrame(*g); err == nil { // else locked or secure desktop: try again next tick
				n, err := t.frame(f, captureMs(now))
				if err != nil {
					logf("screen: jpeg: %v", err)
					return
				}
				if n > 0 {
					changed = now
					if !writeChunk(w, rc, t.out.b) {
						return
					}
					sent = now
					continue
				}
			}
		}
		if now.Sub(sent) >= tileKeep {
			t.empty(captureMs(now))
			if !writeChunk(w, rc, t.out.b) {
				return
			}
			sent = now
		}
	}
}

// recheck ends the stream when screen control was turned off and re-opens the grabber when the monitor's
// resolution or layout changed. → (re-opened, keep going).
func (s *Server) recheck(g *platform.Grabber, m *platform.Monitor, scale float64) (bool, bool) {
	if s.screenOn() != nil {
		return false, false
	}
	cur, aerr := s.monitor(m.Index)
	if aerr != nil || cur == *m {
		return false, true
	}
	open := s.opt.Screen.Open
	if ro, ok := (*g).(reopener); ok { // admin mode: through the helper again
		open = ro.Reopen
	}
	ng, err := open(cur, scale)
	if err != nil {
		return false, false
	}
	(*g).Close()
	*g, *m = ng, cur
	return true, true
}
