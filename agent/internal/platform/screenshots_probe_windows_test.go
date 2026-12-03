// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"os"
	"testing"
)

// TestScreenshotsProbe reads the PC screenshot helpers (PROTOCOL 31) on the real machine, changing nothing (no
// clipboard write, no Quick Access pin). Run on the PC, unlocked, with
//
//	ORBIT_PROBE=1 platform.test.exe -test.run TestScreenshotsProbe -test.v
func TestScreenshotsProbe(t *testing.T) {
	if os.Getenv("ORBIT_PROBE") != "1" {
		t.Skip("set ORBIT_PROBE=1 to probe this machine")
	}
	dirs := ScreenshotDirs()
	t.Logf("screenshot folders %q", dirs)
	if len(dirs) != 1 || dirs[0] == "" {
		t.Fatal("no Screenshots folder")
	}
	if ScreenLocked() {
		t.Error("ScreenLocked on an unlocked desktop")
	}
	seq := ClipboardSeq()
	img, at, err := ClipboardShot()
	t.Logf("clipboard seq %d (read at %d), screenshot tool image: %v, err %v", seq, at, img != nil, err)
	if seq == 0 {
		t.Error("no clipboard sequence number")
	}
}
