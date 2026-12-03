// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"sync"
)

// Pure helpers of the video stream (PROTOCOL 20.6), shared by every build: BGRA/RGBA → NV12 with optional
// scaling, and H.264 Annex B parsing.

// yuvCoef holds BT.709 limited-range coefficients in 16.16 fixed point, ordered like the frame's bytes (c0 c1 c2),
// so BGRA and RGBA share one loop.
type yuvCoef struct{ y0, y1, y2, u0, u1, u2, v0, v1, v2 int32 }

var (
	coefRGBA = yuvCoef{11966, 40254, 4064, -6596, -22189, 28785, 28785, -26145, -2640}
	coefBGRA = yuvCoef{4064, 40254, 11966, 28785, -22189, -6596, -2640, -26145, 28785}
)

const (
	yBias = 16<<16 + 1<<15  // +16, rounded
	cBias = 128<<18 + 1<<17 // +128, rounded (chroma sums 4 pixels: >> 18)
)

// BGRAToNV12 converts the whole frame f to NV12 at w×h: straight when the sizes match, else resampled (area
// average when shrinking, which keeps text legible; bilinear when growing). BT.709 limited range, chroma from
// 2×2 averages. Odd w/h are rounded down. dst is reused when its capacity allows. A frame whose Pix is too
// short for its size converts to black.
func BGRAToNV12(dst []byte, f Frame, w, h int) []byte {
	w, h = w&^1, h&^1
	n := w * h * 3 / 2
	if cap(dst) < n {
		dst = make([]byte, n)
	}
	dst = dst[:n]
	if w <= 0 || h <= 0 {
		return dst
	}
	if f.W <= 0 || f.H <= 0 || f.Stride < f.W*4 || len(f.Pix) < (f.H-1)*f.Stride+f.W*4 {
		for i := range dst[:w*h] {
			dst[i] = 16
		}
		for i := w * h; i < n; i++ {
			dst[i] = 128
		}
		return dst
	}
	k := &coefRGBA
	if f.BGRA {
		k = &coefBGRA
	}
	if w == f.W && h == f.H {
		parallelPairs(h/2, w, func(p0, p1 int) {
			for p := p0; p < p1; p++ {
				r := 2 * p * f.Stride
				convPair(dst[2*p*w:], dst[(2*p+1)*w:], dst[w*h+p*w:], f.Pix[r:], f.Pix[r+f.Stride:], w, k)
			}
		})
		return dst
	}
	tx, ty := scaleTaps(f.W, w), scaleTaps(f.H, h)
	parallelPairs(h/2, w, func(p0, p1 int) {
		s := scratchPool.Get().(*scaleScratch)
		s.ensure(f.W*4, w*4)
		for p := p0; p < p1; p++ {
			resampleRow(s.r0, s, f, tx, ty, 2*p)
			resampleRow(s.r1, s, f, tx, ty, 2*p+1)
			convPair(dst[2*p*w:], dst[(2*p+1)*w:], dst[w*h+p*w:], s.r0, s.r1, w, k) // resampled rows keep f's byte order
		}
		scratchPool.Put(s)
	})
	return dst
}

// parallelPairs splits pairs row pairs (of w pixels) into bands run on their own goroutines.
func parallelPairs(pairs, w int, f func(p0, p1 int)) {
	n := min(runtime.GOMAXPROCS(0), 16, pairs)
	if pairs*w < 1<<16 || n < 2 {
		f(0, pairs)
		return
	}
	var wg sync.WaitGroup
	for b := 1; b < n; b++ {
		wg.Add(1)
		go func(p0, p1 int) {
			defer wg.Done()
			f(p0, p1)
		}(pairs*b/n, pairs*(b+1)/n)
	}
	f(0, pairs/n)
	wg.Wait()
}

