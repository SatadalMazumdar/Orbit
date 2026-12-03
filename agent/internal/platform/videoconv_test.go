// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bytes"
	"testing"
)

// solidFrame is a w×h frame of one colour (r, g, b), with 16 bytes of row padding.
func solidFrame(w, h int, r, g, b byte, bgra bool) Frame {
	f := Frame{Stride: w*4 + 16, W: w, H: h, BGRA: bgra}
	f.Pix = make([]byte, f.Stride*h)
	for y := range h {
		for x := range w {
			p := f.Pix[y*f.Stride+x*4:]
			if bgra {
				p[0], p[1], p[2], p[3] = b, g, r, 255
			} else {
				p[0], p[1], p[2], p[3] = r, g, b, 255
			}
		}
	}
	return f
}

func near(a, b byte) bool { return a == b || a+1 == b || a == b+1 }

func TestBGRAToNV12Colors(t *testing.T) {
	cases := []struct {
		name    string
		r, g, b byte
		y, u, v byte
	}{
		{"black", 0, 0, 0, 16, 128, 128},
		{"white", 255, 255, 255, 235, 128, 128},
		{"red", 255, 0, 0, 63, 102, 240},
		{"green", 0, 255, 0, 173, 42, 26},
		{"blue", 0, 0, 255, 32, 240, 118},
		{"gray", 128, 128, 128, 126, 128, 128},
	}
	for _, c := range cases {
		for _, bgra := range []bool{true, false} {
			for _, size := range [][4]int{{64, 32, 64, 32}, {640, 480, 640, 480}, {100, 60, 50, 30}, {30, 20, 64, 40}} {
				f := solidFrame(size[0], size[1], c.r, c.g, c.b, bgra)
				w, h := size[2], size[3]
				out := BGRAToNV12(nil, f, w, h)
				if len(out) != w*h*3/2 {
					t.Fatalf("%s: len %d, want %d", c.name, len(out), w*h*3/2)
				}
				for _, i := range []int{0, w*h/2 + w/2, w*h - 1} {
					if !near(out[i], c.y) {
						t.Errorf("%s bgra=%v %v: Y[%d]=%d, want %d", c.name, bgra, size, i, out[i], c.y)
					}
				}
				for _, i := range []int{w * h, w*h + w*h/4 + w/2, len(out) - 2} {
					if !near(out[i], c.u) || !near(out[i+1], c.v) {
						t.Errorf("%s bgra=%v %v: CbCr=%d,%d, want %d,%d", c.name, bgra, size, out[i], out[i+1], c.u, c.v)
					}
				}
			}
		}
	}
}

func TestBGRAToNV12Chroma2x2(t *testing.T) {
	// One 2×2 block: red, green / blue, white. Chroma is the average of the four.
	f := Frame{Pix: []byte{0, 0, 255, 0, 0, 255, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0}, Stride: 8, W: 2, H: 2, BGRA: true}
	out := BGRAToNV12(nil, f, 2, 2)
	if want := []byte{63, 173, 32, 235}; !bytes.Equal(out[:4], want) {
		t.Fatalf("Y = %v, want %v", out[:4], want)
	}
	// Average RGB (127.5, 127.5, 127.5) is gray → neutral chroma.
	if !near(out[4], 128) || !near(out[5], 128) {
		t.Fatalf("CbCr = %v, want ≈128,128", out[4:])
	}
}

func TestBGRAToNV12Scaling(t *testing.T) {
	// A 1-pixel black/white checkerboard averages to mid gray when halved; a 2-pixel one shrunk 2× keeps its
	// structure as 1-pixel squares.
	f := Frame{W: 64, H: 64, Stride: 256, BGRA: true, Pix: make([]byte, 256*64)}
	for y := range 64 {
		for x := range 64 {
			if (x+y)%2 == 0 {
				copy(f.Pix[y*256+x*4:], []byte{255, 255, 255, 255})
			}
		}
	}
	out := BGRAToNV12(nil, f, 32, 32)
	for i := range 32 * 32 {
		if out[i] < 124 || out[i] > 128 {
			t.Fatalf("Y[%d]=%d, want ≈126 (gray)", i, out[i])
		}
	}
	for y := range 64 {
		for x := range 64 {
			v := byte(0)
			if (x/2+y/2)%2 == 0 {
				v = 255
			}
			copy(f.Pix[y*256+x*4:], []byte{v, v, v, 255})
		}
	}
	out = BGRAToNV12(out, f, 32, 32)
	for y := range 32 {
		for x := range 32 {
			want := byte(16)
			if (x+y)%2 == 0 {
				want = 235
			}
			if !near(out[y*32+x], want) {
				t.Fatalf("Y(%d,%d)=%d, want %d", x, y, out[y*32+x], want)
			}
		}
	}
	// Odd sizes round down; dst is reused.
	big := make([]byte, 0, 4<<20)
	out = BGRAToNV12(big, solidFrame(2560, 1440, 1, 2, 3, true), 1921, 1081)
	if len(out) != 1920*1080*3/2 || &out[0] != &big[:1][0] {
		t.Fatalf("len %d (or dst not reused)", len(out))
	}
	// 2560×1440 → 1920×1080 of a vertical edge stays sharp-ish: left half black, right half white.
	f = solidFrame(2560, 1440, 0, 0, 0, true)
	for y := range 1440 {
		for x := 1280; x < 2560; x++ {
			copy(f.Pix[y*f.Stride+x*4:], []byte{255, 255, 255, 255})
		}
	}
	out = BGRAToNV12(out, f, 1920, 1080)
	row := out[500*1920 : 501*1920]
	if !near(row[958], 16) || !near(row[961], 235) || row[0] != 16 || row[1919] != 235 {
		t.Fatalf("edge row: %v", row[955:965])
	}
}

