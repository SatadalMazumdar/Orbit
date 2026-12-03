// SPDX-License-Identifier: GPL-3.0-or-later

package adb

import (
	"bytes"
	"testing"
)

// bitWriter builds test SPSes.
type bitWriter struct {
	b    []byte
	nbit int
}

func (w *bitWriter) bit(v uint) {
	if w.nbit%8 == 0 {
		w.b = append(w.b, 0)
	}
	if v != 0 {
		w.b[len(w.b)-1] |= 1 << (7 - w.nbit%8)
	}
	w.nbit++
}
func (w *bitWriter) bits(v uint, n int) {
	for i := n - 1; i >= 0; i-- {
		w.bit(v >> i & 1)
	}
}
func (w *bitWriter) ue(v uint) {
	v++
	n := 0
	for x := v; x > 1; x >>= 1 {
		n++
	}
	w.bits(0, n)
	w.bits(v, n+1)
}
func (w *bitWriter) se(v int) {
	if v > 0 {
		w.ue(uint(2*v - 1))
	} else {
		w.ue(uint(-2 * v))
	}
}

// escape inserts emulation prevention bytes.
func escape(b []byte) []byte {
	var out []byte
	zeros := 0
	for _, c := range b {
		if zeros >= 2 && c <= 3 {
			out = append(out, 3)
			zeros = 0
		}
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
		out = append(out, c)
	}
	return out
}

type spsOpts struct {
	profile                    byte
	chroma                     uint
	scaling                    bool
	pocType                    uint
	wMbs, hMap                 uint
	frameMbsOnly               bool
	cropL, cropR, cropT, cropB uint
}

func makeSPS(o spsOpts) []byte {
	w := &bitWriter{}
	w.bits(uint(o.profile), 8)
	w.bits(0, 8)  // constraints
	w.bits(40, 8) // level
	w.ue(0)       // sps id
	if o.profile == 100 {
		w.ue(o.chroma)
		if o.chroma == 3 {
			w.bit(0)
		}
		w.ue(0)
		w.ue(0)
		w.bit(0)
		if o.scaling {
			w.bit(1)
			for i := range 8 {
				if i == 0 || i == 6 {
					w.bit(1) // a list present: deltas
					n := 16
					if i >= 6 {
						n = 64
					}
					for range n {
						w.se(1)
					}
				} else {
					w.bit(0)
				}
			}
		} else {
			w.bit(0)
		}
	}
	w.ue(0) // log2_max_frame_num_minus4
	w.ue(o.pocType)
	switch o.pocType {
	case 0:
		w.ue(2)
	case 1:
		w.bit(0)
		w.se(-3)
		w.se(2)
		w.ue(2)
		w.se(1)
		w.se(-1)
	}
	w.ue(1) // ref frames
	w.bit(0)
	w.ue(o.wMbs - 1)
	w.ue(o.hMap - 1)
	if o.frameMbsOnly {
		w.bit(1)
	} else {
		w.bit(0)
		w.bit(0)
	}
	w.bit(1) // direct_8x8
	if o.cropL+o.cropR+o.cropT+o.cropB > 0 {
		w.bit(1)
		w.ue(o.cropL)
		w.ue(o.cropR)
		w.ue(o.cropT)
		w.ue(o.cropB)
	} else {
		w.bit(0)
	}
	w.bit(0) // vui
	w.bit(1) // rbsp stop bit
	return append([]byte{0x67}, escape(w.b)...)
}