// convPair converts two rows of w 4-byte pixels (s0, s1) into two luma rows and one interleaved CbCr row.
func convPair(y0, y1, uv, s0, s1 []byte, w int, k *yuvCoef) {
	y0, y1, uv = y0[:w], y1[:w], uv[:w]
	s0, s1 = s0[:w*4], s1[:w*4]
	ky0, ky1, ky2 := k.y0, k.y1, k.y2
	ku0, ku1, ku2 := k.u0, k.u1, k.u2
	kv0, kv1, kv2 := k.v0, k.v1, k.v2
	for x := 0; x+1 < w; x += 2 {
		p := s0[x*4 : x*4+8 : x*4+8]
		q := s1[x*4 : x*4+8 : x*4+8]
		a0, a1, a2 := int32(p[0]), int32(p[1]), int32(p[2])
		b0, b1, b2 := int32(p[4]), int32(p[5]), int32(p[6])
		c0, c1, c2 := int32(q[0]), int32(q[1]), int32(q[2])
		d0, d1, d2 := int32(q[4]), int32(q[5]), int32(q[6])
		y0[x] = byte((ky0*a0 + ky1*a1 + ky2*a2 + yBias) >> 16)
		y0[x+1] = byte((ky0*b0 + ky1*b1 + ky2*b2 + yBias) >> 16)
		y1[x] = byte((ky0*c0 + ky1*c1 + ky2*c2 + yBias) >> 16)
		y1[x+1] = byte((ky0*d0 + ky1*d1 + ky2*d2 + yBias) >> 16)
		t0, t1, t2 := a0+b0+c0+d0, a1+b1+c1+d1, a2+b2+c2+d2
		uv[x] = byte((ku0*t0 + ku1*t1 + ku2*t2 + cBias) >> 18)
		uv[x+1] = byte((kv0*t0 + kv1*t1 + kv2*t2 + cBias) >> 18)
	}
}

// taps resamples one dimension: destination i reads k source samples from off[i] with weights w[i*k:] (sum 256).
type taps struct {
	k   int
	off []int32
	w   []int32
}

var tapCache struct {
	sync.Mutex
	m map[[2]int]*taps
}

// scaleTaps returns the (cached) taps from src to dst samples.
func scaleTaps(src, dst int) *taps {
	tapCache.Lock()
	defer tapCache.Unlock()
	if t := tapCache.m[[2]int{src, dst}]; t != nil {
		return t
	}
	if tapCache.m == nil || len(tapCache.m) > 16 {
		tapCache.m = map[[2]int]*taps{}
	}
	t := makeTaps(src, dst)
	tapCache.m[[2]int{src, dst}] = t
	return t
}

func makeTaps(src, dst int) *taps {
	scale := float64(src) / float64(dst)
	k := 2
	if scale > 1 {
		k = int(math.Ceil(scale)) + 1
	}
	k = min(k, src)
	t := &taps{k: k, off: make([]int32, dst), w: make([]int32, dst*k)}
	fw := make([]float64, 0, k+1)
	for i := range dst {
		var first int
		fw = fw[:0]
		if scale <= 1 { // bilinear between the two nearest source centres
			c := (float64(i)+0.5)*scale - 0.5
			c = max(0, min(c, float64(src-1)))
			first = int(c)
			f := c - float64(first)
			fw = append(fw, 1-f)
			if first+1 < src {
				fw = append(fw, f)
			}
		} else { // area: each source sample weighs by its overlap with [a, b)
			a, b := float64(i)*scale, float64(i+1)*scale
			first = int(a)
			for j := first; j < src && float64(j) < b; j++ {
				fw = append(fw, (min(b, float64(j+1))-max(a, float64(j)))/scale)
			}
		}
		off := min(first, src-k)
		t.off[i] = int32(off)
		ws := t.w[i*k : i*k+k]
		sum, big := int32(0), 0
		for j, v := range fw {
			at := first - off + j
			if at >= k {
				break
			}
			ws[at] = int32(math.Round(v * 256))
			sum += ws[at]
			if ws[at] > ws[big] {
				big = at
			}
		}
		ws[big] += 256 - sum
	}
	return t
}

type scaleScratch struct {
	acc    []uint32
	r0, r1 []byte
}

var scratchPool = sync.Pool{New: func() any { return new(scaleScratch) }}

func (s *scaleScratch) ensure(src, dst int) {
	if cap(s.acc) < src {
		s.acc = make([]uint32, src)
	}
	if cap(s.r0) < dst {
		s.r0, s.r1 = make([]byte, dst), make([]byte, dst)
	}
	s.acc, s.r0, s.r1 = s.acc[:src], s.r0[:dst], s.r1[:dst]
}

