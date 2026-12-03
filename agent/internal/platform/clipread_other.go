// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin && !linux

package platform

// ClipboardImage reads the clipboard's image on Windows, macOS and Linux only.
func ClipboardImage() ([]byte, error) { return nil, ErrUnsupported }
