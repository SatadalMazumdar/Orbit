// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package server

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// fileIdentity names the file behind f (volume serial number and file index), so a file sent by reference that was
// replaced by another one with the same size and time is noticed (PROTOCOL 43.2). "" when unknown.
func fileIdentity(f *os.File) string {
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &fi); err != nil {
		return ""
	}
	return fmt.Sprintf("%x:%x:%x", fi.VolumeSerialNumber, fi.FileIndexHigh, fi.FileIndexLow)
}
