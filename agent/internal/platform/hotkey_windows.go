// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The global hotkeys live on a small locked thread of their own: RegisterHotKey(NULL, …) posts WM_HOTKEY to the
// registering thread's queue, and neither the tray's message loop (fyne systray) nor the dashboard window (closed
// while hidden) is around for the whole run. The thread only waits in GetMessage. It holds two registrations:
// id 1 = Win+Alt+O (the tray flyout, SetHotkey) and id 2 = the quick launcher's preset (PROTOCOL 23.4,
// SetLauncherHotkey). Every change is a control message carrying a sequence number; the request itself waits in
// hotkey.pend (never in the message: any same-user process can post thread messages, and those are ignored).

const (
	wmHotkey      = 0x0312
	wmHotkeyCtl   = 0x8000 + 20 // thread message (not a window's): lParam = hotkey.seq of the request in hotkey.pend
	modAlt        = 0x0001
	modWin        = 0x0008
	modNoRepeat   = 0x4000
	vkO           = 0x4F
	idHotkey      = 1                   // Win+Alt+O: the tray flyout
	idLauncher    = 2                   // the quick launcher's preset
	errHotkeyUsed = windows.Errno(1409) // ERROR_HOTKEY_ALREADY_REGISTERED
)

var (
	procRegisterHotKey     = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
	procPeekMessageW       = user32.NewProc("PeekMessageW")
	procPostThreadMessageW = user32.NewProc("PostThreadMessageW")
)

// hotkeyReq is one control request: register (on) id as mods+code, or unregister it. Registering an id that holds
// another key unregisters that one first.
type hotkeyReq struct {
	id         uintptr
	on         bool
	mods, code uint32
}

var hotkey struct {
	req     sync.Mutex // one SetHotkey / SetLauncherHotkey at a time
	mu      sync.Mutex // guards the fields below
	tid     uint32
	onPress map[uintptr]func() // per id
	reply   chan error
	seq     uintptr   // last control request; a reply is sent only for it, so stray posted messages can't jam reply
	pend    hotkeyReq // the request seq stands for
}

// SetHotkey registers (on) or unregisters the global hotkey; onPress runs on a new goroutine per press. Returns
// the active hotkey's name ("" when off or taken; ErrHotkeyTaken when another app has it).
func SetHotkey(on bool, onPress func()) (string, error) {
	hotkey.req.Lock()
	defer hotkey.req.Unlock()
	if err := hotkeyCtl(hotkeyReq{id: idHotkey, on: on, mods: modWin | modAlt, code: vkO}, onPress); err != nil || !on {
		return "", err
	}
	return HotkeyName, nil
}

// SetLauncherHotkey registers the quick launcher's preset id (LauncherKeys; "" = unregister); onPress runs on a new
// goroutine per press. A key registered before is unregistered first (also when the new one turns out taken).
// Returns the preset's name; ErrHotkeyTaken when another app has it (PowerToys Run on Alt+Space, say).
func SetLauncherHotkey(id string, onPress func()) (string, error) {
	if f := onPress; f != nil { // OpenLauncher tells a hotkey press from a tray click (lnchHotkey)
		onPress = func() {
			lnchHotkey.Add(1)
			defer lnchHotkey.Add(-1)
			f()
		}
	}
	req := hotkeyReq{id: idLauncher}
	var k LauncherKey
	if id != "" {
		var ok bool
		if k, ok = LauncherKeyByID(id); !ok {
			return "", fmt.Errorf("unknown launcher hotkey %q", id)
		}
		req.on, req.mods, req.code = true, k.mods, k.code
	}
	hotkey.req.Lock()
	defer hotkey.req.Unlock()
	if err := hotkeyCtl(req, onPress); err != nil || id == "" {
		return "", err
	}
	return k.Name, nil
}

// hotkeyCtl hands r to the hotkey thread (started on the first registration) and waits for the outcome. Called
// with hotkey.req held.
func hotkeyCtl(r hotkeyReq, onPress func()) error {
	hotkey.mu.Lock()
	if hotkey.onPress == nil {
		hotkey.onPress = map[uintptr]func(){}
	}
	hotkey.onPress[r.id] = onPress
	tid := hotkey.tid
	hotkey.mu.Unlock()
	if tid == 0 {
		if !r.on {
			return nil
		}
		tid = startHotkeyThread()
	}
	hotkey.mu.Lock()
	hotkey.seq++
	seq := hotkey.seq
	hotkey.pend = r
	hotkey.mu.Unlock()
	if ok, _, e := procPostThreadMessageW.Call(uintptr(tid), wmHotkeyCtl, 0, seq); ok == 0 {
		return e
	}
	if err := <-hotkey.reply; err != nil {
		if errors.Is(err, errHotkeyUsed) {
			return ErrHotkeyTaken
		}
		return err
	}
	return nil
}

func startHotkeyThread() uint32 {
	ready := make(chan uint32)
	hotkey.mu.Lock()
	hotkey.reply = make(chan error, 1)
	hotkey.mu.Unlock()
	go func() {
		runtime.LockOSThread() // never unlocked: the registrations belong to this thread
		var m winMsg
		procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 0) // creates the thread's message queue
		tid := windows.GetCurrentThreadId()
		hotkey.mu.Lock()
		hotkey.tid = tid
		hotkey.mu.Unlock()
		ready <- tid
		registered := map[uintptr]bool{}
		for {
			if r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
				return
			}
			switch {
			case m.Hwnd == 0 && m.Message == wmHotkey && (m.WParam == idHotkey || m.WParam == idLauncher):
				hotkey.mu.Lock()
				f := hotkey.onPress[m.WParam]
				hotkey.mu.Unlock()
				if f != nil && registered[m.WParam] {
					go f()
				}
			case m.Hwnd == 0 && m.Message == wmHotkeyCtl:
				hotkey.mu.Lock()
				mine := m.LParam != 0 && m.LParam == hotkey.seq
				r := hotkey.pend
				hotkey.mu.Unlock()
				if !mine { // posted by someone else (any same-user process can post thread messages)
					continue
				}
				if registered[r.id] { // off, or another key for this id: the old one goes first
					procUnregisterHotKey.Call(0, r.id)
					registered[r.id] = false
				}
				var err error
				if r.on {
					if ok, _, e := procRegisterHotKey.Call(0, r.id, uintptr(r.mods|modNoRepeat), uintptr(r.code)); ok == 0 {
						err = e
					} else {
						registered[r.id] = true
					}
				}
				hotkey.reply <- err
			default:
				procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
				procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
			}
		}
	}()
	return <-ready
}
