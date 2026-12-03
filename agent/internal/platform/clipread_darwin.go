// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"slices"

	"orbit/internal/cocoa"
)

// clipImageRead caps the pasteboard data ClipboardImage takes (the PNG the clipboard sync sends is smaller: PROTOCOL 41).
const clipImageRead = 64 << 20

// ClipboardImage returns the clipboard's image as PNG (public.png as it is, else public.tiff converted through
// NSBitmapImageRep); nil when it holds none. Clips carrying a password manager's markers are never read.
func ClipboardImage() (out []byte, err error) {
	cocoa.Pool(func() {
		pb, _ := pasteboard()
		if pb == 0 {
			err = errNoPasteboard
			return
		}
		var png, tiff bool
		for _, t := range cocoa.Items(cocoa.Send(pb, "types")) {
			switch s := cocoa.GoString(t); {
			case slices.Contains(sensitiveTypes, s):
				return
			case s == "public.png":
				png = true
			case s == "public.tiff":
				tiff = true
			}
		}
		switch {
		case png:
			d := cocoa.Send(pb, "dataForType:", cocoa.String("public.png"))
			if d == 0 || cocoa.Get[int](d, "length") > clipImageRead {
				return
			}
			out = cocoa.Bytes(d)
		case tiff:
			d := cocoa.Send(pb, "dataForType:", cocoa.String("public.tiff"))
			if d == 0 || cocoa.Get[int](d, "length") > clipImageRead {
				return
			}
			rep := cocoa.Send(cocoa.Class("NSBitmapImageRep"), "imageRepWithData:", d)
			if rep == 0 {
				err = errors.New("clipboard: unreadable TIFF")
				return
			}
			const fileTypePNG = 4 // NSBitmapImageFileTypePNG
			p := cocoa.Send(rep, "representationUsingType:properties:", uint64(fileTypePNG), cocoa.Send(cocoa.Class("NSDictionary"), "dictionary"))
			if p != 0 && cocoa.Get[int](p, "length") <= clipImageRead {
				out = cocoa.Bytes(p)
			}
		}
	})
	if len(out) > 0 {
		if _, derr := decodeClipPNG(out); derr != nil {
			return nil, derr
		}
	}
	return out, err
}
