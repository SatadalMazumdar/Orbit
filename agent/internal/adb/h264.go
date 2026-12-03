// SPDX-License-Identifier: GPL-3.0-or-later

package adb

import (
	"bytes"
	"errors"
)

// screenrecord writes a bare H.264 Annex B stream. The mirror cuts it into access units (one picture each) for
// the 20.6 frame records: a slice whose first_mb_in_slice is 0 starts a picture, and SPS / PPS / SEI / AUD (and
// the other non-picture NAL units that may only come before one) belong to the next picture's front. The SPS also
// gives the picture's size for the config record.

// AU is one access unit, Annex B (4-byte start codes).
type AU struct {
	Data []byte
	Key  bool   // holds an IDR slice (SPS + PPS are put in front when the stream didn't)
	SPS  []byte // the SPS in force (NAL unit, header byte first), nil before one came
}

var startCode3 = []byte{0, 0, 1}

// Splitter cuts an Annex B byte stream into access units. Not safe for concurrent use.
type Splitter struct {
	buf     []byte
	scan    int      // buf[:scan] has no start code after the first one (resume point)
	synced  bool     // buf starts with a start code
	cur     [][]byte // NAL units of the picture being collected
	slices  int      // slices in cur
	pre     [][]byte // non-picture NAL units waiting for the next slice
	sps     []byte
	pps     []byte
	flushed bool // the last NAL unit was taken by Flush: the next bytes must start with a start code
}

// Write takes the next bytes and returns the access units they completed. broken reports that a NAL unit taken
// by Flush wasn't complete after all (the stream continued without a start code): that picture went out cut off.
func (s *Splitter) Write(p []byte) (aus []AU, broken bool) {
	s.buf = append(s.buf, p...)
	if s.flushed {
		if len(s.buf) < 4 && isStartPrefix(s.buf) {
			return nil, false // too little to tell
		}
		s.flushed = false
		if !bytes.HasPrefix(s.buf, startCode3) && !bytes.HasPrefix(s.buf, []byte{0, 0, 0, 1}) {
			broken = true
			s.synced = false
		}
	}
	if !s.synced {
		i := bytes.Index(s.buf, startCode3)
		if i < 0 {
			if n := len(s.buf); n > 2 { // no start code yet: keep only what could begin one
				s.buf = append(s.buf[:0], s.buf[n-2:]...)
			}
			return nil, broken
		}
		s.buf, s.scan, s.synced = s.buf[i:], 3, true
	}
	for {
		j := bytes.Index(s.buf[s.scan:], startCode3)
		if j < 0 {
			s.scan = max(3, len(s.buf)-2)
			break
		}
		end := s.scan + j
		s.nal(bytes.TrimRight(s.buf[3:end], "\x00"), &aus) // a 4-byte start code's leading zero, trailing_zero_8bits
		s.buf, s.scan = s.buf[end:], 3
	}
	if len(s.buf) > 0 && cap(s.buf) > 4<<20 && len(s.buf) < cap(s.buf)/4 { // let a big picture's buffer go
		s.buf = append([]byte(nil), s.buf...)
	}
	return aus, broken
}

// Flush takes the bytes after the last start code as a whole NAL unit and returns the picture collected so far.
// The mirror calls it when the stream pauses (a still screen sends nothing more, so the last picture would
// otherwise wait for the next change).
func (s *Splitter) Flush() []AU {
	var aus []AU
	if s.synced && len(s.buf) > 3 {
		if nal := bytes.TrimRight(s.buf[3:], "\x00"); len(nal) > 0 {
			s.nal(nal, &aus)
			s.flushed = true
		}
		s.buf, s.scan, s.synced = s.buf[:0], 0, false
	}
	if s.slices > 0 {
		aus = append(aus, s.finish())
	}
	return aus
}

// isStartPrefix: b could be the beginning of a start code.
func isStartPrefix(b []byte) bool {
	for i, c := range b {
		if c != 0 && !(c == 1 && i >= 2) {
			return false
		}
	}
	return true
}

// nal files one complete NAL unit.
func (s *Splitter) nal(n []byte, aus *[]AU) {
	if len(n) == 0 {
		return
	}
	n = bytes.Clone(n)
	switch t := n[0] & 0x1f; t {
	case 1, 5: // a slice; first_mb_in_slice is ue(v) at the slice header's start: 0 is the single bit "1"
		first := len(n) > 1 && n[1]&0x80 != 0
		if first && s.slices > 0 {
			*aus = append(*aus, s.finish())
		}
		if s.slices == 0 {
			s.cur = append(s.cur[:0], s.pre...)
			s.pre = s.pre[:0]
		}
		s.cur = append(s.cur, n)
		s.slices++
	case 6, 7, 8, 9, 13, 14, 15, 16, 17, 18: // SEI, SPS, PPS, AUD, SPS extension, reserved: before a picture
		if s.slices > 0 {
			*aus = append(*aus, s.finish())
		}
		switch t {
		case 7:
			s.sps = n
		case 8:
			s.pps = n
		}
		s.pre = append(s.pre, n)
	case 12: // filler
	default: // data partitions, end of sequence / stream, auxiliary slices: with the picture they follow
		if s.slices > 0 {
			s.cur = append(s.cur, n)
		}
	}
}

