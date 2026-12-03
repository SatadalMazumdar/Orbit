// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"
)

// Windows Hello for the dashboard lock (PROTOCOL 15) through WinRT's UserConsentVerifier. With the quick launcher
// held for it (HoldLauncher: its page asked for Hello) or else the dashboard window open,
// IUserConsentVerifierInterop::RequestVerificationForWindowAsync parents the prompt to that window so it shows in
// front; otherwise the plain statics are used. The async operation is polled through IAsyncInfo.

var (
	procRoUninitialize = combase.NewProc("RoUninitialize")

	iidIUserConsentVerifierStatics = mustGUID("{AF4F3F91-564C-4DDC-B8B5-973447627C65}")
	iidIUserConsentVerifierInterop = mustGUID("{39E050C3-4E74-441A-8DC0-B81104DF949C}")
	iidIAsyncInfo                  = mustGUID("{00000036-0000-0000-C000-000000000046}")
	// IAsyncOperation<UserConsentVerificationResult> (WinRT parameterized IID, computed from its signature).
	iidAsyncOpConsentResult = mustGUID("{FD596FFD-2318-558F-9DBE-D21DF43764A5}")
)

const (
	consentClass = "Windows.Security.Credentials.UI.UserConsentVerifier"

	slotCheckAvailability   = 6 // IUserConsentVerifierStatics
	slotRequestVerification = 7
	slotRequestForWindow    = 6 // IUserConsentVerifierInterop
	slotAsyncStatus         = 7 // IAsyncInfo::get_Status
	slotAsyncErrorCode      = 8
	slotAsyncCancel         = 9
	slotGetResults          = 8 // IAsyncOperation<T>::GetResults

	asyncStarted, asyncCompleted = 0, 1
)

// withWinRT runs f on a locked thread inside the WinRT multithreaded apartment.
func withWinRT(f func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := procRoInitialize.Call(1); int32(hr) >= 0 { // S_OK or S_FALSE; RPC_E_CHANGED_MODE still works
		defer procRoUninitialize.Call()
	}
	return f()
}

// awaitInt32 waits for an IAsyncOperation<enum> and returns its result.
func awaitInt32(op unsafe.Pointer, timeout time.Duration) (int32, error) {
	info, err := queryInterface(op, &iidIAsyncInfo)
	if err != nil {
		return 0, err
	}
	defer release(info)
	for deadline := time.Now().Add(timeout); ; time.Sleep(50 * time.Millisecond) {
		var st int32
		if err := hrErr("IAsyncInfo.Status", comCall(info, slotAsyncStatus, uintptr(unsafe.Pointer(&st)))); err != nil {
			return 0, err
		}
		if st == asyncCompleted {
			break
		}
		if st != asyncStarted {
			var code int32
			comCall(info, slotAsyncErrorCode, uintptr(unsafe.Pointer(&code)))
			return 0, fmt.Errorf("Windows Hello: async status %d (0x%08X)", st, uint32(code))
		}
		if time.Now().After(deadline) {
			comCall(info, slotAsyncCancel)
			return 0, errors.New("Windows Hello: timed out")
		}
	}
	var res int32
	return res, hrErr("GetResults", comCall(op, slotGetResults, uintptr(unsafe.Pointer(&res))))
}

// HelloAvailable reports whether Windows Hello (face, fingerprint or Hello PIN) is set up for this user.
func HelloAvailable() bool {
	ok := false
	err := withWinRT(func() error {
		statics, err := activationFactory(consentClass, &iidIUserConsentVerifierStatics)
		if err != nil {
			return err
		}
		defer release(statics)
		var op unsafe.Pointer
		if err := hrErr("CheckAvailabilityAsync", comCall(statics, slotCheckAvailability, uintptr(unsafe.Pointer(&op)))); err != nil {
			return err
		}
		defer release(op)
		v, err := awaitInt32(op, 10*time.Second)
		ok = err == nil && v == 0 // UserConsentVerifierAvailability.Available
		return err
	})
	return ok && err == nil
}

// VerifyUser shows the Windows Hello prompt and reports whether the user passed it. ErrUnsupported when
// Windows Hello isn't set up (or disabled by policy); false, nil when the user cancelled or failed.
func VerifyUser(message string) (bool, error) {
	hwnd := launcherPromptOwner()
	if hwnd == 0 {
		win.Lock()
		hwnd = win.hwnd
		win.Unlock()
	}
	var result int32
	err := withWinRT(func() error {
		msg, err := newHString(message)
		if err != nil {
			return err
		}
		defer msg.free()
		var op unsafe.Pointer
		if hwnd != 0 {
			if interop, err := activationFactory(consentClass, &iidIUserConsentVerifierInterop); err == nil {
				hr := comCall(interop, slotRequestForWindow, hwnd, uintptr(msg), uintptr(unsafe.Pointer(&iidAsyncOpConsentResult)),
					uintptr(unsafe.Pointer(&op)))
				release(interop)
				if hrErr("RequestVerificationForWindowAsync", hr) != nil {
					op = nil
				}
			}
		}
		if op == nil {
			statics, err := activationFactory(consentClass, &iidIUserConsentVerifierStatics)
			if err != nil {
				return err
			}
			defer release(statics)
			if err := hrErr("RequestVerificationAsync", comCall(statics, slotRequestVerification, uintptr(msg),
				uintptr(unsafe.Pointer(&op)))); err != nil {
				return err
			}
		}
		defer release(op)
		result, err = awaitInt32(op, 3*time.Minute)
		return err
	})
	if err != nil {
		return false, err
	}
	switch result { // UserConsentVerificationResult
	case 0: // Verified
		return true, nil
	case 1, 2, 3: // DeviceNotPresent, NotConfiguredForUser, DisabledByPolicy
		return false, ErrUnsupported
	case 4:
		return false, errors.New("Windows Hello is busy — try again")
	}
	return false, nil // RetriesExhausted, Canceled
}
