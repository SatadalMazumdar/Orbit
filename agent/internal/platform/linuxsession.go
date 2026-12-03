// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// Linux desktop session detection, pure so every build tests it. Orbit picks its tools by the kind of session it
// runs in: Wayland (wl-clipboard, xdg-desktop-portal ScreenCast/RemoteDesktop) or X11 (xclip/xsel, x11grab, XTEST).

import "strings"

// Session kinds.
const (
	SessionWayland = "wayland"
	SessionX11     = "x11"
	SessionNone    = "" // no graphical session (a server, SSH, a system service)
)

// sessionKindFrom decides the session kind from the environment (getenv): XDG_SESSION_TYPE when it names one,
// else WAYLAND_DISPLAY, else DISPLAY. A Wayland session with XWayland has both displays; Wayland wins.
func sessionKindFrom(getenv func(string) string) string {
	switch strings.ToLower(strings.TrimSpace(getenv("XDG_SESSION_TYPE"))) {
	case "wayland":
		return SessionWayland
	case "x11":
		return SessionX11
	}
	if getenv("WAYLAND_DISPLAY") != "" {
		return SessionWayland
	}
	if getenv("DISPLAY") != "" {
		return SessionX11
	}
	return SessionNone
}

// desktopFrom names the desktop environment from XDG_CURRENT_DESKTOP ("ubuntu:GNOME" → "gnome", "KDE" → "kde"),
// "" when unknown.
func desktopFrom(getenv func(string) string) string {
	d := strings.ToLower(getenv("XDG_CURRENT_DESKTOP"))
	switch {
	case strings.Contains(d, "gnome") || strings.Contains(d, "unity"):
		return "gnome"
	case strings.Contains(d, "kde"):
		return "kde"
	case strings.Contains(d, "xfce"):
		return "xfce"
	case strings.Contains(d, "cinnamon") || strings.Contains(d, "x-cinnamon"):
		return "cinnamon"
	case strings.Contains(d, "mate"):
		return "mate"
	}
	return ""
}

// clipOrder lists the clipboard tools to try, best first ("wl" = wl-clipboard, "xclip", "xsel"). On GNOME's Wayland
// session the X tools come first: Mutter has no data-control protocol (wl-paste would need a focused surface and
// can't watch) but bridges the clipboard to XWayland.
func clipOrder(kind, desktop string, wayland, x11 bool) []string {
	var out []string
	if kind == SessionWayland && wayland && !(desktop == "gnome" && x11) {
		out = append(out, "wl")
	}
	if x11 {
		out = append(out, "xclip", "xsel")
	}
	if wayland && (len(out) == 0 || out[0] != "wl") {
		out = append(out, "wl")
	}
	return out
}
