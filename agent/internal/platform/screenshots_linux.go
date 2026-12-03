// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

// PC screenshots (PROTOCOL 31) on Linux: GNOME (42+) and KDE Spectacle save to <Pictures>/Screenshots, which Orbit
// watches. The lock state comes from logind (LockedHint) or the desktop's screen saver. There is no clipboard
// screenshot sequence to watch and nothing to pin.

import (
	"image"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"
)

func ScreenshotDirs() []string { return []string{filepath.Join(PicturesDir(), "Screenshots")} }

// IsSystemScreenshot: a visible PNG in the screenshots folder (GNOME "Screenshot from …png", Spectacle
// "Screenshot_….png").
func IsSystemScreenshot(path string) bool {
	name := filepath.Base(path)
	return !strings.HasPrefix(name, ".") && strings.EqualFold(filepath.Ext(name), ".png")
}

func ClipboardSeq() uint32                        { return 0 }
func ClipboardShot() (image.Image, uint32, error) { return nil, 0, ErrUnsupported }
func PinFolder(dir string, pin bool) error        { return nil }

// ScreenLocked reports whether this user's session is locked (logind LockedHint, else GNOME's / the freedesktop
// screen saver being active).
func ScreenLocked() bool {
	if v, err := sessionProp("LockedHint"); err == nil {
		if vBool(v) {
			return true
		}
	}
	conn, err := sessionBus()
	if err != nil {
		return false
	}
	for _, s := range []struct{ dest, path, iface string }{
		{"org.gnome.ScreenSaver", "/org/gnome/ScreenSaver", "org.gnome.ScreenSaver"},
		{"org.freedesktop.ScreenSaver", "/ScreenSaver", "org.freedesktop.ScreenSaver"},
	} {
		if !dbusHasOwner(conn, s.dest) {
			continue
		}
		var active bool
		if dbusCall(conn, s.dest, dbus.ObjectPath(s.path), s.iface+".GetActive", []any{&active}) == nil {
			return active
		}
	}
	return false
}

// ShowInFolder shows the file selected in the file manager (org.freedesktop.FileManager1), else opens its folder.
func ShowInFolder(path string) error {
	if conn, err := sessionBus(); err == nil && dbusAvailable(conn, "org.freedesktop.FileManager1") {
		abs, _ := filepath.Abs(path)
		u := (&url.URL{Scheme: "file", Path: abs}).String()
		if dbusCall(conn, "org.freedesktop.FileManager1", "/org/freedesktop/FileManager1",
			"org.freedesktop.FileManager1.ShowItems", nil, []string{u}, "") == nil {
			return nil
		}
	}
	return OpenPath(filepath.Dir(path))
}
