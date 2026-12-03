// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

// How long the user hasn't touched this computer: GNOME's Mutter idle monitor, then the freedesktop ScreenSaver
// (KDE and others), then xprintidle on X11, then logind's session IdleHint. 0 (present) when nothing knows.

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

var idleSrc struct {
	sync.Mutex
	src string // the source that answered last ("" = try them all)
}

// UserIdle is the time since the last keyboard or mouse input.
func UserIdle() time.Duration {
	idleSrc.Lock()
	defer idleSrc.Unlock()
	order := []string{"mutter", "screensaver", "xprintidle", "logind"}
	if idleSrc.src != "" {
		order = append([]string{idleSrc.src}, order...)
	}
	for _, s := range order {
		if d, ok := idleFrom(s); ok {
			idleSrc.src = s
			return d
		}
	}
	idleSrc.src = ""
	return 0
}

func idleFrom(src string) (time.Duration, bool) {
	switch src {
	case "mutter":
		conn, err := sessionBus()
		if err != nil {
			return 0, false
		}
		var ms uint64
		if dbusCall(conn, "org.gnome.Mutter.IdleMonitor", "/org/gnome/Mutter/IdleMonitor/Core",
			"org.gnome.Mutter.IdleMonitor.GetIdletime", []any{&ms}) != nil {
			return 0, false
		}
		return time.Duration(ms) * time.Millisecond, true
	case "screensaver":
		conn, err := sessionBus()
		if err != nil || !dbusHasOwner(conn, "org.freedesktop.ScreenSaver") {
			return 0, false
		}
		var sec uint32
		if dbusCall(conn, "org.freedesktop.ScreenSaver", "/org/freedesktop/ScreenSaver",
			"org.freedesktop.ScreenSaver.GetSessionIdleTime", []any{&sec}) != nil {
			return 0, false
		}
		return time.Duration(sec) * time.Second, true
	case "xprintidle":
		if sessionKind() != SessionX11 || !have("xprintidle") {
			return 0, false
		}
		out, err := tool(2*time.Second, "xprintidle")
		if err != nil {
			return 0, false
		}
		ms, err := strconv.ParseUint(strings.TrimSpace(out), 10, 64)
		if err != nil {
			return 0, false
		}
		return time.Duration(ms) * time.Millisecond, true
	case "logind":
		v, err := sessionProp("IdleHint")
		if err != nil {
			return 0, false
		}
		if !vBool(v) {
			return 0, true
		}
		since, err := sessionProp("IdleSinceHint") // µs since the epoch
		if err != nil {
			return 0, false
		}
		us := vInt64(since)
		if us <= 0 {
			return 0, false
		}
		return max(time.Since(time.UnixMicro(us)), 0), true
	}
	return 0, false
}
