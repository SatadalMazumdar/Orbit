// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"encoding/binary"
	"math"
)

// Alert beep (PROTOCOL 32, left-behind alerts): a short, clear double beep every 1.5 s, made in memory so it sounds
// the same on every PC and doesn't depend on the sound scheme.
//
//	StartAlertBeep()  starts the loop (again: keeps going); StopAlertBeep() ends it

// alertBeepWAV is one cycle: two 140 ms beeps at 1760 Hz with a 90 ms gap, then silence to 1.5 s (16-bit mono PCM).
func alertBeepWAV() []byte {
	const rate = 22050
	n := rate * 3 / 2
	pcm := make([]byte, n*2)
	beep := func(start, length int) {
		for i := 0; i < length; i++ {
			env := 1.0 // 8 ms fade in/out so the beep doesn't click
			if f := float64(min(i, length-i)) / (rate * 0.008); f < 1 {
				env = f
			}
			v := int16(0.7 * env * math.MaxInt16 * math.Sin(2*math.Pi*1760*float64(i)/rate))
			binary.LittleEndian.PutUint16(pcm[(start+i)*2:], uint16(v))
		}
	}
	l := rate * 140 / 1000
	beep(0, l)
	beep(l+rate*90/1000, l)
	h := make([]byte, 44)
	copy(h, "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(pcm)))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1) // PCM
	binary.LittleEndian.PutUint16(h[22:], 1) // mono
	binary.LittleEndian.PutUint32(h[24:], rate)
	binary.LittleEndian.PutUint32(h[28:], rate*2)
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(len(pcm)))
	return append(h, pcm...)
}
