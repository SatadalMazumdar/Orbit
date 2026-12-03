// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin && !linux

package platform

import (
	"image"
	"os/exec"
	"path/filepath"
	"strings"
)

// PC screenshots (PROTOCOL 31) on the development stand-in: ~/Pictures/Screenshots (GNOME's folder) is watched,
// there is no lock check, no clipboard screenshot and nothing to pin.

func ScreenshotDirs() []string { return []string{filepath.Join(home(), "Pictures", "Screenshots")} }

func IsSystemScreenshot(path string) bool {
	name := filepath.Base(path)
	return !strings.HasPrefix(name, ".") && strings.EqualFold(filepath.Ext(name), ".png")
}

func ClipboardSeq() uint32                        { return 0 }
func ClipboardShot() (image.Image, uint32, error) { return nil, 0, ErrUnsupported }
func ScreenLocked() bool                          { return false }
func ShowInFolder(path string) error              { return exec.Command("xdg-open", filepath.Dir(path)).Start() }
func PinFolder(dir string, pin bool) error        { return nil }
