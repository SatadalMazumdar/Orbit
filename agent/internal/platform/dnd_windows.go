// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Do Not Disturb on Windows (docs/SYNC.md 4, docs/TRANSPARENCY.md "Do Not Disturb").
//
// Windows documents no API that reads or switches the Do not disturb toggle (Focus assist on Windows 10).
// What Settings and the notification centre's bell go through is the shell's out-of-process QuietHoursSettings
// COM server (CLSID f53321fa-…, interface IQuietHoursSettings 6bff4732-…, undocumented): its UserSelectedProfile
// is "Microsoft.QuietHoursProfile.Unrestricted" (off), ".PriorityOnly" (Do not disturb) or ".AlarmsOnly". Orbit
// reads it and, to switch DND, sets PriorityOnly / Unrestricted — the same call the bell makes, nothing written to
// the registry by Orbit. Publishing the WNF state WNF_SHEL_QUIETHOURS_ACTIVE_PROFILE_CHANGED is ignored by
// Windows 11's shell, and the CloudStore blob doesn't apply live, so neither is used.
//
// Reading also counts SHQueryUserNotificationState's QUNS_QUIET_TIME (documented) as DND, which covers automatic
// rules (scheduled hours, presentations) that don't change the user-selected profile. Where the COM server is
// missing (it may move in a future build) only that reading is left and DNDSettable is false: when another device
// turns DND on, Orbit then only silences its own toasts on this PC (server/sync.go).

const qunsQuietTime = 6 // QUNS_QUIET_TIME

const (
	quietProfileOff = "Microsoft.QuietHoursProfile.Unrestricted"
	quietProfileOn  = "Microsoft.QuietHoursProfile.PriorityOnly"

	slotQHGetUserSelectedProfile = 3 // IQuietHoursSettings
	slotQHSetUserSelectedProfile = 4
	clsctxLocalServerDND         = 4
)

var (
	procQueryNotificationStateDND = windows.NewLazySystemDLL("shell32.dll").NewProc("SHQueryUserNotificationState")
	procCoTaskMemFreeDND          = windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemFree")

	clsidQuietHoursSettings = mustGUID("{F53321FA-34F8-4B7F-B9A3-361877CB94CF}")
	iidIQuietHoursSettings  = mustGUID("{6BFF4732-81EC-4FFB-AE67-B6C1BC29631F}")

	errDNDNotApplied = errors.New("Windows didn't apply the Do Not Disturb change")

	dndSettableMu  sync.Mutex
	dndSettable    bool
	dndSettableTry time.Time
)

func DNDState() (on, ok bool) {
	if p, err := quietProfile(); err == nil {
		if on, ok = p != quietProfileOff, true; on {
			return true, true
		}
	}
	if procQueryNotificationStateDND.Find() != nil {
		return on, ok
	}
	var st int32
	if hr, _, _ := procQueryNotificationStateDND.Call(uintptr(unsafe.Pointer(&st))); int32(hr) < 0 {
		return on, ok
	}
	return st == qunsQuietTime, true
}

// DNDSettable: the QuietHoursSettings server answered once. A failure is retried after a minute (Orbit may start
// with Windows before the shell is up).
func DNDSettable() bool {
	dndSettableMu.Lock()
	defer dndSettableMu.Unlock()
	if !dndSettable && time.Since(dndSettableTry) >= time.Minute {
		dndSettableTry = time.Now()
		_, err := quietProfile()
		dndSettable = err == nil
	}
	return dndSettable
}

func SetDND(on bool) error {
	if !DNDSettable() {
		return ErrUnsupported
	}
	want := quietProfileOff
	if on {
		want = quietProfileOn
	}
	return withQuietHours(func(qh unsafe.Pointer) error {
		if err := hrErr("IQuietHoursSettings.SetUserSelectedProfile",
			comCall(qh, slotQHSetUserSelectedProfile, uintptr(unsafe.Pointer(wstr(want))))); err != nil {
			return err
		}
		if p, err := getQuietProfile(qh); err == nil && (p != quietProfileOff) != on {
			return errDNDNotApplied
		}
		return nil
	})
}

func quietProfile() (p string, err error) {
	err = withQuietHours(func(qh unsafe.Pointer) error {
		p, err = getQuietProfile(qh)
		return err
	})
	return p, err
}

func getQuietProfile(qh unsafe.Pointer) (string, error) {
	var s *uint16
	if err := hrErr("IQuietHoursSettings.GetUserSelectedProfile",
		comCall(qh, slotQHGetUserSelectedProfile, uintptr(unsafe.Pointer(&s)))); err != nil {
		return "", err
	}
	defer procCoTaskMemFreeDND.Call(uintptr(unsafe.Pointer(s)))
	return windows.UTF16PtrToString(s), nil
}

func withQuietHours(f func(qh unsafe.Pointer) error) error {
	return withCOM(func() error {
		var qh unsafe.Pointer
		hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidQuietHoursSettings)), 0, clsctxLocalServerDND,
			uintptr(unsafe.Pointer(&iidIQuietHoursSettings)), uintptr(unsafe.Pointer(&qh)))
		if err := hrErr("CoCreateInstance(QuietHoursSettings)", hr); err != nil {
			return err
		}
		defer release(qh)
		return f(qh)
	})
}
