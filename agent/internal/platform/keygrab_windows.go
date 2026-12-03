// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"log"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Keyboard grab for the screen viewer (PROTOCOL 20.6): a low-level keyboard hook on the dashboard window's thread
// (its message loop runs the hook) that, while the dashboard is the foreground window, swallows every key and
// hands it to the sink, so Win, Alt+Tab, Alt+F4 … act on the remote PC. Ctrl+Alt shortcuts (shortcutName) stay
// local and reach the page as window.orbitScreenKey(name). Keys forwarded down are released (key-ups to the sink)
// when the dashboard leaves the front, the grab ends or the window closes. Injected keys pass untouched.
//
// The hook must answer within LowLevelHooksTimeout (Windows drops a slow hook silently), so it never blocks:
// strokes go through a 512-deep queue to one goroutine that calls the sink, in order; the sink may block briefly
// (a full queue drops strokes).
//
// Windows-key-only grab (winOnly): only the Win keys, and every key pressed while one is held, go to the sink; all
// other keys reach the page as usual (so the page sees its Ctrl+Alt shortcuts itself).

const (
	whKeyboardLL  = 13
	llkhfExtended = 0x01
	llkhfInjected = 0x10
	llkhfUp       = 0x80
	wmKeyGrab     = 0x8000 + 11 // WM_APP+11: SetKeyGrab changed the sink
	wmScreenKey   = 0x8000 + 12 // WM_APP+12: a Ctrl+Alt shortcut for the page; wParam: vk
)

var (
	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
)

// keyGrabSink and keyGrabWinOnly are the requested grab (guarded by win).
var (
	keyGrabSink    func(KeyStroke)
	keyGrabWinOnly bool
)

type kbdLLHook struct {
	VkCode, ScanCode, Flags, Time uint32
	ExtraInfo                     uintptr
}

type keyItem struct {
	sink func(KeyStroke)
	k    KeyStroke
}

// kg is the hook's state; window thread only.
var kg struct {
	hook, hwnd               uintptr
	sink                     func(KeyStroke)
	winOnly                  bool
	down                     [256]bool // forwarded down, not up yet
	scan                     [256]uint16
	ext                      [256]bool
	shortcut                 [256]bool // swallowed as a page shortcut: swallow its repeats and up too
	lctrl, rctrl, lalt, ralt bool      // physical modifier state (the hook swallows them, so GetAsyncKeyState can't tell)
}

var keyQueue = sync.OnceValue(func() chan keyItem {
	ch := make(chan keyItem, 512)
	go func() {
		for it := range ch {
			it.sink(it.k)
		}
	}()
	return ch
})

var keyHookProc = sync.OnceValue(func() uintptr { return windows.NewCallback(keyHook) })

// SetKeyGrab starts (sink != nil) or ends (nil) the keyboard grab of the dashboard window; winOnly grabs only the
// Windows key and its shortcuts. Non-blocking; nothing happens without a window. The sink is called on one
// goroutine, in order.
func SetKeyGrab(sink func(KeyStroke), winOnly bool) {
	win.Lock()
	defer win.Unlock()
	keyGrabSink, keyGrabWinOnly = sink, winOnly
	if win.hwnd != 0 {
		procPostMessageW.Call(win.hwnd, wmKeyGrab, 0, 0)
	}
}

// keyGrabApply installs or removes the hook (window thread, wmKeyGrab).
func keyGrabApply(hwnd uintptr) {
	win.Lock()
	sink, winOnly := keyGrabSink, keyGrabWinOnly
	win.Unlock()
	keyGrabRelease() // keys sent to the previous sink go up there
	kg.sink, kg.hwnd, kg.winOnly = sink, hwnd, winOnly
	if sink == nil {
		keyGrabUnhook()
		return
	}
	if kg.hook != 0 {
		return
	}
	h, _, e := procSetWindowsHookExW.Call(whKeyboardLL, keyHookProc(), uintptr(moduleHandle()), 0)
	if h == 0 {
		log.Printf("keys: SetWindowsHookEx: %v", e)
		kg.sink = nil
		return
	}
	kg.hook = h
	pressed := func(vk uintptr) bool { r, _, _ := procGetAsyncKeyState.Call(vk); return r&0x8000 != 0 }
	kg.lctrl, kg.rctrl, kg.lalt, kg.ralt = pressed(vkCodeLControl), pressed(vkCodeRControl), pressed(vkCodeLMenu), pressed(vkCodeRMenu)
}

