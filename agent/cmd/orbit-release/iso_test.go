// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestISOTimes builds a small Rock Ridge + Joliet image like mac/build.sh does, pins its times, and checks that
// every timestamp holds the pinned time and the image no longer depends on when it was made.
func TestISOTimes(t *testing.T) {
	gen, err := exec.LookPath("genisoimage")
	if err != nil {
		t.Skip("genisoimage not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	exe := filepath.Join(src, "Orbit.app", "Contents", "MacOS")
	if err := os.MkdirAll(exe, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(exe, "Orbit"), []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(src, "Orbit.app", "Contents", "Info.plist"), []byte("<plist/>"), 0o644)
	os.Symlink("/Applications", filepath.Join(src, "Applications"))

	pin := time.Unix(defaultEpoch, 0).UTC()
	var images [][]byte
	for i, when := range []time.Time{pin.Add(time.Hour), pin.Add(50 * time.Hour)} {
		filepath.Walk(src, func(p string, _ os.FileInfo, _ error) error { return os.Chtimes(p, when, when) })
		img := filepath.Join(dir, string(rune('a'+i))+".iso")
		cmd := exec.Command(gen, "-quiet", "-V", "Orbit", "-R", "-J", "-joliet-long", "-iso-level", "3",
			"-uid", "0", "-gid", "0", "-o", img, src)
		cmd.Env = append(os.Environ(), "TZ=Asia/Kolkata") // a non-UTC zone must not leak into the image
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("genisoimage: %v\n%s", err, out)
		}
		if err := isoTimes(img, pin); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(img)
		images = append(images, b)
	}
	if !bytes.Equal(images[0], images[1]) {
		t.Error("pinned images differ")
	}
	want7 := make([]byte, 7)
	putISOTime(want7, pin)
	n, err := walkISOTimes(images[0], func(b []byte) {
		if len(b) == 7 && !bytes.Equal(b, want7) {
			t.Errorf("stamp % x, want % x", b, want7)
		}
		if len(b) == 17 && string(b[:16]) != "2026010100000000" {
			t.Errorf("volume date %q", b)
		}
	})
	if err != nil || n < 20 { // 2 descriptors × 4, plus records and TF entries
		t.Errorf("%d stamps, %v", n, err)
	}
}
