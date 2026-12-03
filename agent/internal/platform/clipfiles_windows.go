// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Files and images on the clipboard for screen sessions (PROTOCOL 20.7): copy on one PC, paste on the other.

const (
	cfHDROP       = 15
	dropFilesSize = 20 // DROPFILES: pFiles, pt.x, pt.y, fNC, fWide
	maxDropList   = 4 << 20
)

// ClipboardFiles returns the files and folders on the clipboard (Explorer's Copy / Cut); nil when it holds none.
// Private clips are never read.
func ClipboardFiles() ([]string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !formatAvailable(cfHDROP) {
		return nil, nil
	}
	if err := openClipboard(); err != nil {
		return nil, err
	}
	defer procCloseClipboard.Call()
	if clipPrivate() {
		return nil, nil
	}
	return parseDropFiles(clipBytes(cfHDROP, maxDropList))
}

// parseDropFiles reads a DROPFILES block: the header, then NUL-separated paths ending in an empty one.
func parseDropFiles(b []byte) ([]string, error) {
	if len(b) < dropFilesSize {
		return nil, errors.New("clipboard: bad file list")
	}
	off := int(binary.LittleEndian.Uint32(b[0:]))
	wide := binary.LittleEndian.Uint32(b[16:]) != 0
	if off < dropFilesSize || off > len(b) {
		return nil, errors.New("clipboard: bad file list")
	}
	var out []string
	if !wide { // ANSI lists are rare (old apps); bytes up to the NULs
		for _, p := range bytes.Split(b[off:], []byte{0}) {
			if len(p) == 0 {
				break
			}
			out = append(out, string(p))
		}
		return out, nil
	}
	u := unsafe.Slice((*uint16)(unsafe.Pointer(unsafe.SliceData(b[off:]))), (len(b)-off)/2)
	for start := 0; start < len(u); {
		end := start
		for end < len(u) && u[end] != 0 {
			end++
		}
		if end == start {
			break
		}
		out = append(out, windows.UTF16ToString(u[start:end]))
		start = end + 1
	}
	return out, nil
}

// SetClipboardFiles replaces the clipboard with paths as an Explorer Copy (CF_HDROP + Preferred DropEffect copy),
// so Ctrl+V in Explorer, the desktop, mail and chat apps pastes the files.
func SetClipboardFiles(paths []string) error {
	if len(paths) == 0 {
		return errors.New("no files")
	}
	var list []uint16
	for _, p := range paths {
		u, err := windows.UTF16FromString(p)
		if err != nil {
			return err
		}
		list = append(list, u...) // with its NUL
	}
	list = append(list, 0)
	data := make([]byte, dropFilesSize+len(list)*2)
	binary.LittleEndian.PutUint32(data[0:], dropFilesSize)
	binary.LittleEndian.PutUint32(data[16:], 1) // fWide
	for i, c := range list {
		binary.LittleEndian.PutUint16(data[dropFilesSize+i*2:], c)
	}
	effect, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(wstr("Preferred DropEffect"))))
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()
	if r, _, e := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard: %w", e)
	}
	if err := setClipData(cfHDROP, data); err != nil {
		return err
	}
	if effect != 0 {
		setClipData(effect, []byte{1, 0, 0, 0}) // DROPEFFECT_COPY; optional
	}
	return nil
}

// ClipboardImage returns the clipboard's image as PNG (any app's copy, not only screenshot tools); nil when it
// holds none. Private clips are never read. The clipboard is open only while the bytes are copied out: decoding a
// bitmap and encoding the PNG happen after CloseClipboard, so other apps are never kept waiting.
func ClipboardImage() ([]byte, error) {
	pngData, dib, err := clipImageBytes()
	if err != nil {
		return nil, err
	}
	if len(pngData) > 8 {
		if c, err := png.DecodeConfig(bytes.NewReader(pngData)); err == nil && c.Width > 0 && c.Height > 0 &&
			c.Width*c.Height <= MaxClipboardPixels {
			return pngData, nil
		}
	}
	if dib == nil { // an unreadable "PNG" with no bitmap fallback copied: no image
		return nil, nil
	}
	im, err := DecodeDIB(dib)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, im); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// clipImageBytes copies the clipboard's "PNG" and CF_DIBV5 / CF_DIB data out (nil, nil for a private clip or none).
func clipImageBytes() (pngData, dib []byte, err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pngFormat, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(wstr("PNG"))))
	if !formatAvailable(pngFormat) && !formatAvailable(cfDIBV5) && !formatAvailable(cfDIB) {
		return nil, nil, nil
	}
	if err := openClipboard(); err != nil {
		return nil, nil, err
	}
	defer procCloseClipboard.Call()
	if clipPrivate() {
		return nil, nil, nil
	}
	if formatAvailable(pngFormat) {
		pngData = clipBytes(pngFormat, 40<<20)
	}
	for _, cf := range []uintptr{cfDIBV5, cfDIB} {
		if len(pngData) <= 8 && formatAvailable(cf) { // the bitmap only without a PNG (it can be 100+ MB)
			if dib = clipBytes(cf, 4*MaxClipboardPixels+1024); dib != nil {
				break
			}
		}
	}
	return pngData, dib, nil
}

// clipPrivate: the open clipboard carries a password manager's "don't read me" markers.
func clipPrivate() bool {
	f := clipFormats()
	return formatAvailable(f.exclude) || formatAvailable(f.ignore) || dwordIsZero(f.history) || dwordIsZero(f.cloud)
}
