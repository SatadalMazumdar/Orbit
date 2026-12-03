// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

// D-Bus helpers for the Linux build (godbus, pure Go). The session bus carries the desktop services (notifications,
// MPRIS players, portals, Secret Service, GNOME/KDE idle monitors); the system bus carries logind, UPower,
// NetworkManager and BlueZ. godbus keeps one shared connection per bus and reconnects after it drops.
//
// Every call has a deadline: a desktop service that hangs must never hang an HTTP handler.

import (
	"context"
	"errors"
	"time"

	"github.com/godbus/dbus/v5"
)

const dbusWait = 5 * time.Second

func sessionBus() (*dbus.Conn, error) { return dbus.SessionBus() }
func systemBus() (*dbus.Conn, error)  { return dbus.SystemBus() }

// dbusCall calls method (interface.Member) on dest/path and stores the reply in out (may be nil).
func dbusCall(conn *dbus.Conn, dest string, path dbus.ObjectPath, method string, out []any, args ...any) error {
	ctx, cancel := context.WithTimeout(context.Background(), dbusWait)
	defer cancel()
	call := conn.Object(dest, path).CallWithContext(ctx, method, 0, args...)
	if call.Err != nil {
		return call.Err
	}
	if len(out) > 0 {
		return call.Store(out...)
	}
	return nil
}

// dbusProp reads one property.
func dbusProp(conn *dbus.Conn, dest string, path dbus.ObjectPath, iface, name string) (dbus.Variant, error) {
	var v dbus.Variant
	err := dbusCall(conn, dest, path, "org.freedesktop.DBus.Properties.Get", []any{&v}, iface, name)
	return v, err
}

// dbusProps reads all properties of iface.
func dbusProps(conn *dbus.Conn, dest string, path dbus.ObjectPath, iface string) (map[string]dbus.Variant, error) {
	var m map[string]dbus.Variant
	err := dbusCall(conn, dest, path, "org.freedesktop.DBus.Properties.GetAll", []any{&m}, iface)
	return m, err
}

// dbusSetProp writes one property.
func dbusSetProp(conn *dbus.Conn, dest string, path dbus.ObjectPath, iface, name string, v any) error {
	return dbusCall(conn, dest, path, "org.freedesktop.DBus.Properties.Set", nil, iface, name, dbus.MakeVariant(v))
}

// dbusHasOwner reports whether a well-known name is owned right now (not merely activatable).
func dbusHasOwner(conn *dbus.Conn, name string) bool {
	var ok bool
	return dbusCall(conn, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.NameHasOwner",
		[]any{&ok}, name) == nil && ok
}

// dbusAvailable reports whether name is owned or can be activated.
func dbusAvailable(conn *dbus.Conn, name string) bool {
	if dbusHasOwner(conn, name) {
		return true
	}
	var names []string
	if dbusCall(conn, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.ListActivatableNames",
		[]any{&names}) != nil {
		return false
	}
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// dbusNames lists the bus names currently owned.
func dbusNames(conn *dbus.Conn) ([]string, error) {
	var names []string
	err := dbusCall(conn, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.ListNames", []any{&names})
	return names, err
}

var errNoBus = errors.New("D-Bus is not available")

// vString, vBool, vInt64, vFloat read a variant leniently (zero value when the type differs).
func vString(v dbus.Variant) string {
	s, _ := v.Value().(string)
	return s
}

func vBool(v dbus.Variant) bool {
	b, _ := v.Value().(bool)
	return b
}

func vInt64(v dbus.Variant) int64 {
	switch n := v.Value().(type) {
	case int64:
		return n
	case int32:
		return int64(n)
	case int16:
		return int64(n)
	case uint64:
		return int64(n)
	case uint32:
		return int64(n)
	case uint16:
		return int64(n)
	case byte:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

func vFloat(v dbus.Variant) float64 {
	switch n := v.Value().(type) {
	case float64:
		return n
	case int64, int32, uint64, uint32, int16, uint16, byte:
		return float64(vInt64(v))
	}
	return 0
}

func dbusPath(s string) dbus.ObjectPath { return dbus.ObjectPath(s) }
