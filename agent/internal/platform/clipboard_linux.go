// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

// The clipboard on Linux through the desktop's own tools: wl-clipboard (wl-copy / wl-paste) on Wayland, xclip or
// xsel on X11. GNOME's Wayland compositor has no data-control protocol, so wl-paste there needs a focused surface
// and can't watch; GNOME bridges the Wayland and XWayland clipboards, so Orbit uses xclip/xsel through XWayland
// there (clipOrder). Watching is wl-paste --watch where the compositor supports it, else a 1 s poll.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

const clipMax = 16 << 20 // largest clip Orbit reads

var errNoClipTool = errors.New("clipboard: install wl-clipboard (Wayland) or xclip (X11)")

// clipBackend is the tool Orbit uses ("wl", "xclip", "xsel" or "" = none).
func clipBackend() string {
	order := clipOrder(sessionKind(), desktop(), os.Getenv("WAYLAND_DISPLAY") != "", os.Getenv("DISPLAY") != "")
	for _, b := range order {
		if have(clipBinary(b)) {
			return b
		}
	}
	return ""
}

func clipBinary(b string) string {
	if b == "wl" {
		return "wl-paste"
	}
	return b
}

// clipGet reads the clipboard as mime ("" = text) with backend b. An empty clipboard is "", nil.
func clipGet(b, mime string) ([]byte, error) {
	var name string
	var args []string
	switch b {
	case "wl":
		name, args = "wl-paste", []string{"--no-newline"}
		if mime != "" {
			args = append(args, "--type", mime)
		} else {
			args = append(args, "--type", "text")
		}
	case "xclip":
		name, args = "xclip", []string{"-selection", "clipboard", "-o"}
		if mime != "" {
			args = append(args, "-t", mime)
		}
	case "xsel":
		if mime != "" {
			return nil, ErrUnsupported
		}
		name, args = "xsel", []string{"--clipboard", "--output"}
	default:
		return nil, errNoClipTool
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if len(out) > clipMax {
		return nil, errors.New("clipboard: too large")
	}
	if err != nil {
		msg := strings.ToLower(stderr.String())
		if emptyClipMessage(msg) {
			return nil, nil
		}
		return nil, errors.New("clipboard: " + name + ": " + firstLine(strings.TrimSpace(stderr.String())+" "+err.Error()))
	}
	return out, nil
}

// emptyClipMessage recognises the tools' "nothing on the clipboard" errors.
func emptyClipMessage(msg string) bool {
	for _, s := range []string{"nothing is copied", "no selection", "no suitable type", "target string not available",
		"cannot convert", "not available"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// clipSet puts data on the clipboard as mime ("" = UTF-8 text). The tools fork a process that serves the clip
// until another app takes the clipboard: their output isn't captured, or Orbit would wait for that process.
func clipSet(b, mime string, data []byte) error {
	var name string
	var args []string
	switch b {
	case "wl":
		name, args = "wl-copy", []string{"--type", "text/plain;charset=utf-8"}
		if mime != "" {
			args = []string{"--type", mime}
		}
		if len(data) == 0 {
			args = []string{"--clear"}
		}
	case "xclip":
		name, args = "xclip", []string{"-selection", "clipboard", "-i"}
		if mime != "" {
			args = append(args, "-t", mime)
		} else {
			args = append(args, "-t", "UTF8_STRING")
		}
	case "xsel":
		if mime != "" {
			return ErrUnsupported
		}
		name, args = "xsel", []string{"--clipboard", "--input"}
	default:
		return errNoClipTool
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(string(data))
	if err := cmd.Run(); err != nil {
		return errors.New("clipboard: " + name + ": " + err.Error())
	}
	return nil
}

// clipTypes lists the clip's MIME types / X targets (nil when the tool can't list them).
func clipTypes(b string) []string {
	var out []byte
	var err error
	switch b {
	case "wl":
		var s string
		s, err = tool(3*time.Second, "wl-paste", "--list-types")
		out = []byte(s)
	case "xclip":
		out, err = clipGet(b, "TARGETS")
	default:
		return nil
	}
	if err != nil {
		return nil
	}
	var types []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			types = append(types, l)
		}
	}
	return types
}

// ClipboardText reads the clipboard text.
func ClipboardText() (string, error) {
	b := clipBackend()
	if b == "" {
		return "", errNoClipTool
	}
	out, err := clipGet(b, "")
	return strings.ToValidUTF8(string(out), ""), err
}

// SetClipboardText puts text on the clipboard ("" empties it).
func SetClipboardText(text string) error {
	if testing.Testing() {
		return ErrUnsupported // tests never touch the desktop's clipboard
	}
	b := clipBackend()
	if b == "" {
		return errNoClipTool
	}
	return clipSet(b, "", []byte(text))
}

// passwordHint is the MIME type KeePassXC, KDE's Klipper and other password managers use to mark a secret clip.
const passwordHint = "x-kde-passwordManagerHint"

// ClipboardSnapshot reads the clipboard text for automatic sync. sensitive: a password manager marked the clip
// (x-kde-passwordManagerHint = secret); the text is then not read at all.
func ClipboardSnapshot() (text string, sensitive bool, err error) {
	b := clipBackend()
	if b == "" {
		return "", false, errNoClipTool
	}
	if contains(clipTypes(b), passwordHint) {
		if v, err := clipGet(b, passwordHint); err == nil && strings.TrimSpace(string(v)) == "secret" {
			return "", true, nil
		}
	}
	out, err := clipGet(b, "")
	return strings.ToValidUTF8(string(out), ""), false, err
}

// WatchClipboard calls onChange (on its own goroutine) whenever the clipboard changes, until stop.
func WatchClipboard(onChange func()) (stop func(), err error) {
	b := clipBackend()
	if b == "" {
		return nil, errNoClipTool
	}
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	stop = func() { once.Do(cancel) }
	if b == "wl" && wlWatch(ctx, onChange) {
		return stop, nil
	}
	go pollClipboard(ctx, b, onChange)
	return stop, nil
}

// wlWatch runs `wl-paste --watch echo` (one line per change) and reports whether the compositor supports it (the
// process is still running after a second).
func wlWatch(ctx context.Context, onChange func()) bool {
	cmd := exec.CommandContext(ctx, "wl-paste", "--watch", "echo")
	cmd.WaitDelay = time.Second
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return false
	}
	exited := make(chan struct{})
	go func() {
		first := true
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if first { // --watch runs once for the clip already there
				first = false
				continue
			}
			go onChange()
		}
		cmd.Wait()
		close(exited)
	}()
	select {
	case <-exited:
		log.Printf("clipboard: wl-paste --watch isn't supported here; polling")
		return false
	case <-time.After(time.Second):
		return true
	}
}

