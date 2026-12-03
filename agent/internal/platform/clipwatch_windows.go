// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Automatic clipboard sync (PROTOCOL 15): a message-only window on its own locked OS thread receives
// WM_CLIPBOARDUPDATE through AddClipboardFormatListener.

const (
	wmClipboardUpdate = 0x031D
	hwndMessage       = ^uintptr(2) // HWND_MESSAGE = (HWND)-3
	clipClass         = "OrbitClipboard"
)

var (
	procAddClipboardFormatListener    = user32.NewProc("AddClipboardFormatListener")
	procRemoveClipboardFormatListener = user32.NewProc("RemoveClipboardFormatListener")
	procRegisterClipboardFormatW      = user32.NewProc("RegisterClipboardFormatW")
)

// clipWatch is the single listener window (Orbit runs one watcher).
var clipWatch struct {
	sync.Mutex
	hwnd     uintptr
	onChange func()
}

var registerClipClass = sync.OnceValue(func() error {
	wc := wndClassEx{WndProc: windows.NewCallback(clipWndProc), Instance: moduleHandle(), ClassName: wstr(clipClass)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, e := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 && e != windows.ERROR_CLASS_ALREADY_EXISTS {
		return fmt.Errorf("RegisterClassEx: %w", e)
	}
	return nil
})

func clipWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmClipboardUpdate:
		clipWatch.Lock()
		f := clipWatch.onChange
		if clipWatch.hwnd != hwnd {
			f = nil
		}
		clipWatch.Unlock()
		if f != nil {
			go f() // never block the listener thread (reading the clipboard re-enters the owner)
		}
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procRemoveClipboardFormatListener.Call(hwnd)
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

// WatchClipboard calls onChange (on a new goroutine) after every clipboard change, until stop is called.
func WatchClipboard(onChange func()) (stop func(), err error) {
	errc := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // never unlocked: the window lives on this thread until the goroutine ends
		if err := registerClipClass(); err != nil {
			errc <- err
			return
		}
		hwnd, _, e := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(wstr(clipClass))), 0, 0, 0, 0, 0, 0,
			hwndMessage, 0, uintptr(moduleHandle()), 0)
		if hwnd == 0 {
			errc <- fmt.Errorf("CreateWindowEx: %w", e)
			return
		}
		if r, _, e := procAddClipboardFormatListener.Call(hwnd); r == 0 {
			procDestroyWindow.Call(hwnd)
			messageLoop()
			errc <- fmt.Errorf("AddClipboardFormatListener: %w", e)
			return
		}
		clipWatch.Lock()
		clipWatch.hwnd, clipWatch.onChange = hwnd, onChange
		clipWatch.Unlock()
		errc <- nil
		messageLoop()
		clipWatch.Lock()
		if clipWatch.hwnd == hwnd {
			clipWatch.hwnd, clipWatch.onChange = 0, nil
		}
		clipWatch.Unlock()
	}()
	if err := <-errc; err != nil {
		return nil, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			clipWatch.Lock()
			h := clipWatch.hwnd
			clipWatch.Unlock()
			if h != 0 {
				procPostMessageW.Call(h, wmClose, 0, 0)
			}
		})
	}, nil
}

var clipFormats = sync.OnceValue(func() (f struct{ exclude, ignore, history, cloud uintptr }) {
	reg := func(name string) uintptr {
		r, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(wstr(name))))
		return r
	}
	f.exclude = reg("ExcludeClipboardContentFromMonitorProcessing")
	f.ignore = reg("Clipboard Viewer Ignore")
	f.history = reg("CanIncludeInClipboardHistory")
	f.cloud = reg("CanUploadToCloudClipboard")
	return f
})

func formatAvailable(f uintptr) bool {
	if f == 0 {
		return false
	}
	r, _, _ := procIsClipboardFormatAvailable.Call(f)
	return r != 0
}

// dwordIsZero reports whether the open clipboard holds format f as a DWORD equal to 0.
func dwordIsZero(f uintptr) bool {
	if !formatAvailable(f) {
		return false
	}
	h, _, _ := procGetClipboardData.Call(f)
	if h == 0 {
		return false
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return false
	}
	defer procGlobalUnlock.Call(h)
	if size, _, _ := procGlobalSize.Call(h); size < 4 {
		return false
	}
	return *(*uint32)(*(*unsafe.Pointer)(unsafe.Pointer(&p))) == 0
}

// ClipboardSnapshot reads the clipboard text for automatic sync. sensitive: a password manager (or similar)
// marked the clip as private (ExcludeClipboardContentFromMonitorProcessing, Clipboard Viewer Ignore,
// CanIncludeInClipboardHistory = 0 or CanUploadToCloudClipboard = 0); the text is then not read at all.
// Every check happens while the clipboard is open, so the markers and the text belong to the same clip.
func ClipboardSnapshot() (text string, sensitive bool, err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	f := clipFormats()
	if err := openClipboard(); err != nil {
		return "", false, err
	}
	defer procCloseClipboard.Call()
	if formatAvailable(f.exclude) || formatAvailable(f.ignore) || dwordIsZero(f.history) || dwordIsZero(f.cloud) {
		return "", true, nil
	}
	if r, _, _ := procIsClipboardFormatAvailable.Call(cfUnicodeText); r == 0 {
		return "", false, nil
	}
	text, err = readClipboardText()
	return text, false, err
}
