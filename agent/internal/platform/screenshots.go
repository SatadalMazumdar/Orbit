// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// PC screenshots (PROTOCOL 31): where this PC's own screenshots appear, the clipboard image the Snipping Tool leaves,
// pinning the received-screenshots folder and showing a file in its folder. Per OS in screenshots_windows.go,
// screenshots_darwin.go and screenshots_other.go:
//
//	ScreenshotDirs() []string                     // folders where the system saves new screenshots
//	IsSystemScreenshot(path string) bool          // the file looks like a screenshot the system took
//	ClipboardSeq() uint32                         // changes with every clipboard write (0 = unknown)
//	ClipboardShot() (img image.Image, seq uint32, err error) // a screenshot tool's image on the clipboard; nil = none
//	ScreenLocked() bool                           // locked, or a secure desktop (UAC) is in front
//	ShowInFolder(path string) error               // the folder with the file selected
//	PinFolder(dir string, pin bool) error         // Explorer's Quick Access (Windows; nil elsewhere)
//
// The parsing below is pure, so its tests run on any OS.

import (
	"encoding/binary"
	"errors"
	"image"
	"path/filepath"
	"strings"
)

// screenshotTools are the processes whose clipboard images count as screenshots (Windows): the Snipping Tool,
// the Win+Shift+S overlay and Snip & Sketch. Any other app copying an image (a browser's "Copy image") doesn't.
var screenshotTools = []string{"snippingtool.exe", "screenclippinghost.exe", "screensketch.exe"}

// IsScreenshotTool reports whether exe (a full path or a file name) is one of the screenshot tools.
func IsScreenshotTool(exe string) bool {
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(exe, `\`, "/")))
	for _, t := range screenshotTools {
		if base == t {
			return true
		}
	}
	return false
}

// macShotPrefixes are the names macOS gives screenshots ("Screenshot 2026-11-05 at 01.32.10.png"; before macOS 10.14
// "Screen Shot …"), in the languages most often seen. Files carrying the kMDItemIsScreenCapture attribute count too.
var macShotPrefixes = []string{"screenshot ", "screen shot ", "bildschirmfoto ", "capture d’écran ", "capture d'écran ",
	"captura de pantalla ", "schermata ", "スクリーンショット ", "截屏", "屏幕快照 ", "снимок экрана "}

// MacShotName reports whether a file name looks like a macOS screenshot (PNG or JPEG, not hidden).
func MacShotName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg":
	default:
		return false
	}
	low := strings.ToLower(name)
	for _, p := range macShotPrefixes {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}

// ParseScreencaptureLocation reads `defaults read com.apple.screencapture location`: a path, maybe with "~"; ""
// when unset or not absolute (the caller falls back to the Desktop).
func ParseScreencaptureLocation(out, home string) string {
	p := strings.TrimSpace(out)
	if p == "" || strings.ContainsAny(p, "\r\n\x00") || strings.Contains(p, "does not exist") {
		return ""
	}
	if p == "~" {
		p = home
	} else if strings.HasPrefix(p, "~/") {
		p = filepath.Join(home, p[2:])
	}
	if !filepath.IsAbs(p) {
		return ""
	}
	return filepath.Clean(p)
}

// maxDIBPixels bounds a clipboard bitmap (as MaxClipboardPixels).
const maxDIBPixels = MaxClipboardPixels

// DecodeDIB reads a packed Windows DIB (CF_DIB / CF_DIBV5: a BITMAPINFOHEADER, V4 or V5 header, optional colour
// masks, then the rows) with 24 or 32 bits per pixel, BI_RGB or BI_BITFIELDS, bottom-up or top-down. Screenshots
// are opaque, so alpha is always 255 (tools leave it 0 in 32-bit DIBs).
func DecodeDIB(b []byte) (*image.RGBA, error) {
	le := binary.LittleEndian
	if len(b) < 40 {
		return nil, errors.New("dib: too short")
	}
	hdr := int(le.Uint32(b[0:]))
	if hdr != 40 && hdr != 52 && hdr != 56 && hdr != 108 && hdr != 124 || len(b) < hdr {
		return nil, errors.New("dib: unknown header")
	}
	w, h := int(int32(le.Uint32(b[4:]))), int(int32(le.Uint32(b[8:])))
	bpp, comp := int(le.Uint16(b[14:])), le.Uint32(b[16:])
	topDown := h < 0
	if topDown {
		h = -h
	}
	if w <= 0 || h <= 0 || w > 1<<16 || h > 1<<16 || w*h > maxDIBPixels {
		return nil, errors.New("dib: bad size")
	}
	if bpp != 24 && bpp != 32 {
		return nil, errors.New("dib: unsupported bit depth")
	}
	rm, gm, bm := uint32(0x00FF0000), uint32(0x0000FF00), uint32(0x000000FF)
	off := hdr
	switch comp {
	case 0: // BI_RGB
	case 3: // BI_BITFIELDS: masks in the header (V4/V5) or right after a 40-byte one
		if bpp != 32 {
			return nil, errors.New("dib: bitfields need 32 bits")
		}
		if hdr == 40 {
			if len(b) < 52 {
				return nil, errors.New("dib: too short")
			}
			off = 52
		}
		rm, gm, bm = le.Uint32(b[40:]), le.Uint32(b[44:]), le.Uint32(b[48:])
	default:
		return nil, errors.New("dib: compressed")
	}
	if n := le.Uint32(b[32:]); n > 0 && n <= 256 { // an optional colour table (unused at 24/32 bpp) comes first
		off += 4 * int(n)
	}
	stride := (w*bpp + 31) / 32 * 4
	if len(b)-off < stride*h {
		return nil, errors.New("dib: truncated")
	}
	shift := func(m uint32) (uint, uint32) {
		if m == 0 {
			return 0, 0
		}
		s := uint(0)
		for m&1 == 0 {
			m >>= 1
			s++
		}
		return s, m
	}
	rs, rmx := shift(rm)
	gs, gmx := shift(gm)
	bs, bmx := shift(bm)
	scale := func(v, max uint32) uint8 {
		if max == 0 {
			return 0
		}
		return uint8(v * 255 / max)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		sy := h - 1 - y
		if topDown {
			sy = y
		}
		row := b[off+sy*stride:]
		dst := img.Pix[y*img.Stride:]
		for x := range w {
			d := dst[x*4 : x*4+4 : x*4+4]
			if bpp == 24 {
				p := row[x*3 : x*3+3 : x*3+3]
				d[0], d[1], d[2] = p[2], p[1], p[0]
			} else {
				v := le.Uint32(row[x*4:])
				d[0], d[1], d[2] = scale(v>>rs&rmx, rmx), scale(v>>gs&gmx, gmx), scale(v>>bs&bmx, bmx)
			}
			d[3] = 0xFF
		}
	}
	return img, nil
}
