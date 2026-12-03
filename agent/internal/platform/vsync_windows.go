// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"
)

// Animation frames paced by the display (DwmFlush waits for the compositor's next vblank) instead of a 16 ms
// SetTimer, whose ~15.6 ms ticks beat against 60 / 120 / 144 Hz refresh and make the islands' springs judder.

const (
	wmCallFrame  = 0x8000 + 20 // WM_APP+20: the call island's next animation frame
	wmMediaFrame = 0x8000 + 21 // WM_APP+21: the media island's next animation frame
)

var procDwmFlush = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmFlush")

type vsync struct {
	mu      sync.Mutex
	stop    chan struct{}
	pending atomic.Bool // a frame message is queued: no second one until it is handled
}

var callSync, mediaSync vsync

// run keeps posting msg to hwnd once per display frame until halt.
func (v *vsync) run(hwnd uintptr, msg uint32) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.stop != nil {
		return
	}
	stop := make(chan struct{})
	v.stop = stop
	// A frame message queued for a window that was destroyed is never handled: pending would stay set and every
	// later animation would wait for it for good. A new run starts clean.
	v.pending.Store(false)
	go func() {
		for {
			if r, _, _ := procDwmFlush.Call(); r != 0 { // composition unavailable: plain 60 Hz
				time.Sleep(16 * time.Millisecond)
			}
			select {
			case <-stop: // halted during the wait: no frame for a window that may be going
				return
			default:
			}
			if v.pending.CompareAndSwap(false, true) {
				if r, _, _ := procPostMessageW.Call(hwnd, uintptr(msg), 0, 0); r == 0 {
					v.pending.Store(false)
				}
			}
		}
	}()
}

// halt ends the frames.
func (v *vsync) halt() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.stop != nil {
		close(v.stop)
		v.stop = nil
	}
}

// handled marks the queued frame as taken (or given up: the window it was for is going, or it is overdue).
func (v *vsync) handled() { v.pending.Store(false) }
