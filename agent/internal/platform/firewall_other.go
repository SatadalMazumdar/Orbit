// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin && !linux

package platform

// FirewallFix is the setup fix for the firewall row ("" = none here).
const FirewallFix = ""

// FirewallState is unknown here (development builds).
func FirewallState(port int) (state, detail string) {
	return "unknown", "Not checked on this system"
}

// FixFirewall is unsupported here.
func FixFirewall(port int) error { return ErrUnsupported }

// OpenTailscaleApp is unsupported here (the daemon is started with the system).
func OpenTailscaleApp(cli string) error { return ErrUnsupported }
