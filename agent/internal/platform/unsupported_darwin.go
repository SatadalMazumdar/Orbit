// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// Windows features with no macOS counterpart: taskbar thumbnail buttons, Start menu shortcuts and the per-process
// AppUserModelID; listeners are exclusive by default on macOS.

import "syscall"

func SetProcessAppID()                                                        {}
func FixShortcuts(exe string) int                                             { return 0 }
func SetTaskbarMedia(m TaskbarMedia)                                          {}
func TaskbarShown() bool                                                      { return false }
func OpenShellSettings(page string) error                                     { return ErrUnsupported }
func ExclusiveListenControl(network, address string, c syscall.RawConn) error { return nil }
