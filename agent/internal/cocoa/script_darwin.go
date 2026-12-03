// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin

package cocoa

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

// Script is AppleScript compiled once inside the process (NSAppleScript) and run as often as needed: about 10 ms a
// short read against about 200 ms for spawning osascript. Every script runs on one thread of its own, one at a
// time (NSAppleScript is safe off the main thread, but one script connection serves one thread at a time). A
// script takes no arguments: executeAndReturnError: can't pass argv.
type Script struct {
	src  string
	once sync.Once
	id   ID // the compiled NSAppleScript (retained for good); 0 when it didn't compile
	err  error
}

// NewScript is src, compiled on its first run.
func NewScript(src string) *Script { return &Script{src: src} }

// Text runs the script and returns its result as text ("" for no result). The caller gives up after timeout; a
// script that talks to an app should bound its own wait too (with timeout of … seconds).
func (s *Script) Text(timeout time.Duration) (string, error) {
	var out string
	err := s.run(timeout, func(desc ID) { out = GoString(Send(desc, "stringValue")) })
	return out, err
}

// Data runs the script and returns its result's raw bytes (an «data …» value such as artwork; nil for none).
func (s *Script) Data(timeout time.Duration) ([]byte, error) {
	var out []byte
	err := s.run(timeout, func(desc ID) { out = Bytes(Send(desc, "data")) })
	return out, err
}

var (
	scriptOnce sync.Once
	scriptJobs chan func()
)

// scriptLoop is the scripts' thread.
func scriptLoop() {
	runtime.LockOSThread()
	for job := range scriptJobs {
		Pool(job)
	}
}

func (s *Script) run(timeout time.Duration, result func(desc ID)) error {
	scriptOnce.Do(func() {
		scriptJobs = make(chan func())
		go scriptLoop()
	})
	done := make(chan error, 1)
	job := func() {
		defer Recover("script")
		s.once.Do(s.compile)
		if s.err != nil {
			done <- s.err
			return
		}
		var info ID
		desc := Send(s.id, "executeAndReturnError:", unsafe.Pointer(&info))
		if desc == 0 {
			done <- scriptError("run", info)
			return
		}
		result(desc)
		done <- nil
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case scriptJobs <- job:
	case <-t.C:
		return errors.New("applescript: busy")
	}
	select {
	case err := <-done:
		return err
	case <-t.C:
		return errors.New("applescript: timed out")
	}
}

// compile runs once on the scripts' thread.
func (s *Script) compile() {
	id := Send(Send(Class("NSAppleScript"), "alloc"), "initWithSource:", String(s.src))
	if id == 0 {
		s.err = errors.New("applescript: can't create the script")
		return
	}
	var info ID
	if !Get[bool](id, "compileAndReturnError:", unsafe.Pointer(&info)) {
		s.err = scriptError("compile", info)
		Release(id)
		return
	}
	s.id = id
}

// scriptError describes an NSAppleScript error dictionary.
func scriptError(what string, info ID) error {
	msg := GoString(Send(Send(info, "objectForKey:", String("NSAppleScriptErrorMessage")), "description"))
	num := Get[int64](Send(info, "objectForKey:", String("NSAppleScriptErrorNumber")), "longLongValue")
	if msg == "" {
		msg = "unknown error"
	}
	return fmt.Errorf("applescript %s: %s (%d)", what, msg, num)
}
