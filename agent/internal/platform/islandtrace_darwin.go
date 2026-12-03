// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"orbit/internal/cocoa"
)

// Island timing trace (docs/wayfinder/island-smoothness): with ORBIT_ISLAND_TRACE set to a file path, the media
// island appends one line per event, "<unix ns> <event> <fields>", for measuring how responsive it is. Off (and
// free) without the variable; nothing is traced in a normal run.

var islandTrace = struct {
	sync.Mutex
	f *os.File
}{}

func init() {
	if path := os.Getenv("ORBIT_ISLAND_TRACE"); path != "" {
		islandTrace.f, _ = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	}
	if islandTrace.f == nil {
		return
	}
	itrace("start") // GODEBUG=gctrace=1 times its lines from about here
	// Every main-thread callback of 0.5 ms or more, stamped with its start and named by the function that queued it.
	cocoa.MainTrace = func(caller string, start time.Time, d time.Duration) {
		if d >= 500*time.Microsecond {
			itraceAt(start, "main", d.Microseconds(), caller)
		}
	}
}

// itraceOn: the trace is on (callers skip work that only feeds it).
func itraceOn() bool { return islandTrace.f != nil }

// itrace writes one event with its fields (printed with %v, space separated).
func itrace(ev string, fields ...any) { itraceAt(time.Now(), ev, fields...) }

// itraceAt writes an event that happened at t.
func itraceAt(t time.Time, ev string, fields ...any) {
	if islandTrace.f == nil {
		return
	}
	at := t.UnixNano()
	var b strings.Builder
	fmt.Fprintf(&b, "%d %s", at, ev)
	for _, f := range fields {
		fmt.Fprintf(&b, " %v", f)
	}
	b.WriteByte('\n')
	islandTrace.Lock()
	islandTrace.f.WriteString(b.String())
	islandTrace.Unlock()
}

// usSince is the microseconds since t (a trace field).
func usSince(t time.Time) int64 { return time.Since(t).Microseconds() }
