// SPDX-License-Identifier: GPL-3.0-or-later

package audio

import (
	"encoding/binary"
	"math"
	"testing"
)

func f32(vals ...float32) []byte {
	var b []byte
	for _, v := range vals {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
	}
	return b
}

func pcm16(b []byte) []int16 {
	out := make([]int16, len(b)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(b[i*2:]))
	}
	return out
}

func TestConverterFormats(t *testing.T) {
	if NewConverter(PCMFormat{Rate: 48000, Channels: 2, Bits: 12}) != nil || NewConverter(PCMFormat{Rate: 48000, Channels: 0, Bits: 16}) != nil ||
		NewConverter(PCMFormat{Rate: 48000, Channels: 2, Bits: 16, Float: true}) != nil {
		t.Fatal("accepted a format it can't read")
	}
	// 48 kHz float, 4 channels: front left/right kept, the rest dropped; clipped at ±1.
	c := NewConverter(PCMFormat{Rate: 48000, Channels: 4, Bits: 32, Float: true})
	got := pcm16(c.Convert(f32(0.5, -0.5, 0.9, 0.9, 2, -2, 0, 0)))
	want := []int16{16384, -16384, 32767, -32768}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if d := int(got[i]) - int(want[i]); d < -1 || d > 1 {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	// 16-bit mono is doubled; a partial trailing frame is ignored.
	c = NewConverter(PCMFormat{Rate: 48000, Channels: 1, Bits: 16})
	in := binary.LittleEndian.AppendUint16(nil, uint16(1000))
	if got := pcm16(c.Convert(append(in, 7))); len(got) != 2 || got[0] != got[1] || got[0] < 999 || got[0] > 1001 {
		t.Fatalf("mono: %v", got)
	}
	// 24-bit packed.
	c = NewConverter(PCMFormat{Rate: 48000, Channels: 1, Bits: 24})
	if got := pcm16(c.Convert([]byte{0, 0, 0xc0})); got[0] != -16384 && got[0] != -16383 {
		t.Fatalf("24-bit: %v", got)
	}
}

// 44.1 kHz in → 48 kHz out keeps its length over many packets (no drift, no gaps at packet borders).
func TestConverterResamples(t *testing.T) {
	c := NewConverter(PCMFormat{Rate: 44100, Channels: 2, Bits: 32, Float: true})
	frames := 0
	for p := 0; p < 100; p++ { // 100 × 441 frames = 1 s
		var in []float32
		for i := 0; i < 441; i++ {
			v := float32(0.5) // a constant: the output must stay constant across borders
			in = append(in, v, v)
		}
		out := pcm16(c.Convert(f32(in...)))
		frames += len(out) / 2
		for _, s := range out {
			if s < 16380 || s > 16386 {
				t.Fatalf("packet %d: sample %d", p, s)
			}
		}
	}
	if frames < 47990 || frames > 48010 {
		t.Fatalf("1 s of 44.1 kHz became %d frames", frames)
	}
}

func TestDownmix(t *testing.T) {
	var in []byte
	for _, v := range []int16{100, 300, 200, 400, 1000, 1000} { // frames (100,300) (200,400) (1000,1000)
		in = binary.LittleEndian.AppendUint16(in, uint16(v))
	}
	var d Downmixer
	got := pcm16(d.Downmix(in))
	if len(got) != 1 || got[0] != 250 {
		t.Fatalf("got %v", got)
	}
	// the odd frame waits for the next packet
	more := binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(nil, uint16(0)), uint16(0))
	if got := pcm16(d.Downmix(more)); len(got) != 1 || got[0] != 500 {
		t.Fatalf("carried: %v", got)
	}
}

// A rising ramp split into packets stays rising at the packet borders (the previous packet's last frame is used).
func TestConverterBorders(t *testing.T) {
	c := NewConverter(PCMFormat{Rate: 32000, Channels: 1, Bits: 32, Float: true})
	last := int16(math.MinInt16)
	x := float32(0)
	for p := 0; p < 20; p++ {
		var in []float32
		for i := 0; i < 37; i++ { // odd packet sizes
			in = append(in, x)
			x += 0.0005
		}
		for i, s := range pcm16(c.Convert(f32(in...))) {
			if i%2 == 0 {
				if s < last {
					t.Fatalf("packet %d: %d after %d", p, s, last)
				}
				last = s
			}
		}
	}
}
