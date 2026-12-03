// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin

package platform

import (
	"errors"
	"strings"

	"orbit/internal/cocoa"
)

// SetClipboardPrivate sets text like SetClipboardText but with the nspasteboard.org concealed and transient
// markers (sensitiveTypes), so clipboard managers and Orbit's own sync and history skip it (PROTOCOL 27.2).
// "" just empties the clipboard.
func SetClipboardPrivate(text string) (err error) {
	cocoa.Pool(func() {
		pb, typ := pasteboard()
		if pb == 0 {
			err = errNoPasteboard
			return
		}
		cocoa.Send(pb, "clearContents")
		if text == "" {
			return
		}
		types := []cocoa.ID{typ}
		for _, t := range sensitiveTypes {
			types = append(types, cocoa.String(t))
		}
		cocoa.Send(pb, "declareTypes:owner:", cocoa.Array(types...), cocoa.ID(0))
		for _, t := range types[1:] {
			cocoa.Send(pb, "setString:forType:", cocoa.String(""), t)
		}
		if !cocoa.Get[bool](pb, "setString:forType:", cocoa.String(strings.ReplaceAll(text, "\x00", "")), typ) {
			err = errors.New("clipboard: the pasteboard refused the text")
		}
	})
	return err
}
