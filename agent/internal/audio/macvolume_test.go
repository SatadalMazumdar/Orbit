// SPDX-License-Identifier: GPL-3.0-or-later

package audio

import "testing"

func TestFourCC(t *testing.T) {
	for s, want := range map[string]uint32{"dOut": 0x644F7574, "outp": 0x6F757470, "dev#": 0x64657623, "uid ": 0x75696420} {
		if got := fourCC(s); got != want {
			t.Errorf("fourCC(%q) = %#x, want %#x", s, got, want)
		}
	}
}

func TestParseVolumeSettings(t *testing.T) {
	for _, c := range []struct {
		out          string
		level        int
		muted, found bool
	}{
		{"output volume:50, input volume:75, alert volume:100, output muted:false\n", 50, false, true},
		{"output volume:0, input volume:75, alert volume:100, output muted:true\n", 0, true, true},
		{"output volume:missing value, input volume:missing value, alert volume:100, output muted:missing value\n", 0, false, false},
		{"", 0, false, false},
	} {
		level, muted, ok := parseVolumeSettings(c.out)
		if level != c.level || muted != c.muted || ok != c.found {
			t.Errorf("parseVolumeSettings(%q) = %d %v %v", c.out, level, muted, ok)
		}
	}
	for v, want := range map[float32]int{0: 0, 0.5: 50, 0.995: 100, 1.2: 100, -1: 0, 0.333: 33} {
		if got := scalarLevel(v); got != want {
			t.Errorf("scalarLevel(%v) = %d, want %d", v, got, want)
		}
	}
}
