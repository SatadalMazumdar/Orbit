// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// "Send to" entries are Windows only (sendto_windows.go); macOS has no such folder and Orbit adds no Services
// entry (PROTOCOL 27.3).
func SendToDir() (string, error)                               { return "", ErrUnsupported }
func ReadLinkArgs(lnk string) (target, args string, err error) { return "", "", ErrUnsupported }
func WriteSendToLink(lnk, exe, args, desc string) error        { return ErrUnsupported }
func RemoveSendToLinks() int                                   { return 0 }