// keyGrabStop releases the keys and removes the hook (window thread, the window is going).
func keyGrabStop() {
	keyGrabRelease()
	keyGrabUnhook()
	kg.sink, kg.hwnd = nil, 0
	win.Lock()
	keyGrabSink = nil
	win.Unlock()
}

func keyGrabUnhook() {
	if kg.hook != 0 {
		procUnhookWindowsHookEx.Call(kg.hook)
		kg.hook = 0
	}
}

// keyGrabRelease sends key-ups for every key forwarded down (window thread).
func keyGrabRelease() {
	for vk := range kg.down {
		if kg.down[vk] {
			keyGrabUp(uint16(vk))
		}
	}
	kg.shortcut = [256]bool{}
}

func keyGrabUp(vk uint16) {
	if !kg.down[vk] {
		return
	}
	kg.down[vk] = false
	keyGrabSend(KeyStroke{VK: vk, Scan: kg.scan[vk], Ext: kg.ext[vk], Up: true})
}

func keyGrabSend(k KeyStroke) {
	if kg.sink == nil {
		return
	}
	select {
	case keyQueue() <- keyItem{kg.sink, k}:
	default:
	}
}

// keyHook is the WH_KEYBOARD_LL procedure (window thread). Returning 1 swallows the key.
func keyHook(code, wp, lp uintptr) uintptr {
	if int32(code) < 0 || kg.hook == 0 || kg.sink == nil {
		r, _, _ := procCallNextHookEx.Call(0, code, wp, lp)
		return r
	}
	ev := *(**kbdLLHook)(unsafe.Pointer(&lp))
	vk := uint16(ev.VkCode)
	if ev.Flags&llkhfInjected != 0 || vk == 0 || vk > 0xFE {
		r, _, _ := procCallNextHookEx.Call(0, code, wp, lp)
		return r
	}
	up := ev.Flags&llkhfUp != 0
	switch vk {
	case vkCodeLControl:
		kg.lctrl = !up
	case vkCodeRControl:
		kg.rctrl = !up
	case vkCodeLMenu:
		kg.lalt = !up
	case vkCodeRMenu:
		kg.ralt = !up
	}
	if fg := uintptr(windows.GetForegroundWindow()); fg != kg.hwnd || fg == 0 {
		keyGrabRelease()
		r, _, _ := procCallNextHookEx.Call(0, code, wp, lp)
		return r
	}
	if !up && kg.winOnly && !kg.down[vk] && !kg.down[vkCodeLWin] && !kg.down[vkCodeRWin] && vk != vkCodeLWin && vk != vkCodeRWin {
		r, _, _ := procCallNextHookEx.Call(0, code, wp, lp) // not the Windows key: the page has it
		return r
	}
	if !up {
		if kg.shortcut[vk] { // auto-repeat
			return 1
		}
		if !kg.winOnly && shortcutName(vk, kg.lctrl || kg.rctrl, kg.lalt, kg.ralt) != "" {
			kg.shortcut[vk] = true
			for _, m := range [...]uint16{vkCodeLControl, vkCodeRControl, vkCodeLMenu, vkCodeRMenu} {
				keyGrabUp(m) // the remote mustn't keep them held
			}
			procPostMessageW.Call(kg.hwnd, wmScreenKey, uintptr(vk), 0)
			return 1
		}
		kg.down[vk], kg.scan[vk], kg.ext[vk] = true, uint16(ev.ScanCode), ev.Flags&llkhfExtended != 0
		keyGrabSend(KeyStroke{VK: vk, Scan: uint16(ev.ScanCode), Ext: ev.Flags&llkhfExtended != 0})
		return 1
	}
	switch {
	case kg.shortcut[vk]:
		kg.shortcut[vk] = false
		return 1
	case kg.down[vk]:
		kg.down[vk] = false
		keyGrabSend(KeyStroke{VK: vk, Scan: uint16(ev.ScanCode), Ext: ev.Flags&llkhfExtended != 0, Up: true})
		return 1
	}
	// Up of a key pressed before the grab (or released to the remote already): let Windows see it, or it would
	// stay down here.
	r, _, _ := procCallNextHookEx.Call(0, code, wp, lp)
	return r
}

// keyGrabInactive releases the forwarded keys when the dashboard stops being the active window (window thread).
func keyGrabInactive() {
	if kg.hook != 0 {
		keyGrabRelease()
	}
}

// screenKeyScript is the page call for a shortcut posted by the hook ("" if vk isn't one).
func screenKeyScript(vk uint16) string {
	name := shortcutName(vk, true, true, false)
	if name == "" {
		return ""
	}
	return "window.orbitScreenKey&&window.orbitScreenKey('" + name + "')"
}
