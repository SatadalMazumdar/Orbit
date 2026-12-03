// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package server

import (
	"fmt"
	"os"
	"syscall"
)

// fileIdentity names the file behind f (device and inode), so a file sent by reference that was replaced by another
// one with the same size and time is noticed (PROTOCOL 43.2). "" when unknown.
func fileIdentity(f *os.File) string {
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", sys.Dev, sys.Ino)
	}
	return ""
}