// pollClipboard compares the clip's types and text once a second.
func pollClipboard(ctx context.Context, b string, onChange func()) {
	var last [32]byte
	first := true
	var st imageStamp
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		h := sha256.New()
		types := clipTypes(b)
		for _, ty := range types {
			h.Write([]byte(ty + "\n"))
		}
		text, err := clipGet(b, "")
		if err == nil {
			h.Write(text)
		}
		if len(text) == 0 && contains(types, "image/png") { // one image copied after another (PROTOCOL 41)
			h.Write(st.next(b, types))
		} else {
			st = imageStamp{}
		}
		var sum [32]byte
		copy(sum[:], h.Sum(nil))
		if !first && sum != last {
			go onChange()
		}
		first, last = false, sum
	}
}

// imageRecheck: ticks between re-reading an image whose clip offers the same types (no cheap TIMESTAMP).
const imageRecheck = 5

// imageStamp remembers the last image stamp of the poll: with no X TIMESTAMP (wl-paste, or an owner without it)
// the image itself is read again only when the offered types change or every imageRecheck ticks, not every second.
type imageStamp struct {
	stamp []byte
	types string
	ticks int
}

func (st *imageStamp) next(b string, types []string) []byte {
	key := strings.Join(types, "\n")
	cheap := b == "xclip" && contains(types, "TIMESTAMP")
	st.ticks++
	if cheap || st.stamp == nil || key != st.types || st.ticks >= imageRecheck {
		st.stamp, st.types, st.ticks = clipStamp(b, types), key, 0
	}
	return st.stamp
}

// clipStamp tells two image clips apart for the poll: the X selection's TIMESTAMP when the owner offers it (cheap),
// else the image itself.
func clipStamp(b string, types []string) []byte {
	if b == "xclip" && contains(types, "TIMESTAMP") {
		if ts, err := clipGet(b, "TIMESTAMP"); err == nil && len(ts) > 0 {
			return ts
		}
	}
	img, _ := clipGet(b, "image/png") // at most clipMax
	sum := sha256.Sum256(img)
	return sum[:]
}

// SetClipboardImage puts a PNG on the clipboard.
func SetClipboardImage(pngData []byte) error {
	b := clipBackend()
	if b == "" {
		return errNoClipTool
	}
	if b == "xsel" {
		return errors.New("clipboard: images need xclip or wl-clipboard")
	}
	return clipSet(b, "image/png", pngData)
}

// ClipboardImage returns the clipboard's image/png (Firefox's and Chromium's "Copy image", GNOME / KDE screenshots);
// nil when it holds none or a password manager marked the clip. xsel can't read images.
func ClipboardImage() ([]byte, error) {
	b := clipBackend()
	if b == "" {
		return nil, errNoClipTool
	}
	types := clipTypes(b)
	if !contains(types, "image/png") {
		return nil, nil
	}
	if contains(types, passwordHint) {
		if v, err := clipGet(b, passwordHint); err == nil && strings.TrimSpace(string(v)) == "secret" {
			return nil, nil
		}
	}
	out, err := clipGet(b, "image/png")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	if _, err := decodeClipPNG(out); err != nil {
		return nil, err
	}
	return out, nil
}

// SetClipboardImagePrivate: no clipboard history to keep it out of on most Linux desktops; the same as
// SetClipboardImage.
func SetClipboardImagePrivate(pngData []byte) error { return SetClipboardImage(pngData) }

// SetClipboardPrivate sets text for a one-time code: plain text on Linux (the tools can't add the password
// manager hint next to it; GNOME keeps no clipboard history).
func SetClipboardPrivate(text string) error { return SetClipboardText(text) }

// PicturesDir is the XDG Pictures folder (not created).
func PicturesDir() string { return userDir("XDG_PICTURES_DIR", "Pictures") }
