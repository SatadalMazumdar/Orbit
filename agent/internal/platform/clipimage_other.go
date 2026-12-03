// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin && !linux

package platform

import "path/filepath"

// SetClipboardImage is Windows and macOS only.
func SetClipboardImage(pngData []byte) error { return ErrUnsupported }

// SetClipboardImagePrivate is Windows and macOS only.
func SetClipboardImagePrivate(pngData []byte) error { return ErrUnsupported }

// PicturesDir is ~/Pictures (not created).
func PicturesDir() string { return filepath.Join(home(), "Pictures") }
