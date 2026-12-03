// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package powersave

import (
	"sync"
	"testing"
)

func atDepth(depth int, f func()) {
	var pad [64]byte
	if depth > 0 {
		atDepth(depth-1, f)
	} else {
		f()
	}
	_ = pad
}

// TestActiveSchemeSurvivesStackGrowth: call passes stack out parameters as uintptr; without
// //go:uintptrescapes a stack copy during the call left activeScheme's GUID pointer nil (nil dereference).
func TestActiveSchemeSurvivesStackGrowth(t *testing.T) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	for depth := 0; depth < 300; depth++ {
		wg.Add(1)
		go func(depth int) {
			defer wg.Done()
			atDepth(depth, func() {
				if _, err := activeScheme(); err != nil {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
				}
			})
		}(depth)
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatal(errs[0])
	}
}
