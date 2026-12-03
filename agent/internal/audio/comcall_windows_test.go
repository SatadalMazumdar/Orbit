// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package audio

import (
	"sync"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// growStack recurses depth frames (each with some stack) and then runs f, so f runs at every offset of a
// fresh goroutine stack — some of which make comCall's prologue grow (copy) the stack.
func growStack(depth int, f func()) {
	var pad [64]byte
	if depth > 0 {
		growStack(depth-1, f)
	} else {
		f()
	}
	_ = pad
}

// TestComCallOutParamSurvivesStackGrowth: comCall's out parameters are Go stack variables passed as uintptr.
// Without //go:uintptrescapes a stack copy during the call left the callee writing to the old stack and the
// out variable nil — an "audio: panic: … nil pointer dereference" from
// scan's IMMDeviceCollection.GetCount on a nil collection.
func TestComCallOutParamSurvivesStackGrowth(t *testing.T) {
	cb := windows.NewCallback(func(this uintptr, out *uintptr) uintptr {
		*out = 0x1234
		return 0
	})
	vtbl := [4]uintptr{0, 0, 0, cb}
	obj := &struct{ vtbl *[4]uintptr }{&vtbl}
	var mu sync.Mutex
	var bad []int
	var wg sync.WaitGroup
	for depth := 0; depth < 300; depth++ {
		wg.Add(1)
		go func(depth int) {
			defer wg.Done()
			growStack(depth, func() {
				var out unsafe.Pointer
				comCall(unsafe.Pointer(obj), 3, uintptr(unsafe.Pointer(&out)))
				if uintptr(out) != 0x1234 {
					mu.Lock()
					bad = append(bad, depth)
					mu.Unlock()
				}
			})
		}(depth)
	}
	wg.Wait()
	if len(bad) > 0 {
		t.Fatalf("out parameter lost at depths %v", bad)
	}
}