// resampleRow writes destination row y of the scaled frame (4-byte pixels, the frame's byte order) to out:
// the vertical taps into s.acc, then the horizontal ones.
func resampleRow(out []byte, s *scaleScratch, f Frame, tx, ty *taps, y int) {
	acc := s.acc
	first := true
	for j, wv := range ty.w[y*ty.k : y*ty.k+ty.k] {
		if wv == 0 {
			continue
		}
		r := (int(ty.off[y]) + j) * f.Stride
		row := f.Pix[r : r+len(acc)]
		w := uint32(wv)
		if first {
			for i, v := range row {
				acc[i] = w * uint32(v)
			}
			first = false
		} else {
			for i, v := range row {
				acc[i] += w * uint32(v)
			}
		}
	}
	k := tx.k
	for x := 0; x < len(out)/4; x++ {
		var c0, c1, c2 uint32
		s := int(tx.off[x]) * 4
		for j, wh := range tx.w[x*k : x*k+k] {
			p := acc[s+j*4 : s+j*4+3 : s+j*4+3]
			w := uint32(wh)
			c0 += w * p[0]
			c1 += w * p[1]
			c2 += w * p[2]
		}
		o := out[x*4 : x*4+3 : x*4+3]
		o[0], o[1], o[2] = byte((c0+1<<15)>>16), byte((c1+1<<15)>>16), byte((c2+1<<15)>>16)
	}
}

// ---- H.264 Annex B ----------------------------------------------------------------------------------------

var startCode = []byte{0, 0, 1}

// eachNAL calls f with every NAL unit of an Annex B stream (start codes and trailing zeros stripped) until f
// returns false.
func eachNAL(au []byte, f func(nal []byte) bool) {
	i := bytes.Index(au, startCode)
	for i >= 0 {
		start := i + 3
		next := bytes.Index(au[start:], startCode)
		end := len(au)
		if next >= 0 {
			end = start + next
		}
		nal := au[start:end]
		if next >= 0 {
			nal = bytes.TrimRight(nal, "\x00") // a 4-byte start code's leading zero, trailing_zero_8bits
		}
		if len(nal) > 0 && !f(nal) {
			return
		}
		if next < 0 {
			return
		}
		i = end
	}
}

// SplitNALs returns the NAL units of an Annex B access unit, without start codes.
func SplitNALs(au []byte) [][]byte {
	var out [][]byte
	eachNAL(au, func(nal []byte) bool { out = append(out, nal); return true })
	return out
}

// AVCCodec returns the WebCodecs codec string ("avc1.PPCCLL": profile_idc, constraint flags, level_idc) of the
// SPS in an Annex B access unit, "" without one.
func AVCCodec(au []byte) string {
	codec := ""
	eachNAL(au, func(nal []byte) bool {
		if nal[0]&0x1f == 7 && len(nal) >= 4 {
			codec = fmt.Sprintf("avc1.%02X%02X%02X", nal[1], nal[2], nal[3])
			return false
		}
		return true
	})
	return codec
}

// IsKeyAU reports whether an Annex B access unit holds an IDR slice.
func IsKeyAU(au []byte) bool { return hasNAL(au, 5) }

// hasNAL reports whether an Annex B access unit holds a NAL unit of type t.
func hasNAL(au []byte, t byte) bool {
	found := false
	eachNAL(au, func(nal []byte) bool {
		found = nal[0]&0x1f == t
		return !found
	})
	return found
}

// isAnnexB reports whether b starts with a start code.
func isAnnexB(b []byte) bool {
	return bytes.HasPrefix(b, startCode) || bytes.HasPrefix(b, []byte{0, 0, 0, 1})
}

// avccToAnnexB rewrites 4-byte length-prefixed NAL units as Annex B (appended to dst); nil if b is malformed.
func avccToAnnexB(dst, b []byte) []byte {
	for len(b) > 0 {
		if len(b) < 4 {
			return nil
		}
		n := binary.BigEndian.Uint32(b)
		if uint64(n) > uint64(len(b)-4) {
			return nil
		}
		dst = append(dst, 0, 0, 0, 1)
		dst = append(dst, b[4:4+n]...)
		b = b[4+n:]
	}
	return dst
}

// seqHeaderAnnexB returns an encoder's sequence header (MF_MT_MPEG_SEQUENCE_HEADER) as Annex B SPS + PPS: as is
// when it already is Annex B, converted from an avcC record (ISO 14496-15) otherwise; nil if unusable.
func seqHeaderAnnexB(h []byte) []byte {
	if isAnnexB(h) {
		return h
	}
	if len(h) < 7 || h[0] != 1 {
		return nil
	}
	var out []byte
	b := h[5:]
	for set := 0; set < 2; set++ { // SPS count (low 5 bits), then PPS count
		if len(b) < 1 {
			return nil
		}
		count := int(b[0])
		if set == 0 {
			count &= 0x1f
		}
		b = b[1:]
		for range count {
			if len(b) < 2 {
				return nil
			}
			n := int(binary.BigEndian.Uint16(b))
			if len(b) < 2+n {
				return nil
			}
			out = append(out, 0, 0, 0, 1)
			out = append(out, b[2:2+n]...)
			b = b[2+n:]
		}
	}
	return out
}
