// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// ClipboardFiles is Windows only for now (PROTOCOL 20.7).
func ClipboardFiles() ([]string, error) { return nil, ErrUnsupported }

// SetClipboardFiles is Windows only for now.
func SetClipboardFiles(paths []string) error { return ErrUnsupported }
