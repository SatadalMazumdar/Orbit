// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

// Install, autostart and uninstall on Linux. The .deb (packaging/linux) puts Orbit in /usr/bin and its systemd user
// service in /usr/lib/systemd/user/orbit.service; "Start at login" is that unit enabled for this user
// (`systemctl --user enable orbit`). A copy that isn't installed from the package (a downloaded binary) installs
// itself per user: ~/.local/bin/orbit and ~/.config/systemd/user/orbit.service with the same content.
//
// Updates come from apt (or a new .deb): the self-updater is off on Linux (server/update.go).

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"
)

const (
	unitName     = "orbit.service"
	packagedExe  = "/usr/bin/orbit"
	packagedUnit = "/usr/lib/systemd/user/" + unitName
	systemd1     = "org.freedesktop.systemd1"
	systemd1Path = dbus.ObjectPath("/org/freedesktop/systemd1")
	systemd1Mgr  = systemd1 + ".Manager"
)

// unitChange is one entry of EnableUnitFiles / DisableUnitFiles' change list (type, file name, destination).
type unitChange struct{ Type, File, Dest string }

func packaged() bool { return isFile(packagedExe) && isFile(packagedUnit) }

// InstallDir is /usr/bin for the package, else ~/.local/bin.
func InstallDir() string {
	if packaged() {
		return filepath.Dir(packagedExe)
	}
	return filepath.Join(home(), ".local", "bin")
}

func InstalledExe() string { return filepath.Join(InstallDir(), "orbit") }
func IsInstalled() bool    { return isFile(InstalledExe()) }

// userUnitPath is this user's own unit file (per-user installs; it overrides the packaged one).
func userUnitPath() string {
	return filepath.Join(xdgDir("XDG_CONFIG_HOME", ".config"), "systemd", "user", unitName)
}

// managerCall calls a method of the systemd user manager.
func managerCall(method string, out []any, args ...any) error {
	conn, err := sessionBus()
	if err != nil {
		return err
	}
	return dbusCall(conn, systemd1, systemd1Path, systemd1Mgr+"."+method, out, args...)
}

// Autostart reports whether the user service is enabled.
func Autostart() bool {
	var state string
	if err := managerCall("GetUnitFileState", []any{&state}, unitName); err != nil {
		out, _ := tool(toolWait, "systemctl", "--user", "is-enabled", unitName)
		state = strings.TrimSpace(out)
	}
	return state == "enabled" || state == "enabled-runtime"
}

// SetAutostart enables or disables the user service (writing the per-user unit first when Orbit isn't packaged).
// It doesn't start or stop anything: the running Orbit keeps running.
func SetAutostart(on bool) error {
	if on {
		if err := ensureUserUnit(); err != nil {
			return err
		}
		if err := managerCall("EnableUnitFiles", []any{new(bool), new([]unitChange)}, []string{unitName}, false, true); err != nil {
			if _, err2 := tool(toolWait, "systemctl", "--user", "enable", unitName); err2 != nil {
				return fmt.Errorf("enable %s: %w", unitName, err)
			}
			return nil
		}
	} else if err := managerCall("DisableUnitFiles", []any{new([]unitChange)}, []string{unitName}, false); err != nil {
		if _, err2 := tool(toolWait, "systemctl", "--user", "disable", unitName); err2 != nil {
			return fmt.Errorf("disable %s: %w", unitName, err)
		}
		return nil
	}
	return managerCall("Reload", nil)
}

// ensureUserUnit writes ~/.config/systemd/user/orbit.service for a copy that isn't packaged (or whose packaged unit
// points elsewhere than this binary). The packaged unit is left to the package.
func ensureUserUnit() error {
	exe := InstalledExe()
	if packaged() {
		if !isFile(userUnitPath()) {
			return nil
		}
		exe = packagedExe
	}
	if !isFile(exe) {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		exe = self
		if a := os.Getenv("APPIMAGE"); filepath.IsAbs(a) && isFile(a) {
			exe = a // an AppImage runs from a temporary mount: the unit starts the AppImage file itself
		}
	}
	want := userUnit(exe)
	if cur, err := os.ReadFile(userUnitPath()); err == nil && string(cur) == want {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(userUnitPath()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(userUnitPath(), []byte(want), 0o644); err != nil {
		return err
	}
	return managerCall("Reload", nil)
}

// Install sets Orbit up for this user: copies the running binary to ~/.local/bin/orbit unless it is the packaged
// /usr/bin/orbit, writes the user unit when needed, enables it (opt.Autostart, unless opt.KeepAutostart) and starts
// it. The firewall (ufw) is the package's business (postinst, root): opt.Firewall only prints the rule to add.
func Install(opt InstallOptions) error {
	if !packaged() {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		if dst := InstalledExe(); !sameFile(self, dst) {
			if opt.QuitRunning != nil {
				opt.QuitRunning()
			}
			if err := copyExe(self, dst); err != nil {
				return fmt.Errorf("copy to %s: %w", dst, err)
			}
		}
	}
	if err := ensureUserUnit(); err != nil {
		return err
	}
	if !opt.KeepAutostart {
		if err := SetAutostart(opt.Autostart); err != nil {
			return err
		}
	}
	if opt.Firewall {
		if st, detail := FirewallState(opt.Port); st != "ok" {
			log.Printf("firewall: %s — %s", st, detail)
		}
	}
	var job dbus.ObjectPath
	if err := managerCall("StartUnit", []any{&job}, unitName, "replace"); err != nil {
		if _, err2 := tool(toolWait, "systemctl", "--user", "start", unitName); err2 != nil {
			return fmt.Errorf("start %s: %w", unitName, err)
		}
	}
	return nil
}

// Uninstall stops and disables the user service and removes what Install wrote (the per-user binary and unit; the
// package's files belong to apt: `sudo apt remove orbit`). purge also deletes ConfigDir and DataDir.
func Uninstall(purge bool) error {
	var errs []error
	if Autostart() {
		if err := SetAutostart(false); err != nil {
			errs = append(errs, err)
		}
	}
	var job dbus.ObjectPath
	managerCall("StopUnit", []any{&job}, unitName, "replace") // fine when it isn't running (this process may be it)
	if p := userUnitPath(); isFile(p) {
		if err := os.Remove(p); err != nil {
			errs = append(errs, err)
		}
		managerCall("Reload", nil)
	}
	if !packaged() {
		if err := os.Remove(InstalledExe()); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if purge {
		for _, d := range []string{ConfigDir(), DataDir()} {
			if err := os.RemoveAll(d); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func sameFile(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

// copyExe copies src to dst atomically (temp file + rename), executable.
func copyExe(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".orbit-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}
