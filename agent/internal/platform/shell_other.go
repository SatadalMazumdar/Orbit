// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin

package platform

func SetProcessAppID()                                        {}
func FixShortcuts(exe string) int                             { return 0 }
func SetJumpList(tasks, devices []JumpItem) ([]string, error) { return nil, ErrUnsupported }
func ClearJumpList() error                                    { return nil }
func SetTaskbarBadge(unread int)                              {}
func SetTaskbarMedia(m TaskbarMedia)                          {}
func TaskbarShown() bool                                      { return false }
func SetHotkey(on bool, onPress func()) (string, error)       { return "", ErrUnsupported }
func OpenShellSettings(page string) error                     { return ErrUnsupported }
