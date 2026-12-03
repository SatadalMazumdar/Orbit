// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

// Bluetooth devices on Linux from BlueZ (org.bluez on the system bus): every paired Device1 with its kind (Icon /
// Class), connection state and battery (Battery1, which BlueZ fills for HFP/AVRCP/BLE battery reports).

import (
	"context"
	"errors"
	"sort"

	"github.com/godbus/dbus/v5"

	"orbit/internal/model"
)

type bluezDevice struct {
	id, name, kind string
	connected      bool
	battery        int // -1 = unknown
}

// bluezDevices lists the paired devices (ErrUnsupported without BlueZ).
func bluezDevices(ctx context.Context) ([]bluezDevice, error) {
	conn, err := systemBus()
	if err != nil {
		return nil, ErrUnsupported
	}
	var objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	call := conn.Object("org.bluez", "/").CallWithContext(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0)
	if call.Err != nil {
		var de dbus.Error
		if errors.As(call.Err, &de) && de.Name == "org.freedesktop.DBus.Error.ServiceUnknown" {
			return nil, ErrUnsupported
		}
		return nil, call.Err
	}
	if err := call.Store(&objs); err != nil {
		return nil, err
	}
	var out []bluezDevice
	for _, ifaces := range objs {
		d, ok := ifaces["org.bluez.Device1"]
		if !ok || !vBool(d["Paired"]) {
			continue
		}
		id := btAddrID(vString(d["Address"]))
		if id == "" {
			continue
		}
		name := vString(d["Alias"])
		if name == "" {
			name = vString(d["Name"])
		}
		dev := bluezDevice{id: id, name: CleanDisplay(name, 64), connected: vBool(d["Connected"]),
			kind: bluezKind(vString(d["Icon"]), uint32(vInt64(d["Class"]))), battery: -1}
		if b, ok := ifaces["org.bluez.Battery1"]; ok {
			if p, ok := b["Percentage"]; ok {
				dev.battery = min(max(int(vInt64(p)), 0), 100)
			}
		}
		out = append(out, dev)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// Accessories lists the paired Bluetooth devices with their battery (the caller caches).
func Accessories(ctx context.Context) []model.Accessory {
	devs, err := bluezDevices(ctx)
	if err != nil {
		return nil
	}
	out := make([]model.Accessory, 0, len(devs))
	for _, d := range devs {
		a := model.Accessory{ID: d.id, Name: d.name, Kind: d.kind, Connected: d.connected}
		if d.battery >= 0 {
			a.Battery = &model.Battery{Level: d.battery}
		}
		out = append(out, a)
	}
	return out
}

// PairedBluetooth lists the paired devices and whether each is connected (walk-away lock, PROTOCOL 16).
func PairedBluetooth(ctx context.Context) ([]BTDevice, error) {
	devs, err := bluezDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BTDevice, 0, len(devs))
	for _, d := range devs {
		out = append(out, BTDevice{ID: d.id, Name: d.name, Connected: d.connected})
	}
	return out, nil
}
