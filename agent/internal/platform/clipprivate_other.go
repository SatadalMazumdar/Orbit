// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin && !linux

package platform

// SetClipboardPrivate is Windows and macOS only (clipprivate_windows.go).
func SetClipboardPrivate(text string) error { return ErrUnsupported }
