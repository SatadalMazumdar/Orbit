// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"context"
	"os"
	"os/exec"
	"time"
)

// FirewallFix opens System Settings → Network → Firewall: a third-party app can't change the firewall.
const FirewallFix = "firewall.open"

const socketfilterfw = "/usr/libexec/ApplicationFirewall/socketfilterfw"

// FirewallState: ok while the application firewall is off, or on without blocking Orbit (port is unused: the
// macOS firewall filters per application).
func FirewallState(port int) (state, detail string) {
	ask := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, _ := HiddenCommandContext(ctx, socketfilterfw, args...).CombinedOutput()
		return string(out)
	}
	global := ask("--getglobalstate")
	if global == "" {
		return "unknown", "Couldn't read the macOS firewall state"
	}
	exe, _ := os.Executable()
	return macFirewall(global, ask("--getblockall"), ask("--getappblocked", exe))
}

// FixFirewall opens the Firewall settings.
func FixFirewall(port int) error {
	return OpenBrowser("x-apple.systempreferences:com.apple.Network-Settings.extension?Firewall")
}

// OpenTailscaleApp starts the Tailscale app (`open -a Tailscale`).
func OpenTailscaleApp(cli string) error {
	return exec.Command("/usr/bin/open", "-a", "Tailscale").Run()
}
