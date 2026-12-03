// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

// First-run setup's firewall row on Linux (docs/ONBOARDING.md 2, docs/LINUX.md). Ubuntu's firewall is ufw, off by
// default. Its rules are root-only, so Orbit reads just whether it is on (/etc/ufw/ufw.conf). Tailscale's own
// netfilter rules (the ts-input chain, ahead of ufw's) accept tailnet traffic on tailscale0 in its default mode; the
// .deb's postinst also adds the ufw rule below when ufw is active. The fix runs that rule through pkexec (the
// desktop's admin password prompt).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// FirewallFix: "Allow Orbit" runs `pkexec ufw allow in on tailscale0 to any port <port> proto tcp`.
const FirewallFix = "firewall.allow"

func ufwAllowedMark() string { return filepath.Join(DataDir(), "ufw-allowed") }

// FirewallState: ok without ufw or with ufw off; with ufw on, ok once Orbit added its rule (from the setup fix),
// else unknown (the rules can't be read without root).
func FirewallState(port int) (state, detail string) {
	if !isFile("/usr/sbin/ufw") && !have("ufw") {
		return "ok", "No ufw firewall here"
	}
	conf, err := os.ReadFile("/etc/ufw/ufw.conf")
	if err != nil {
		return "unknown", "Couldn't read whether ufw is on"
	}
	if !ufwEnabled(string(conf)) {
		return "ok", "The ufw firewall is off"
	}
	if mark, err := os.ReadFile(ufwAllowedMark()); err == nil && strings.TrimSpace(string(mark)) == strconv.Itoa(port) {
		return "ok", "ufw is on and lets your Tailscale devices reach port " + strconv.Itoa(port)
	}
	return "unknown", fmt.Sprintf("ufw is on. Tailscale usually lets tailnet traffic in by itself; if devices can't "+
		"connect, allow port %d on tailscale0 (needs an admin password)", port)
}

// FixFirewall adds the ufw rule through pkexec (polkit asks for an admin password).
func FixFirewall(port int) error {
	if !have("pkexec") {
		return errors.New("pkexec isn't installed: run sudo ufw " + strings.Join(UFWAllowArgs(port), " "))
	}
	ufw := "/usr/sbin/ufw"
	if !isFile(ufw) {
		return errors.New("ufw isn't installed")
	}
	if _, err := tool(2*time.Minute, "pkexec", append([]string{ufw}, UFWAllowArgs(port)...)...); err != nil {
		return fmt.Errorf("ufw: %w", err)
	}
	return os.WriteFile(ufwAllowedMark(), []byte(strconv.Itoa(port)), 0o600)
}

// OpenTailscaleApp: Tailscale on Linux is a system service (tailscaled), not an app Orbit can start.
func OpenTailscaleApp(cli string) error {
	return errors.New("Tailscale runs as a system service on Linux: start it with `sudo systemctl enable --now tailscaled` and sign in with `sudo tailscale up`")
}
