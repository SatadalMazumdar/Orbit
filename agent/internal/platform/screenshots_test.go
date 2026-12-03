// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"encoding/binary"
	"runtime"
	"testing"
)

func dibHeader(hdr, w, h, bpp, comp int) []byte {
	b := make([]byte, hdr)
	le := binary.LittleEndian
	le.PutUint32(b[0:], uint32(hdr))
	le.PutUint32(b[4:], uint32(int32(w)))
	le.PutUint32(b[8:], uint32(int32(h)))
	le.PutUint16(b[12:], 1)
	le.PutUint16(b[14:], uint16(bpp))
	le.PutUint32(b[16:], uint32(comp))
	return b
}

func TestDecodeDIB(t *testing.T) {
	// 24 bpp, top-down, 2×2: rows padded to 8 bytes
	b := dibHeader(40, 2, -2, 24, 0)
	b = append(b, 1, 2, 3, 4, 5, 6, 0, 0, 7, 8, 9, 10, 11, 12, 0, 0)
	img, err := DecodeDIB(b)
	if err != nil {
		t.Fatal(err)
	}
	if c := img.RGBAAt(0, 0); c.R != 3 || c.G != 2 || c.B != 1 || c.A != 255 {
		t.Fatalf("top-left %v", c)
	}
	if c := img.RGBAAt(1, 1); c.R != 12 || c.B != 10 {
		t.Fatalf("bottom-right %v", c)
	}
	// 32 bpp BI_BITFIELDS (masks after a 40-byte header), bottom-up, alpha 0 → opaque
	b = dibHeader(40, 1, 2, 32, 3)
	m := make([]byte, 12)
	binary.LittleEndian.PutUint32(m[0:], 0x00FF0000)
	binary.LittleEndian.PutUint32(m[4:], 0x0000FF00)
	binary.LittleEndian.PutUint32(m[8:], 0x000000FF)
	b = append(append(b, m...), 0x10, 0x20, 0x30, 0, 0x40, 0x50, 0x60, 0)
	img, err = DecodeDIB(b)
	if err != nil {
		t.Fatal(err)
	}
	if c := img.RGBAAt(0, 0); c.R != 0x60 || c.G != 0x50 || c.B != 0x40 || c.A != 255 {
		t.Fatalf("bitfields %v", c)
	}
	for name, bad := range map[string][]byte{
		"short":      b[:20],
		"truncated":  append(dibHeader(40, 4, 4, 32, 0), 1, 2, 3),
		"8 bpp":      append(dibHeader(40, 1, 1, 8, 0), 0, 0, 0, 0),
		"rle":        append(dibHeader(40, 1, 1, 32, 1), 0, 0, 0, 0),
		"huge":       dibHeader(40, 1<<16, 1<<16, 32, 0),
		"zero width": dibHeader(40, 0, 1, 32, 0),
		"header":     dibHeader(41, 1, 1, 32, 0),
	} {
		if _, err := DecodeDIB(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestScreenshotNames(t *testing.T) {
	for exe, want := range map[string]bool{`C:\Program Files\WindowsApps\Microsoft.ScreenSketch\SnippingTool\SnippingTool.exe`: true,
		`C:\Windows\SystemApps\ScreenClippingHost.exe`: true, "ScreenSketch.exe": true, `C:\chrome.exe`: false, "": false,
		`C:\evil\snippingtool.exe.bak`: false} {
		if IsScreenshotTool(exe) != want {
			t.Errorf("%s: %v", exe, !want)
		}
	}
	for name, want := range map[string]bool{"Screenshot 2026-11-05 at 01.32.10.png": true, "Screen Shot 2018-01-01 at 1.png": true,
		"Bildschirmfoto 2026-11-05 um 01.32.10.png": true, ".Screenshot 2026.png": false, "Screenshot 2026.mov": false,
		"holiday.png": false, "screenshot x.JPG": true} {
		if MacShotName(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
	if runtime.GOOS == "windows" {
		return // macOS paths
	}
	for out, want := range map[string]string{"~/Pictures/Shots\n": "/Users/me/Pictures/Shots", "/tmp/x/": "/tmp/x", "~": "/Users/me",
		"": "", "relative/dir": "", "The domain/default pair of (com.apple.screencapture, location) does not exist": ""} {
		if got := ParseScreencaptureLocation(out, "/Users/me"); got != want {
			t.Errorf("%q: %q, want %q", out, got, want)
		}
	}
}
