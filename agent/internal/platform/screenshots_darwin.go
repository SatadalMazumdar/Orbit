// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"orbit/internal/cocoa"
)

// PC screenshots on macOS (PROTOCOL 31): the screenshot location, the lock check and Finder's "Reveal". The
// Finder sidebar can't be scripted without private API, so PinFolder does nothing (the menu bar has "Open phone
// screenshots" instead); screenshots copied to the clipboard (Ctrl+Shift+Cmd+4) aren't watched.

// ScreenshotDirs is `defaults read com.apple.screencapture location`, else the Desktop.
func ScreenshotDirs() []string {
	h := home()
	out, err := tool(5*time.Second, "/usr/bin/defaults", "read", "com.apple.screencapture", "location")
	if err == nil {
		if p := ParseScreencaptureLocation(out, h); p != "" {
			return []string{p}
		}
	}
	return []string{filepath.Join(h, "Desktop")}
}

// IsSystemScreenshot: the file carries Spotlight's kMDItemIsScreenCapture attribute (set by screencapture in
// every language), or has the system's screenshot name.
func IsSystemScreenshot(path string) bool {
	name := filepath.Base(path)
	if MacShotName(name) {
		return true
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg":
	default:
		return false
	}
	n, err := unix.Lgetxattr(path, "com.apple.metadata:kMDItemIsScreenCapture", nil)
	return err == nil && n > 0 && !strings.HasPrefix(name, ".")
}

// ClipboardSeq is the pasteboard's change count.
func ClipboardSeq() uint32 { return uint32(changeCount()) }

// ClipboardShot: macOS clipboard screenshots aren't sent (only saved files are, PROTOCOL 31.1).
func ClipboardShot() (image.Image, uint32, error) { return nil, ClipboardSeq(), nil }

var sessionDict = sync.OnceValue(func() func() uintptr {
	var f func() uintptr
	if !cocoa.Func(&f, "CoreGraphics", "CGSessionCopyCurrentDictionary") {
		return nil
	}
	return f
})

// ScreenLocked reads CGSSessionScreenIsLocked from the login session's dictionary.
func ScreenLocked() (locked bool) {
	f := sessionDict()
	if f == nil {
		return false
	}
	cocoa.Pool(func() {
		d := cocoa.ID(f())
		if d == 0 {
			return
		}
		defer cocoa.Release(d) // a Copy: ours to release (toll-free bridged to NSDictionary)
		v := cocoa.Send(d, "objectForKey:", cocoa.String("CGSSessionScreenIsLocked"))
		locked = v != 0 && cocoa.Get[bool](v, "boolValue")
	})
	return locked
}

// ShowInFolder reveals the file in Finder (`open -R`).
func ShowInFolder(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	_, err = tool(toolWait, "/usr/bin/open", "-R", abs)
	return err
}

// PinFolder: nothing to pin on macOS.
func PinFolder(dir string, pin bool) error { return nil }
