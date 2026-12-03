// SPDX-License-Identifier: GPL-3.0-or-later

package audio

// Pure parts of the macOS audio code (audio_darwin.go), so the tests run on any OS.

import (
	"strconv"
	"strings"
)

// fourCC is a Core Audio four-character code ('dOut' → 0x644F7574).
func fourCC(s string) uint32 {
	var v uint32
	for i := 0; i < 4 && i < len(s); i++ {
		v = v<<8 | uint32(s[i])
	}
	return v
}

// parseVolumeSettings reads AppleScript's `get volume settings` as osascript prints it ("output volume:50, input
// volume:75, alert volume:100, output muted:false"); ok is false when the output volume is missing (no output
// device, or "missing value" for devices without a volume).
func parseVolumeSettings(out string) (level int, muted, ok bool) {
	for _, f := range strings.Split(strings.TrimSpace(out), ",") {
		k, v, found := strings.Cut(strings.TrimSpace(f), ":")
		if !found {
			continue
		}
		switch strings.TrimSpace(k) {
		case "output volume":
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				return 0, false, false
			}
			level, ok = min(max(n, 0), 100), true
		case "output muted":
			muted = strings.TrimSpace(v) == "true"
		}
	}
	return level, muted, ok
}

// scalarLevel turns a Core Audio volume scalar (0..1) into 0..100.
func scalarLevel(v float32) int { return min(max(int(v*100+0.5), 0), 100) }
