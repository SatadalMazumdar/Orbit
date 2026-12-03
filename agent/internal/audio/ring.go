// SPDX-License-Identifier: GPL-3.0-or-later

package audio

import (
	"math"
	"strings"
	"time"
)

// Find tone for a Bluetooth audio accessory (docs/PROTOCOL.md 12, "Ring an accessory of a PC"): played on that
// device's own render endpoint (Ring), never through the default output, and without touching any volume setting.

// RingFor is the longest a ring lasts.
const RingFor = 30 * time.Second

// Render is an active playback endpoint with what ties it to a Bluetooth device.
type Render struct {
	ID        string
	Name      string
	Addr      string // Bluetooth address of the device behind it, 12 uppercase hex ("" = not Bluetooth / unknown)
	Container string // PnP container id, lowercase "{…}"
}

// machineContainerID is the container Windows gives everything built into the PC: it never identifies a device.
const machineContainerID = "{00000000-0000-0000-ffff-ffffffffffff}"

// FindRender picks the endpoint of the Bluetooth device with address addr (any format) or PnP container id:
// an address match first, then the container.
func FindRender(rs []Render, addr, container string) (Render, bool) {
	a := strings.ToUpper(strings.NewReplacer(":", "", "-", "").Replace(addr))
	if len(a) == 12 {
		for _, r := range rs {
			if r.Addr == a {
				return r, true
			}
		}
	}
	c := strings.ToLower(container)
	if c != "" && c != machineContainerID {
		for _, r := range rs {
			if strings.ToLower(r.Container) == c {
				return r, true
			}
		}
	}
	return Render{}, false
}

// findTone is the find pattern: three rising beeps (2.0, 2.5, 3.15 kHz; 150 ms each, 60 ms apart), then 650 ms
// of quiet, repeated. Every beep has 6 ms raised-cosine edges (no clicks). The level ramps from toneStart to
// toneMax over toneRamp so headphones on someone's ears never blast, and stays there.
type findTone struct {
	rate int
	n    int64 // samples generated so far
}

const (
	toneStart = 0.06 // ≈ -24 dBFS
	toneMax   = 0.4  // ≈ -8 dBFS
	toneRamp  = 12 * time.Second
	beepLen   = 150 * time.Millisecond
	beepGap   = 60 * time.Millisecond
	tonePause = 650 * time.Millisecond
	toneEdge  = 6 * time.Millisecond
)

var toneFreqs = [3]float64{2000, 2500, 3150}

// sample is the tone at sample index n, -1..1.
func (t *findTone) sample(n int64) float64 {
	rate := float64(t.rate)
	at := float64(n) / rate // seconds since start
	gain := toneMax
	if r := toneRamp.Seconds(); at < r {
		gain = toneStart + (toneMax-toneStart)*at/r
	}
	slot := (beepLen + beepGap).Seconds()
	period := 3*slot - beepGap.Seconds() + tonePause.Seconds()
	p := math.Mod(at, period)
	i := int(p / slot)
	if i > 2 {
		return 0
	}
	in := p - float64(i)*slot // time inside this beep's slot
	bl, edge := beepLen.Seconds(), toneEdge.Seconds()
	if in >= bl {
		return 0
	}
	env := 1.0
	switch {
	case in < edge:
		env = 0.5 - 0.5*math.Cos(math.Pi*in/edge)
	case in > bl-edge:
		env = 0.5 - 0.5*math.Cos(math.Pi*(bl-in)/edge)
	}
	return gain * env * math.Sin(2*math.Pi*toneFreqs[i]*in)
}

// fill writes the next len(dst) samples as PCM16.
func (t *findTone) fill(dst []int16) {
	for i := range dst {
		dst[i] = int16(math.Round(t.sample(t.n) * 32767))
		t.n++
	}
}
