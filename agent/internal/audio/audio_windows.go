// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package audio

import (
	"errors"
	"fmt"
)

// machineContainer is the container id Windows gives every device built into the PC.
const machineContainer = "{00000000-0000-0000-ffff-ffffffffffff}"

// Groups lists the active render and capture endpoints grouped by container id (physical device).
func Groups() ([]Group, error) {
	var groups []Group
	err := withCOM(func() error {
		en, err := newEnumerator()
		if err != nil {
			return err
		}
		defer release(en)
		index := map[string]int{}
		names := map[string]string{}
		for _, flow := range []int{eRender, eCapture} {
			eps, err := scan(en, flow, stateActive, false)
			if err != nil {
				return fmt.Errorf("audio: list %s endpoints: %w", flowName(flow), err)
			}
			def, comm := defaultID(en, flow, eConsole), defaultID(en, flow, eCommunications)
			for _, e := range eps {
				d := Device{ID: e.id, Name: e.name, Flow: e.flow, Default: e.id == def, DefaultComm: e.id == comm}
				key := e.container
				if key == "" {
					key = e.id
				}
				i, ok := index[key]
				if !ok {
					i = len(groups)
					index[key] = i
					groups = append(groups, Group{ID: key})
				}
				groups[i].Devices = append(groups[i].Devices, d)
				// Group name: the shortest interface name without Hands-Free suffixes ("realme Buds Air7 Pro"
				// rather than "realme Buds Air7 Pro Hands-Free"), else the device description.
				n := btName(e)
				if n == "" {
					n = e.desc
				}
				if old := names[key]; n != "" && (old == "" || len(n) < len(old)) {
					names[key] = n
				}
			}
		}
		for i := range groups {
			groups[i].Name = names[groups[i].ID]
			if groups[i].ID == machineContainer {
				groups[i].Name = "This PC"
			}
			if groups[i].Name == "" {
				groups[i].Name = groups[i].Devices[0].Name
			}
		}
		return nil
	})
	return groups, err
}

// SetDefault makes endpoint id the Windows default for all three roles (console, multimedia,
// communications) of its flow, through the undocumented IPolicyConfig::SetDefaultEndpoint.
func SetDefault(id string) error {
	if id == "" {
		return errors.New("audio: no endpoint id")
	}
	return withCOM(func() error {
		if err := enumerated(id, eRender, eCapture); err != nil {
			return err
		}
		return setRoles(id, eConsole, eMultimedia, eCommunications)
	})
}

// ErrUnknownEndpoint: an endpoint id that isn't one of this PC's active endpoints (PROTOCOL 19.6). Ids are
// only ever accepted by matching them against the enumeration, never passed through to Windows as given.
var ErrUnknownEndpoint = errors.New("audio: unknown endpoint")

// enumerated checks that id is an active endpoint of one of flows. Caller holds COM.
func enumerated(id string, flows ...int) error {
	en, err := newEnumerator()
	if err != nil {
		return err
	}
	defer release(en)
	for _, flow := range flows {
		eps, err := scan(en, flow, stateActive, false)
		if err != nil {
			return err
		}
		for _, e := range eps {
			if e.id == id {
				return nil
			}
		}
	}
	return ErrUnknownEndpoint
}
