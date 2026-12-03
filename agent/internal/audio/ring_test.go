// SPDX-License-Identifier: GPL-3.0-or-later

package audio

import (
	"math"
	"testing"
	"time"
)

func TestFindRender(t *testing.T) {
	rs := []Render{{ID: "spk", Container: machineContainerID}, {ID: "xm5", Addr: "F8DF15A1B2C3", Container: "{c1}"},
		{ID: "le", Container: "{C2}"}}
	for _, c := range []struct{ addr, cont, want string }{
		{"F8:DF:15:A1:B2:C3", "", "xm5"}, {"f8df15a1b2c3", "{zz}", "xm5"}, {"", "{c2}", "le"}, {"AABBCCDDEEFF", "{C1}", "xm5"},
		{"AABBCCDDEEFF", "", ""}, {"", machineContainerID, ""}, {"", "", ""},
	} {
		r, ok := FindRender(rs, c.addr, c.cont)
		if r.ID != c.want || ok != (c.want != "") {
			t.Errorf("FindRender(%q, %q) = %q %v, want %q", c.addr, c.cont, r.ID, ok, c.want)
		}
	}
}

func TestFindTone(t *testing.T) {
	const rate = 16000
	tone := &findTone{rate: rate}
	peak := func(from, to time.Duration) float64 {
		p := 0.0
		for n := int64(from.Seconds() * rate); n < int64(to.Seconds()*rate); n++ {
			p = math.Max(p, math.Abs(tone.sample(n)))
		}
		return p
	}
	if v := tone.sample(0); v != 0 {
		t.Errorf("first sample %v: a beep must fade in", v)
	}
	first, late := peak(0, time.Second), peak(20*time.Second, 21*time.Second)
	if first <= 0 || first > 0.1 || late < 0.35 || late > toneMax+1e-9 {
		t.Errorf("ramp: first second peak %.3f, after 20 s %.3f", first, late)
	}
	if p := peak(700*time.Millisecond, 1000*time.Millisecond); p != 0 { // the pause after three beeps
		t.Errorf("pause not quiet: %v", p)
	}
	if p := peak(160*time.Millisecond, 205*time.Millisecond); p != 0 { // gap between beeps 1 and 2
		t.Errorf("gap not quiet: %v", p)
	}
	buf := make([]int16, 4000)
	tone.fill(buf)
	if tone.n != 4000 {
		t.Errorf("fill advanced %d", tone.n)
	}
}
