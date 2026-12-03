// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

func DNDState() (on, ok bool) { return false, false }
func DNDSettable() bool       { return false }
func SetDND(on bool) error    { return ErrUnsupported }