func TestSPSSize(t *testing.T) {
	for _, c := range []struct {
		name string
		o    spsOpts
		w, h int
	}{
		{"baseline 720x1600", spsOpts{profile: 66, pocType: 2, wMbs: 45, hMap: 100, frameMbsOnly: true}, 720, 1600},
		{"baseline 1080x2400 cropped", spsOpts{profile: 66, pocType: 0, wMbs: 68, hMap: 150, frameMbsOnly: true, cropR: 4}, 1080, 2400},
		{"high 1920x1080", spsOpts{profile: 100, chroma: 1, pocType: 0, wMbs: 120, hMap: 68, frameMbsOnly: true, cropB: 4}, 1920, 1080},
		{"high with scaling lists", spsOpts{profile: 100, chroma: 1, scaling: true, pocType: 1, wMbs: 40, hMap: 90, frameMbsOnly: true, cropL: 1, cropR: 1}, 636, 1440},
		{"fields", spsOpts{profile: 77, pocType: 0, wMbs: 45, hMap: 18, frameMbsOnly: false, cropB: 2}, 720, 568},
		{"4:4:4", spsOpts{profile: 100, chroma: 3, pocType: 2, wMbs: 4, hMap: 4, frameMbsOnly: true, cropR: 2}, 62, 64},
		{"monochrome", spsOpts{profile: 100, chroma: 0, pocType: 2, wMbs: 4, hMap: 4, frameMbsOnly: true, cropR: 3}, 61, 64},
		{"one macroblock", spsOpts{profile: 66, pocType: 2, wMbs: 1, hMap: 1, frameMbsOnly: true}, 16, 16},
	} {
		sps := makeSPS(c.o)
		w, h, err := SPSSize(sps)
		if err != nil || w != c.w || h != c.h {
			t.Errorf("%s: %dx%d %v, want %dx%d (% x)", c.name, w, h, err, c.w, c.h, sps)
		}
	}
	for _, bad := range [][]byte{nil, {0x67}, {0x68, 1, 2, 3, 4}, {0x67, 66, 0, 40}, {0x67, 66, 0, 40, 0, 0, 0}} {
		if _, _, err := SPSSize(bad); err == nil {
			t.Errorf("% x: no error", bad)
		}
	}
}

func TestUnescape(t *testing.T) {
	if got := unescape([]byte{1, 0, 0, 3, 1, 0, 0, 3, 0, 0, 3}); !bytes.Equal(got, []byte{1, 0, 0, 1, 0, 0, 0, 0}) {
		t.Errorf("unescape: % x", got)
	}
}

var (
	tSPS = makeSPS(spsOpts{profile: 66, pocType: 2, wMbs: 45, hMap: 100, frameMbsOnly: true})
	tPPS = []byte{0x68, 0xce, 0x38, 0x80}
	tSEI = []byte{0x06, 0x05, 0x01, 0xff, 0x80}
	tAUD = []byte{0x09, 0xf0}
)

// slice: a slice NAL; first = first_mb_in_slice 0 (the ue's single "1" bit), else 1 ("010").
func slice(idr, first bool, payload ...byte) []byte {
	h := byte(0x41)
	if idr {
		h = 0x65
	}
	b := byte(0x40)
	if first {
		b = 0x88
	}
	return append([]byte{h, b}, payload...)
}

func annexB(four bool, nals ...[]byte) []byte {
	var out []byte
	for i, n := range nals {
		if four || i%2 == 1 {
			out = append(out, 0, 0, 0, 1)
		} else {
			out = append(out, 0, 0, 1)
		}
		out = append(out, n...)
	}
	return out
}

func joinAU(nals ...[]byte) []byte {
	var out []byte
	for _, n := range nals {
		out = append(append(out, 0, 0, 0, 1), n...)
	}
	return out
}

func TestSplitter(t *testing.T) {
	idr := slice(true, true, 0x11, 0x22)
	idr2 := slice(true, false, 0x33)
	p1 := slice(false, true, 0x44, 0x00, 0x00, 0x03, 0x01) // escaped zeros inside, a trailing zero byte
	p2 := slice(false, true, 0x55)
	stream := annexB(false, tAUD, tSPS, tPPS, tSEI, idr, idr2, p1, tAUD, p2)
	stream = append(stream, 0, 0, 1) // a start code ends the last NAL unit; Flush the last picture
	want := []AU{
		{Data: joinAU(tAUD, tSPS, tPPS, tSEI, idr, idr2), Key: true},
		{Data: joinAU(p1)},
		{Data: joinAU(tAUD, p2)},
	}
	// every way of cutting the stream in two, and byte by byte
	check := func(name string, got []AU) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %d AUs, want %d", name, len(got), len(want))
		}
		for i := range want {
			if !bytes.Equal(got[i].Data, want[i].Data) || got[i].Key != want[i].Key || !bytes.Equal(got[i].SPS, tSPS) {
				t.Fatalf("%s: AU %d = %+v\nwant % x", name, i, got[i], want[i].Data)
			}
		}
	}
	for cut := 0; cut <= len(stream); cut++ {
		var s Splitter
		a, _ := s.Write(stream[:cut])
		b, _ := s.Write(stream[cut:])
		check("cut", append(append(a, b...), s.Flush()...))
	}
	var s Splitter
	var got []AU
	for i := range stream {
		a, broken := s.Write(stream[i : i+1])
		if broken {
			t.Fatal("broken")
		}
		got = append(got, a...)
	}
	check("bytes", append(got, s.Flush()...))
}

