// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"os"
	"testing"
	"time"
)

// TestMediaProbe prints the current media session (read-only). Run on real hardware with
//
//	ORBIT_PROBE=1 platform.test.exe -test.run TestMediaProbe -test.v
func TestMediaProbe(t *testing.T) {
	if os.Getenv("ORBIT_PROBE") != "1" {
		t.Skip("set ORBIT_PROBE=1 to probe this machine")
	}
	for i, key := range []string{"", "same"} {
		start := time.Now()
		np, err := NowPlaying(key)
		if err != nil {
			t.Fatalf("NowPlaying: %v", err)
		}
		if np == nil {
			t.Logf("no media session (%v)", time.Since(start).Round(time.Millisecond))
			return
		}
		if i == 1 {
			key = np.Key()
			start = time.Now()
			if np, err = NowPlaying(key); err != nil || np == nil {
				t.Fatalf("NowPlaying again: %v", err)
			}
		}
		art := np.Art
		np.Art = ""
		t.Logf("%+v art=%d bytes (prefix %.30q) (%v)", *np, len(art), art, time.Since(start).Round(time.Millisecond))
	}
	if os.Getenv("ORBIT_PROBE_CTL") == "1" { // changes playback of the current session
		for _, step := range []struct {
			action string
			pos    time.Duration
		}{{"pause", 0}, {"play_pause", 0}, {"seek", 12 * time.Second}, {"pause", 0}} {
			err := MediaControl(step.action, step.pos)
			time.Sleep(400 * time.Millisecond)
			np, _ := NowPlaying("x")
			if np != nil {
				np.Art = ""
				t.Logf("%s(%v): err=%v → state=%s pos=%v at=%v", step.action, step.pos, err, np.State, np.Position, np.At.Format("15:04:05.000"))
			}
		}
	}
	for _, id := range []string{"Spotify.exe", "Chrome", "MSEdge", "308046B0AF4A39CB", "Microsoft.ZuneMusic_8wekyb3d8bbwe!Microsoft.ZuneMusic"} {
		var n string
		withWinRT(func() error { n = shellAppName(id); return nil })
		t.Logf("shell name %q → %q (fallback %q)", id, n, AppFromAUMID(id))
	}
}
