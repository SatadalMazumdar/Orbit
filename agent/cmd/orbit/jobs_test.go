// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestJobLines(t *testing.T) {
	long := strings.Repeat("é", 200)
	l := notifyLine("Build\x1fbox", long)
	if len(l) > maxPipeLine || !utf8.ValidString(l) || !strings.HasPrefix(l, "notify Build box"+fieldSep) {
		t.Errorf("notify line %q (%d bytes)", l, len(l))
	}
	d := doneLine("npm run build\nrm -rf", 2, 1500*time.Millisecond)
	if d != "jobdone 2 1500 npm run build rm -rf" {
		t.Errorf("done line %q", d)
	}
	if got := jobName([]string{`C:\tools\node.exe`, "x.js"}); got != "node x.js" {
		t.Errorf("jobName %q", got)
	}
	for _, c := range []string{"show", "dial 123", "notifyx"} {
		if _, ok := jobPipe(c); ok {
			t.Errorf("%q taken", c)
		}
	}
	if resp, ok := jobPipe("notify a" + fieldSep + "b"); !ok || resp != "not ready" { // no server in this process
		t.Errorf("notify without a server: %q %v", resp, ok)
	}
}
