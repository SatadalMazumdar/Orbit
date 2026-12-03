// SPDX-License-Identifier: GPL-3.0-or-later

package cocoa

import (
	"runtime"
	"sync"
	"testing"
	"time"
)

// TestPoolAcrossGoroutines: an autorelease pool is per thread, so Pool must keep the goroutine on one thread
// between push and pop. Many goroutines that yield inside Pool get moved between threads without that (a crash).
func TestPoolAcrossGoroutines(t *testing.T) {
	var wg sync.WaitGroup
	for range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				Pool(func() {
					runtime.Gosched()
					time.Sleep(10 * time.Microsecond)
				})
			}
		}()
	}
	wg.Wait()
}