func TestBGRAToNV12BadFrame(t *testing.T) {
	out := BGRAToNV12(nil, Frame{W: 100, H: 100, Stride: 400, Pix: make([]byte, 10)}, 4, 2)
	if want := []byte{16, 16, 16, 16, 16, 16, 16, 16, 128, 128, 128, 128}; !bytes.Equal(out, want) {
		t.Fatalf("got %v", out)
	}
}

// A High profile (100) level 4.0 SPS with constraint byte 0, a PPS, an IDR slice; 3- and 4-byte start codes.
var (
	testSPS = []byte{0x67, 0x64, 0x00, 0x28, 0xac, 0xd9, 0x40, 0x78}
	testPPS = []byte{0x68, 0xeb, 0xe3, 0xcb}
	testIDR = []byte{0x65, 0x88, 0x84, 0x00, 0x33}
	testP   = []byte{0x41, 0x9a, 0x02, 0x00}
)

func annexB(four bool, nals ...[]byte) []byte {
	var b []byte
	for _, n := range nals {
		if four {
			b = append(b, 0)
		}
		b = append(b, 0, 0, 1)
		b = append(b, n...)
	}
	return b
}

func TestAnnexB(t *testing.T) {
	for _, four := range []bool{false, true} {
		key := annexB(four, testSPS, testPPS, testIDR)
		nals := SplitNALs(key)
		if len(nals) != 3 || !bytes.Equal(nals[0], testSPS) || !bytes.Equal(nals[1], testPPS) || !bytes.Equal(nals[2], testIDR) {
			t.Fatalf("four=%v: SplitNALs = %x", four, nals)
		}
		if got := AVCCodec(key); got != "avc1.640028" {
			t.Fatalf("four=%v: AVCCodec = %q", four, got)
		}
		if !IsKeyAU(key) {
			t.Fatalf("four=%v: key AU not key", four)
		}
		p := annexB(four, testP)
		if IsKeyAU(p) || AVCCodec(p) != "" {
			t.Fatalf("four=%v: P AU: key=%v codec=%q", four, IsKeyAU(p), AVCCodec(p))
		}
	}
	// Mixed start codes, a Baseline SPS with constraint flags, an AUD first.
	mixed := append(annexB(true, []byte{0x09, 0xf0}), annexB(false, []byte{0x67, 0x42, 0xc0, 0x1f, 0x8c}, testIDR)...)
	if got := AVCCodec(mixed); got != "avc1.42C01F" {
		t.Fatalf("AVCCodec = %q", got)
	}
	if len(SplitNALs(mixed)) != 3 || !IsKeyAU(mixed) {
		t.Fatalf("mixed: %x", SplitNALs(mixed))
	}
	if SplitNALs(nil) != nil || AVCCodec([]byte{1, 2, 3}) != "" || IsKeyAU([]byte{0, 0, 1}) {
		t.Fatal("garbage parsed")
	}
}

func TestAVCCConversion(t *testing.T) {
	avcc := []byte{0, 0, 0, 8}
	avcc = append(avcc, testSPS...)
	avcc = append(avcc, 0, 0, 0, 5)
	avcc = append(avcc, testIDR...)
	got := avccToAnnexB(nil, avcc)
	if want := annexB(true, testSPS, testIDR); !bytes.Equal(got, want) {
		t.Fatalf("avccToAnnexB = %x, want %x", got, want)
	}
	if avccToAnnexB(nil, []byte{0, 0, 0, 9, 1}) != nil {
		t.Fatal("malformed AVCC accepted")
	}
	// avcC record: version 1, profile, compat, level, 0xff, 0xe1 (1 SPS), len, SPS, 1 PPS, len, PPS.
	rec := []byte{1, 0x64, 0, 0x28, 0xff, 0xe1, 0, 8}
	rec = append(rec, testSPS...)
	rec = append(rec, 1, 0, 4)
	rec = append(rec, testPPS...)
	if got, want := seqHeaderAnnexB(rec), annexB(true, testSPS, testPPS); !bytes.Equal(got, want) {
		t.Fatalf("seqHeaderAnnexB = %x, want %x", got, want)
	}
	if h := annexB(true, testSPS, testPPS); !bytes.Equal(seqHeaderAnnexB(h), h) {
		t.Fatal("Annex B header not kept")
	}
}

func BenchmarkBGRAToNV12(b *testing.B) {
	for _, c := range []struct {
		name         string
		sw, sh, w, h int
	}{{"1080p", 1920, 1080, 1920, 1080}, {"1440p", 2560, 1440, 2560, 1440}, {"1440to1080", 2560, 1440, 1920, 1080}} {
		b.Run(c.name, func(b *testing.B) {
			f := solidFrame(c.sw, c.sh, 0, 0, 0, true)
			for i := range f.Pix {
				f.Pix[i] = byte(i * 7)
			}
			dst := BGRAToNV12(nil, f, c.w, c.h)
			b.SetBytes(int64(c.sw * c.sh * 4))
			b.ResetTimer()
			for b.Loop() {
				dst = BGRAToNV12(dst, f, c.w, c.h)
			}
		})
	}
}
