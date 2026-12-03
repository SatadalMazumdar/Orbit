// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package audio

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Outputs lists the active playback endpoints the user can switch to (no Hands-Free, no virtual cables), the
// multimedia default marked.
func Outputs() ([]Output, error) {
	var out []Output
	err := withCOM(func() error {
		var err error
		out, err = outputs()
		return err
	})
	return out, err
}

// outputs is Outputs with COM held.
func outputs() ([]Output, error) {
	en, err := newEnumerator()
	if err != nil {
		return nil, err
	}
	defer release(en)
	eps, err := scan(en, eRender, stateActive, false)
	if err != nil {
		return nil, fmt.Errorf("audio: list outputs: %w", err)
	}
	def := defaultID(en, eRender, eMultimedia)
	out := []Output{}
	for _, e := range eps {
		if pickable(e.name, e.iface, e.desc, e.devnode) {
			out = append(out, Output{ID: e.id, Name: e.name, Default: e.id == def})
		}
	}
	slices.SortStableFunc(out, func(a, b Output) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// OutputName is the friendly name of the default multimedia playback device ("" if none).
func OutputName() string {
	name := ""
	withCOM(func() error {
		en, err := newEnumerator()
		if err != nil {
			return err
		}
		defer release(en)
		var dev unsafe.Pointer
		if int32(comCall(en, slotGetDefaultAudioEndpoint, eRender, eMultimedia, uintptr(unsafe.Pointer(&dev)))) < 0 || dev == nil {
			return nil
		}
		defer release(dev)
		var store unsafe.Pointer
		if int32(comCall(dev, slotDevOpenPropertyStore, 0 /* STGM_READ */, uintptr(unsafe.Pointer(&store)))) >= 0 && store != nil {
			name = propString(store, &pkeyDeviceFriendlyName)
			release(store)
		}
		return nil
	})
	return name
}

// SetOutput makes id (one of Outputs) the default console and multimedia playback device; the communications
// default (calls) is left alone.
func SetOutput(id string) error {
	return withCOM(func() error {
		outs, err := outputs()
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(outs, func(o Output) bool { return o.ID == id }) {
			return ErrUnknownEndpoint
		}
		return setRoles(id, eConsole, eMultimedia)
	})
}

// setRoles makes id the default endpoint for roles (IPolicyConfig::SetDefaultEndpoint). Caller holds COM.
func setRoles(id string, roles ...int) error {
	pc, err := coCreate(&clsidPolicyConfigClient, &iidIPolicyConfig)
	if err != nil {
		return fmt.Errorf("audio: IPolicyConfig: %w", err)
	}
	defer release(pc)
	w, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return err
	}
	var errs []error
	for _, role := range roles {
		if err := hrErr(fmt.Sprintf("SetDefaultEndpoint(role %d)", role),
			comCall(pc, slotSetDefaultEndpoint, uintptr(unsafe.Pointer(w)), uintptr(role))); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("audio: set default %s: %w", id, errors.Join(errs...))
	}
	return nil
}
