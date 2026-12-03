// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const cfDIB = 8

// SetClipboardImage replaces the clipboard with a PNG image (PROTOCOL 29.3, a phone's screenshot): as CF_DIB
// (32-bit, bottom-up) for every app and as the registered "PNG" format for apps that keep transparency.
func SetClipboardImage(pngData []byte) error { return setClipboardImage(pngData, false) }

// SetClipboardImagePrivate is SetClipboardImage marked private like SetClipboardPrivate (PROTOCOL 31.4, a received
// screenshot's Copy): Windows clipboard history, cloud clipboard and clipboard watchers (Orbit's too) skip it.
func SetClipboardImagePrivate(pngData []byte) error { return setClipboardImage(pngData, true) }

func setClipboardImage(pngData []byte, private bool) error {
	img, err := decodeClipPNG(pngData)
	if err != nil {
		return err
	}
	dib := dibOf(img)
	pngFormat, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(wstr("PNG"))))
	f := clipFormats()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(); err != nil {
		return err
	}
	defer noteOwnImage() // after closing: the screenshot watcher skips this clip (PROTOCOL 31.1)
	defer procCloseClipboard.Call()
	if r, _, e := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard: %w", e)
	}
	if private { // the markers first: a watcher woken by the image already sees them
		zero := []byte{0, 0, 0, 0}
		for _, m := range []struct {
			format uintptr
			data   []byte
		}{{f.exclude, zero[:1]}, {f.history, zero}, {f.cloud, zero}} {
			if m.format != 0 {
				if err := setClipData(m.format, m.data); err != nil {
					return err
				}
			}
		}
	}
	if err := setClipData(cfDIB, dib); err != nil {
		return err
	}
	if pngFormat != 0 {
		setClipData(pngFormat, pngData) // optional: CF_DIB is already there
	}
	return nil
}

// dibOf is a BITMAPINFOHEADER followed by 32-bit BGRA rows, bottom-up.
func dibOf(img image.Image) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]byte, 40+w*h*4)
	le := binary.LittleEndian
	le.PutUint32(out[0:], 40)
	le.PutUint32(out[4:], uint32(int32(w)))
	le.PutUint32(out[8:], uint32(int32(h)))
	le.PutUint16(out[12:], 1)
	le.PutUint16(out[14:], 32)
	le.PutUint32(out[20:], uint32(w*h*4))
	px := out[40:]
	for y := 0; y < h; y++ {
		row := px[(h-1-y)*w*4:]
		for x := 0; x < w; x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = byte(bl>>8), byte(g>>8), byte(r>>8), byte(a>>8)
		}
	}
	return out
}

// PicturesDir is the user's Pictures folder, wherever they moved it (not created).
func PicturesDir() string {
	p, err := windows.KnownFolderPath(windows.FOLDERID_Pictures, 0)
	if err != nil || p == "" {
		p = filepath.Join(os.Getenv("USERPROFILE"), "Pictures")
	}
	return p
}