// finish turns the collected picture into an AU.
func (s *Splitter) finish() AU {
	key, hasSPS, hasPPS := false, false, false
	n := 0
	for _, x := range s.cur {
		switch x[0] & 0x1f {
		case 5:
			key = true
		case 7:
			hasSPS = true
		case 8:
			hasPPS = true
		}
		n += 4 + len(x)
	}
	var lead [][]byte
	if key && !hasSPS && s.sps != nil {
		lead = append(lead, s.sps)
	}
	if key && !hasPPS && s.pps != nil {
		lead = append(lead, s.pps)
	}
	for _, x := range lead {
		n += 4 + len(x)
	}
	out := make([]byte, 0, n)
	for _, x := range append(lead, s.cur...) {
		out = append(append(out, 0, 0, 0, 1), x...)
	}
	s.cur, s.slices = s.cur[:0], 0
	return AU{Data: out, Key: key, SPS: s.sps}
}

// ---- SPS -------------------------------------------------------------------------------------------------------

type bitReader struct {
	b   []byte
	pos int // bits
}

var errShort = errors.New("SPS too short")

func (r *bitReader) bit() (uint, error) {
	if r.pos >= len(r.b)*8 {
		return 0, errShort
	}
	v := uint(r.b[r.pos/8]>>(7-r.pos%8)) & 1
	r.pos++
	return v, nil
}

func (r *bitReader) bits(n int) (uint, error) {
	var v uint
	for range n {
		b, err := r.bit()
		if err != nil {
			return 0, err
		}
		v = v<<1 | b
	}
	return v, nil
}

// ue reads an unsigned exp-Golomb code.
func (r *bitReader) ue() (uint, error) {
	zeros := 0
	for {
		b, err := r.bit()
		if err != nil {
			return 0, err
		}
		if b == 1 {
			break
		}
		if zeros++; zeros > 31 {
			return 0, errors.New("bad exp-Golomb code")
		}
	}
	rest, err := r.bits(zeros)
	return (1<<zeros - 1) + rest, err
}

// se reads a signed exp-Golomb code.
func (r *bitReader) se() (int, error) {
	k, err := r.ue()
	if k&1 == 1 {
		return int(k+1) / 2, err
	}
	return -int(k / 2), err
}

// unescape drops emulation prevention bytes (00 00 03 → 00 00).
func unescape(b []byte) []byte {
	if !bytes.Contains(b, []byte{0, 0, 3}) {
		return b
	}
	out := make([]byte, 0, len(b))
	zeros := 0
	for _, c := range b {
		if zeros >= 2 && c == 3 {
			zeros = 0
			continue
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

// SPSSize returns the picture size an SPS NAL unit (header byte first) describes, cropping applied.
func SPSSize(sps []byte) (w, h int, err error) {
	if len(sps) < 4 || sps[0]&0x1f != 7 {
		return 0, 0, errors.New("not an SPS")
	}
	b := unescape(sps[1:])
	if len(b) < 3 {
		return 0, 0, errShort
	}
	r := &bitReader{b: b, pos: 24} // profile_idc, constraint flags, level_idc
	profile := b[0]
	chroma := uint(1)
	sep := uint(0)
	var e error
	ue := func() uint {
		v, err := r.ue()
		e = errors.Join(e, err)
		return v
	}
	se := func() int {
		v, err := r.se()
		e = errors.Join(e, err)
		return v
	}
	flag := func() uint {
		v, err := r.bit()
		e = errors.Join(e, err)
		return v
	}
	ue() // seq_parameter_set_id
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		if chroma = ue(); chroma == 3 {
			sep = flag()
		}
		ue()             // bit_depth_luma_minus8
		ue()             // bit_depth_chroma_minus8
		flag()           // qpprime_y_zero_transform_bypass_flag
		if flag() == 1 { // seq_scaling_matrix_present_flag
			lists := 8
			if chroma == 3 {
				lists = 12
			}
			for i := range lists {
				if flag() == 0 {
					continue
				}
				size := 16
				if i >= 6 {
					size = 64
				}
				last, next := 8, 8
				for range size {
					if next != 0 {
						next = (last + se() + 256) % 256
					}
					if next != 0 {
						last = next
					}
					if e != nil {
						break
					}
				}
			}
		}
	}
	ue()          // log2_max_frame_num_minus4
	switch ue() { // pic_order_cnt_type
	case 0:
		ue() // log2_max_pic_order_cnt_lsb_minus4
	case 1:
		flag() // delta_pic_order_always_zero_flag
		se()   // offset_for_non_ref_pic
		se()   // offset_for_top_to_bottom_field
		n := ue()
		if n > 255 {
			return 0, 0, errors.New("bad SPS")
		}
		for range n {
			se()
		}
	}
	ue()   // max_num_ref_frames
	flag() // gaps_in_frame_num_value_allowed_flag
	wMbs := ue() + 1
	hMap := ue() + 1
	frameMbsOnly := flag()
	if frameMbsOnly == 0 {
		flag() // mb_adaptive_frame_field_flag
	}
	flag() // direct_8x8_inference_flag
	var cl, cr, ct, cb uint
	if flag() == 1 {
		cl, cr, ct, cb = ue(), ue(), ue(), ue()
	}
	if e != nil {
		return 0, 0, e
	}
	if wMbs > 1024 || hMap > 1024 || chroma > 3 {
		return 0, 0, errors.New("bad SPS")
	}
	cropX, cropY := uint(1), 2-frameMbsOnly
	if chroma != 0 && sep == 0 {
		subW, subH := uint(2), uint(2) // 4:2:0
		switch chroma {
		case 2:
			subH = 1
		case 3:
			subW, subH = 1, 1
		}
		cropX, cropY = subW, subH*(2-frameMbsOnly)
	}
	w = int(wMbs*16) - int((cl+cr)*cropX)
	h = int((2-frameMbsOnly)*hMap*16) - int((ct+cb)*cropY)
	if w <= 0 || h <= 0 {
		return 0, 0, errors.New("bad SPS cropping")
	}
	return w, h, nil
}
