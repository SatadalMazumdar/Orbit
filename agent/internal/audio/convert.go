// SPDX-License-Identifier: GPL-3.0-or-later

package audio

import (
	"encoding/binary"
	"math"
)

// Format conversion for listening to this PC on a phone (PROTOCOL 29.2): WASAPI loopback delivers the output
// device's mix format (usually 32-bit float, 48 kHz or 44.1 kHz, 2 or more channels); the phone gets 48 kHz
// stereo PCM16, or 24 kHz mono for "Low data". Pure Go, so it is tested on every OS.

// Listen formats.
const (
	ListenRate        = 48000
	ListenChannels    = 2
	ListenLowRate     = 24000
	ListenLowChannels = 1
)

// PCMFormat is an interleaved input format.
type PCMFormat struct {
	Rate     int
	Channels int
	Bits     int  // container bits per sample: 16, 24 or 32
	Float    bool // IEEE float (Bits 32)
}

// Valid reports whether Converter can read f.
func (f PCMFormat) Valid() bool {
	switch {
	case f.Rate < 8000 || f.Rate > 384000 || f.Channels < 1 || f.Channels > 32:
		return false
	case f.Float:
		return f.Bits == 32
	}
	return f.Bits == 16 || f.Bits == 24 || f.Bits == 32
}

func (f PCMFormat) frameBytes() int { return f.Channels * f.Bits / 8 }

// Converter turns f into 48 kHz stereo PCM16LE (front left / right; mono is doubled), resampling linearly.
// It keeps state between packets; not safe for concurrent use.
type Converter struct {
	f    PCMFormat
	step float64    // input frames per output frame
	pos  float64    // next output position, in input frames from the first frame of the next packet (≥ -1)
	last [2]float32 // the previous packet's last frame
	have bool
}

// NewConverter returns a converter from f (nil when f isn't readable).
func NewConverter(f PCMFormat) *Converter {
	if !f.Valid() {
		return nil
	}
	return &Converter{f: f, step: float64(f.Rate) / ListenRate}
}

func (c *Converter) sample(b []byte) float32 {
	switch {
	case c.f.Float:
		return math.Float32frombits(binary.LittleEndian.Uint32(b))
	case c.f.Bits == 16:
		return float32(int16(binary.LittleEndian.Uint16(b))) / 32768
	case c.f.Bits == 24:
		v := int32(uint32(b[0])<<8|uint32(b[1])<<16|uint32(b[2])<<24) >> 8
		return float32(v) / (1 << 23)
	}
	return float32(int32(binary.LittleEndian.Uint32(b))) / (1 << 31)
}

// Convert converts whole frames of in (a trailing partial frame is ignored) and returns PCM16LE stereo at 48 kHz.
func (c *Converter) Convert(in []byte) []byte {
	fb, bps := c.f.frameBytes(), c.f.Bits/8
	n := len(in) / fb
	if n == 0 {
		return nil
	}
	frames := make([][2]float32, n)
	for i := range frames {
		b := in[i*fb:]
		l := c.sample(b)
		r := l
		if c.f.Channels > 1 {
			r = c.sample(b[bps:])
		}
		frames[i] = [2]float32{l, r}
	}
	at := func(i int) [2]float32 {
		if i < 0 {
			return c.last
		}
		return frames[i]
	}
	if !c.have {
		c.pos, c.have = 0, true
	}
	out := make([]byte, 0, int(float64(n)/c.step+2)*4)
	for c.pos <= float64(n-1) {
		i := int(math.Floor(c.pos))
		frac := float32(c.pos - float64(i))
		a := at(i)
		v := a
		if frac > 0 && i+1 < n {
			b := at(i + 1)
			v = [2]float32{a[0] + (b[0]-a[0])*frac, a[1] + (b[1]-a[1])*frac}
		}
		out = binary.LittleEndian.AppendUint16(out, uint16(toPCM16(v[0])))
		out = binary.LittleEndian.AppendUint16(out, uint16(toPCM16(v[1])))
		c.pos += c.step
	}
	c.pos -= float64(n)
	c.last = frames[n-1]
	return out
}

func toPCM16(v float32) int16 {
	switch {
	case v != v: // NaN
		return 0
	case v >= 1:
		return math.MaxInt16
	case v <= -1:
		return math.MinInt16
	}
	return int16(math.Round(float64(v) * 32767))
}

// Downmixer turns 48 kHz stereo PCM16LE into 24 kHz mono ("Low data"): each output sample averages two frames
// of both channels (a crude low-pass that is enough for speech and casual listening). Keeps an odd frame for the
// next packet; not safe for concurrent use.
type Downmixer struct {
	odd  [2]int16
	have bool
}

// Downmix converts in (whole 4-byte frames).
func (d *Downmixer) Downmix(in []byte) []byte {
	out := make([]byte, 0, len(in)/4+2)
	frame := func(i int) [2]int16 {
		return [2]int16{int16(binary.LittleEndian.Uint16(in[i*4:])), int16(binary.LittleEndian.Uint16(in[i*4+2:]))}
	}
	n := len(in) / 4
	for i := 0; i < n; i++ {
		f := frame(i)
		if !d.have {
			d.odd, d.have = f, true
			continue
		}
		sum := int32(d.odd[0]) + int32(d.odd[1]) + int32(f[0]) + int32(f[1])
		out = binary.LittleEndian.AppendUint16(out, uint16(int16(sum/4)))
		d.have = false
	}
	return out
}
