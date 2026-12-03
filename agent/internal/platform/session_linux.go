// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

import (
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// sessionEnvKeys are the graphical session's variables Orbit needs: started by the systemd user manager before the
// desktop exported them (or by an older session that never does), Orbit asks the manager for them once.
var sessionEnvKeys = []string{"DISPLAY", "WAYLAND_DISPLAY", "XDG_SESSION_TYPE", "XDG_CURRENT_DESKTOP",
	"XDG_SESSION_DESKTOP", "DBUS_SESSION_BUS_ADDRESS", "XAUTHORITY", "XDG_RUNTIME_DIR"}

var sessionEnvOnce sync.Once

// importSessionEnv fills the session variables that are missing from this process's environment from the systemd
// user manager's environment (org.freedesktop.systemd1.Manager.Environment; GNOME and KDE import theirs there).
// Variables that are already set are never replaced.
func importSessionEnv() {
	sessionEnvOnce.Do(func() {
		if os.Getenv("XDG_RUNTIME_DIR") == "" {
			if d := "/run/user/" + strconv.Itoa(os.Getuid()); isDir(d) {
				os.Setenv("XDG_RUNTIME_DIR", d)
			}
		}
		if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
			if p := os.Getenv("XDG_RUNTIME_DIR") + "/bus"; isSocket(p) {
				os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+p)
			}
		}
		if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "" {
			return
		}
		env := managerEnv()
		n := 0
		for _, kv := range env {
			k, v, ok := strings.Cut(kv, "=")
			if !ok || !contains(sessionEnvKeys, k) || os.Getenv(k) != "" {
				continue
			}
			os.Setenv(k, v)
			n++
		}
		if n > 0 {
			log.Printf("session: took %d variables from the systemd user manager (%s)", n, sessionKind())
		}
	})
}

// managerEnv is the systemd user manager's environment ("KEY=value" strings); nil when it can't be read.
func managerEnv() []string {
	conn, err := sessionBus()
	if err != nil {
		return nil
	}
	v, err := dbusProp(conn, "org.freedesktop.systemd1", "/org/freedesktop/systemd1",
		"org.freedesktop.systemd1.Manager", "Environment")
	if err != nil {
		return nil
	}
	env, _ := v.Value().([]string)
	return env
}

// sessionKind is SessionWayland, SessionX11 or SessionNone for this process.
func sessionKind() string { return sessionKindFrom(os.Getenv) }

// desktop is the desktop environment ("gnome", "kde", … or "").
func desktop() string { return desktopFrom(os.Getenv) }

// waitSession waits up to d for a graphical session's display to show up in the systemd environment (autostart
// at login can race the desktop's own export).
func waitSession(d time.Duration) {
	for deadline := time.Now().Add(d); sessionKind() == SessionNone && time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		sessionEnvOnce = sync.Once{}
		importSessionEnv()
	}
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

func isSocket(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode()&os.ModeSocket != 0
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
