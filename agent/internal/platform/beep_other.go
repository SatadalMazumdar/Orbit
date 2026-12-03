// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin && !linux

package platform

func StartAlertBeep() {}
func StopAlertBeep()  {}
