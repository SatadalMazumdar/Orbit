// SPDX-License-Identifier: GPL-3.0-or-later

package audio

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestPeakLevel(t *testing.T) {
	pcm := func(samples ...int16) []byte {
		b := make([]byte, 2*len(samples))
		for i, s := range samples {
			binary.LittleEndian.PutUint16(b[2*i:], uint16(s))
		}
		return b
	}
	for _, c := range []struct {
		in   []byte
		want float64
	}{
		{nil, 0}, {pcm(0, 0), 0}, {pcm(32767), 1}, {pcm(-32768), 1}, {pcm(100, -1036), 0.5}, {pcm(32), 0}, {[]byte{1}, 0},
	} {
		if got := PeakLevel(c.in); math.Abs(got-c.want) > 0.01 {
			t.Errorf("PeakLevel(%v) = %.3f, want %.2f", c.in, got, c.want)
		}
	}
}
