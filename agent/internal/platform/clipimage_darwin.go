// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"path/filepath"

	"orbit/internal/cocoa"
)

// SetClipboardImage replaces the clipboard with a PNG image (PROTOCOL 29.3, a phone's screenshot).
func SetClipboardImage(pngData []byte) error { return setClipboardImage(pngData, false) }

// SetClipboardImagePrivate is SetClipboardImage with the nspasteboard.org concealed and transient markers
// (PROTOCOL 31.4, a received screenshot's Copy), so clipboard managers and Orbit's own watchers skip it.
func SetClipboardImagePrivate(pngData []byte) error { return setClipboardImage(pngData, true) }

func setClipboardImage(pngData []byte, private bool) (err error) {
	if _, err := decodeClipPNG(pngData); err != nil { // the same size limit as on Windows
		return err
	}
	cocoa.Pool(func() {
		pb, _ := pasteboard()
		if pb == 0 {
			err = errNoPasteboard
			return
		}
		typ := cocoa.StringConst("AppKit", "NSPasteboardTypePNG")
		if typ == 0 {
			typ = cocoa.String("public.png")
		}
		cocoa.Send(pb, "clearContents")
		if private {
			types := []cocoa.ID{typ}
			for _, t := range sensitiveTypes {
				types = append(types, cocoa.String(t))
			}
			cocoa.Send(pb, "declareTypes:owner:", cocoa.Array(types...), cocoa.ID(0))
			for _, t := range types[1:] {
				cocoa.Send(pb, "setString:forType:", cocoa.String(""), t)
			}
		}
		if !cocoa.Get[bool](pb, "setData:forType:", cocoa.Data(pngData), typ) {
			err = errors.New("clipboard: the pasteboard refused the image")
		}
	})
	return err
}

// PicturesDir is ~/Pictures (not created).
func PicturesDir() string { return filepath.Join(home(), "Pictures") }
