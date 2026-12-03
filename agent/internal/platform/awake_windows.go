// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"fmt"
	"runtime"
	"sync"
)

var procSetThreadExecutionState = kernel32.NewProc("SetThreadExecutionState")

const (
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002
	esContinuous      = 0x80000000
)

// awake owns the thread that holds the execution state: SetThreadExecutionState is per thread, so it runs
// on one goroutine locked to its OS thread for the life of the process.
var awake struct {
	once sync.Once
	req  chan awakeReq
}

type awakeReq struct {
	on   bool
	done chan error
}

// SetKeepAwake keeps the system and display on (on) or lets them sleep again (PROTOCOL 16). Not persisted.
func SetKeepAwake(on bool) error {
	awake.once.Do(func() {
		awake.req = make(chan awakeReq)
		go func() {
			runtime.LockOSThread() // never unlocked: the state belongs to this thread
			for r := range awake.req {
				flags := uintptr(esContinuous)
				if r.on {
					flags |= esSystemRequired | esDisplayRequired
				}
				if prev, _, e := procSetThreadExecutionState.Call(flags); prev == 0 {
					r.done <- fmt.Errorf("SetThreadExecutionState: %w", e)
					continue
				}
				r.done <- nil
			}
		}()
	})
	done := make(chan error, 1)
	awake.req <- awakeReq{on, done}
	return <-done
}
