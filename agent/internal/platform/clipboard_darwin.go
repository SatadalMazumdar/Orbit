// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"orbit/internal/cocoa"
)

// Clipboard through NSPasteboard's general pasteboard (plain text only), from any thread inside an autorelease pool.

var errNoPasteboard = errors.New("clipboard: NSPasteboard is not available")

// pasteboard is [NSPasteboard generalPasteboard] and the plain text type (call inside cocoa.Pool).
func pasteboard() (pb, textType cocoa.ID) {
	cocoa.Load("AppKit")
	cls := cocoa.Class("NSPasteboard")
	if cls == 0 {
		return 0, 0
	}
	textType = cocoa.StringConst("AppKit", "NSPasteboardTypeString")
	if textType == 0 {
		textType = cocoa.String("public.utf8-plain-text")
	}
	return cocoa.Send(cls, "generalPasteboard"), textType
}

// ClipboardText returns the clipboard's text ("" when it holds no text).
func ClipboardText() (text string, err error) {
	cocoa.Pool(func() {
		pb, typ := pasteboard()
		if pb == 0 {
			err = errNoPasteboard
			return
		}
		text = cocoa.GoString(cocoa.Send(pb, "stringForType:", typ))
	})
	return text, err
}

// SetClipboardText replaces the clipboard with text.
func SetClipboardText(text string) (err error) {
	cocoa.Pool(func() {
		pb, typ := pasteboard()
		if pb == 0 {
			err = errNoPasteboard
			return
		}
		cocoa.Send(pb, "clearContents")
		if !cocoa.Get[bool](pb, "setString:forType:", cocoa.String(strings.ReplaceAll(text, "\x00", "")), typ) {
			err = errors.New("clipboard: the pasteboard refused the text")
		}
	})
	return err
}

// changeCount is the pasteboard's change counter (-1 when there is no pasteboard).
func changeCount() (n int) {
	n = -1
	cocoa.Pool(func() {
		if pb, _ := pasteboard(); pb != 0 {
			n = cocoa.Get[int](pb, "changeCount")
		}
	})
	return n
}

// clipPoll: macOS has no clipboard change notification; reading the change counter is a cheap in-process call.
const clipPoll = 500 * time.Millisecond

// WatchClipboard calls onChange (on a new goroutine) after every clipboard change, until stop is called. It polls
// the pasteboard's changeCount (no clipboard content is read).
func WatchClipboard(onChange func()) (stop func(), err error) {
	last := changeCount()
	if last < 0 {
		return nil, errNoPasteboard
	}
	quit := make(chan struct{})
	go func() {
		t := time.NewTicker(clipPoll)
		defer t.Stop()
		for {
			select {
			case <-quit:
				return
			case <-t.C:
			}
			if n := changeCount(); n >= 0 && n != last {
				last = n
				go onChange()
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(quit) }) }, nil
}

// sensitiveTypes are the nspasteboard.org markers password managers (1Password, Bitwarden, KeePassXC, …) put on
// secrets: concealed (a password) and transient (not meant to be kept or synced).
var sensitiveTypes = []string{"org.nspasteboard.ConcealedType", "org.nspasteboard.TransientType"}

// ClipboardSnapshot reads the clipboard text for automatic sync. sensitive: the clip carries a password-manager
// marker (sensitiveTypes); the text is then not read at all. The change counter is compared before and after, so
// the markers and the text belong to the same clip.
func ClipboardSnapshot() (text string, sensitive bool, err error) {
	for range 3 {
		retry := false
		cocoa.Pool(func() {
			pb, typ := pasteboard()
			if pb == 0 {
				err = errNoPasteboard
				return
			}
			before := cocoa.Get[int](pb, "changeCount")
			text, sensitive = "", false
			for _, t := range cocoa.Items(cocoa.Send(pb, "types")) {
				if slices.Contains(sensitiveTypes, cocoa.GoString(t)) {
					sensitive = true
					return
				}
			}
			text = cocoa.GoString(cocoa.Send(pb, "stringForType:", typ))
			retry = cocoa.Get[int](pb, "changeCount") != before
		})
		if !retry {
			return text, sensitive, err
		}
	}
	return "", false, errors.New("clipboard: changing too fast")
}