func TestSplitterKeyGetsSPS(t *testing.T) {
	var s Splitter
	a, _ := s.Write(annexB(true, tSPS, tPPS, slice(true, true, 1), slice(false, true, 2)))
	b, _ := s.Write(annexB(true, slice(true, true, 3), slice(false, true, 4)))
	aus := append(append(a, b...), s.Flush()...)
	if len(aus) != 4 || !aus[0].Key || !aus[2].Key || aus[1].Key || aus[3].Key {
		t.Fatalf("AUs: %+v", aus)
	}
	if !bytes.Equal(aus[2].Data, joinAU(tSPS, tPPS, slice(true, true, 3))) {
		t.Fatalf("a later IDR gets SPS + PPS in front: % x", aus[2].Data)
	}
	if bytes.Contains(aus[1].Data, tSPS) || bytes.Contains(aus[3].Data, tSPS) {
		t.Fatalf("P frames carry no SPS: %+v", aus)
	}
}

func TestSplitterGarbageAndFlush(t *testing.T) {
	var s Splitter
	// screenrecord's text before the stream (exec-out mixes stderr in), then a picture with no start code after it
	aus, _ := s.Write(append([]byte("WARNING: something\n"), annexB(true, tSPS, tPPS, slice(true, true, 9, 9))...))
	if len(aus) != 0 {
		t.Fatalf("nothing is complete yet: %+v", aus)
	}
	aus = s.Flush()
	if len(aus) != 1 || !aus[0].Key || !bytes.Equal(aus[0].Data, joinAU(tSPS, tPPS, slice(true, true, 9, 9))) {
		t.Fatalf("flush: %+v", aus)
	}
	if s.Flush() != nil {
		t.Fatal("second flush")
	}
	// the stream goes on with a start code: fine
	aus, broken := s.Write(annexB(true, slice(false, true, 7)))
	if broken || len(aus) != 0 {
		t.Fatalf("after flush: %v %+v", broken, aus)
	}
	if aus = s.Flush(); len(aus) != 1 || !bytes.Equal(aus[0].Data, joinAU(slice(false, true, 7))) {
		t.Fatalf("flush 2: %+v", aus)
	}
	// it goes on without one: the flushed picture was cut short
	if _, broken = s.Write([]byte{0x12, 0x34, 0, 0, 1, 0x41, 0x88, 5}); !broken {
		t.Fatal("not reported broken")
	}
	if aus = s.Flush(); len(aus) != 1 || !bytes.Equal(aus[0].Data, joinAU(slice(false, true, 5))) {
		t.Fatalf("resynced: %+v", aus)
	}
	// a start code split right after a flush
	if _, broken = s.Write([]byte{0, 0}); broken {
		t.Fatal("partial start code")
	}
	if _, broken = s.Write([]byte{0, 1, 0x41, 0x88, 6}); broken {
		t.Fatal("4-byte start code after a flush")
	}
	// fillers are dropped, non-first slices join their picture
	aus, _ = s.Write(annexB(true, []byte{0x0c, 0xff, 0xff}, slice(false, false, 8), slice(false, true, 1)))
	aus = append(aus, s.Flush()...)
	if len(aus) != 2 || !bytes.Equal(aus[0].Data, joinAU(slice(false, true, 6), slice(false, false, 8))) || !bytes.Equal(aus[1].Data, joinAU(slice(false, true, 1))) {
		t.Fatalf("multi-slice: %+v", aus)
	}
	// junk without any start code is not kept growing
	var j Splitter
	for range 1000 {
		j.Write(bytes.Repeat([]byte{7}, 1000))
	}
	if len(j.buf) > 2 {
		t.Fatalf("junk kept: %d", len(j.buf))
	}
}
