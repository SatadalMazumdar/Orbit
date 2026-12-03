// SPDX-License-Identifier: GPL-3.0-or-later

package audio

import "testing"

func TestPickable(t *testing.T) {
	for _, c := range []struct {
		name, iface, desc, devnode string
		want                       bool
	}{
		{"Speakers (Realtek(R) Audio)", "Realtek(R) Audio", "Speakers", `HDAUDIO\FUNC_01&VEN_10EC`, true},
		{"Headphones (WH-1000XM4)", "WH-1000XM4", "Headphones", `BTHENUM\{0000110B-0000-1000-8000-00805F9B34FB}`, true},
		{"Headset (WH-1000XM4 Hands-Free)", "WH-1000XM4 Hands-Free", "Headset", `BTHHFENUM\BTHHFPAUDIO\8&1`, false},
		{"Headset (Pixel 7 Hands-Free AG Audio)", "", "Headset", "", false},
		{"CABLE Input (VB-Audio Virtual Cable)", "VB-Audio Virtual Cable", "CABLE Input", `ROOT\MEDIA\0000`, false},
		{"VoiceMeeter Input (VB-Audio VoiceMeeter VAIO)", "", "", "", false},
		{"LG ULTRAGEAR (NVIDIA High Definition Audio)", "NVIDIA High Definition Audio", "LG ULTRAGEAR", "", true},
	} {
		if got := pickable(c.name, c.iface, c.desc, c.devnode); got != c.want {
			t.Errorf("pickable(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
