// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

// BluetoothRadio reports this PC's Bluetooth radio (PROTOCOL 20.2): present, switched on, and its address.
// The on/off switch (Settings → Bluetooth & devices) is read from Windows.Devices.Radios, which lists a
// switched-off radio too (radio_off, not no_radio); the address from BluetoothFindFirstRadio, which finds no
// radio while it is switched off on most machines. When the WinRT query fails, Err says why and a found radio
// counts as on; the caller (server.syncBT) keeps its previous answer then instead of this guess.
func BluetoothRadio() BTRadio {
	addr := BluetoothRadioAddr()
	found, on, err := winrtBluetoothRadio()
	switch {
	case err != nil:
		return BTRadio{Present: addr != "", On: addr != "", Addr: addr, Err: err.Error()}
	case !found: // no WinRT Bluetooth radio; a classic one (old driver) still counts
		return BTRadio{Present: addr != "", On: addr != "", Addr: addr}
	}
	return BTRadio{Present: true, On: on, Addr: addr}
}

var (
	iidIRadioStatics = mustGUID("{5FB6A12E-67CB-46AE-AAE9-65919F86EFF4}")
	iidIRadio        = mustGUID("{252118DF-B33E-416A-875F-1CF38AE2D83E}")
)

const (
	slotGetRadiosAsync = 6  // IRadioStatics
	slotAsyncResults   = 8  // IAsyncOperation<T>::GetResults
	slotVectorGetAt    = 6  // IVectorView<T>
	slotVectorSize     = 7  //
	slotRadioState     = 9  // IRadio::get_State
	slotRadioKind      = 11 // IRadio::get_Kind

	radioKindBluetooth = 3 // Windows.Devices.Radios.RadioKind.Bluetooth
	radioStateOn       = 1 // RadioState.On (Off = 2, Disabled = 3)
	rpcEChangedMode    = 0x80010106
)

// winrtBluetoothRadio asks Windows.Devices.Radios.Radio.GetRadiosAsync for the Bluetooth radios: found = at
// least one, on = one of them is switched on. Read-only; runs on its own locked thread in the MTA.
func winrtBluetoothRadio() (found, on bool, err error) {
	type result struct {
		found, on bool
		err       error
	}
	done := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		hr, _, _ := procRoInitialize.Call(1) // RO_INIT_MULTITHREADED
		if int32(hr) >= 0 {
			defer procRoUninitialize.Call()
		} else if uint32(hr) != rpcEChangedMode {
			done <- result{err: hrErr("RoInitialize", hr)}
			return
		}
		f, o, err := radiosOnThread()
		done <- result{f, o, err}
	}()
	select {
	case r := <-done:
		return r.found, r.on, r.err
	case <-time.After(5 * time.Second):
		return false, false, errors.New("Windows.Devices.Radios: no answer")
	}
}

func radiosOnThread() (found, on bool, err error) {
	statics, err := activationFactory("Windows.Devices.Radios.Radio", &iidIRadioStatics)
	if err != nil {
		return false, false, err
	}
	defer release(statics)
	var op unsafe.Pointer
	if err := hrErr("GetRadiosAsync", comCall(statics, slotGetRadiosAsync, uintptr(unsafe.Pointer(&op)))); err != nil {
		return false, false, err
	}
	if op == nil {
		return false, false, errors.New("GetRadiosAsync: nil")
	}
	defer release(op)
	info, err := queryInterface(op, &iidIAsyncInfo)
	if err != nil {
		return false, false, err
	}
	defer release(info)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	for {
		var st int32
		if err := hrErr("IAsyncInfo.Status", comCall(info, slotAsyncStatus, uintptr(unsafe.Pointer(&st)))); err != nil {
			return false, false, err
		}
		if st == 1 { // Completed
			break
		}
		if st == 2 || st == 3 { // Canceled, Error
			var code uint32
			comCall(info, slotAsyncErrorCode, uintptr(unsafe.Pointer(&code)))
			return false, false, fmt.Errorf("GetRadiosAsync: status %d (0x%08X)", st, code)
		}
		select {
		case <-ctx.Done():
			return false, false, errors.New("GetRadiosAsync: timed out")
		case <-time.After(10 * time.Millisecond):
		}
	}
	var vec unsafe.Pointer
	if err := hrErr("GetRadiosAsync.GetResults", comCall(op, slotAsyncResults, uintptr(unsafe.Pointer(&vec)))); err != nil {
		return false, false, err
	}
	if vec == nil {
		return false, false, nil
	}
	defer release(vec)
	var n uint32
	if err := hrErr("IVectorView.Size", comCall(vec, slotVectorSize, uintptr(unsafe.Pointer(&n)))); err != nil {
		return false, false, err
	}
	for i := uint32(0); i < n && i < 32; i++ {
		var item unsafe.Pointer
		if int32(comCall(vec, slotVectorGetAt, uintptr(i), uintptr(unsafe.Pointer(&item)))) < 0 || item == nil {
			continue
		}
		radio, err := queryInterface(item, &iidIRadio)
		release(item)
		if err != nil {
			continue
		}
		var kind, state int32
		comCall(radio, slotRadioKind, uintptr(unsafe.Pointer(&kind)))
		comCall(radio, slotRadioState, uintptr(unsafe.Pointer(&state)))
		release(radio)
		if kind == radioKindBluetooth {
			found = true
			on = on || state == radioStateOn
		}
	}
	return found, on, nil
}

// BondedPhones lists the phones bonded with this PC over classic Bluetooth (major device class "phone"), with
// their address and whether they are connected now. Read-only SetupAPI query (diagnostics).
func BondedPhones(ctx context.Context) ([]BTDevice, error) {
	rows, err := btRows(ctx)
	if err != nil {
		return nil, err
	}
	phones := map[string]bool{}
	for _, r := range rows {
		if mac := btMAC(r.ID); mac != "" && isDevNode(r.ID) && strings.HasPrefix(strings.ToUpper(r.ID), `BTHENUM\`) && (r.Class>>8)&0x1F == 2 {
			phones[mac] = true
		}
	}
	var out []BTDevice
	for _, d := range pairedFrom(rows) {
		if phones[strings.TrimPrefix(d.ID, "bt:")] {
			out = append(out, d)
		}
	}
	return out, nil
}
