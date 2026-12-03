// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"slices"
	"testing"
)

// TestOsascriptNoteArgsEndOptions: a title or text starting with "-" must reach the script as argv, not as
// another osascript option (-e would add a line of script).
func TestOsascriptNoteArgsEndOptions(t *testing.T) {
	args := osascriptNoteArgs(`-edo shell script "touch /tmp/x" --`, "-e text", false)
	i := slices.Index(args, "--")
	if i < 0 || !slices.Equal(args[i+1:], []string{`-edo shell script "touch /tmp/x" --`, "-e text"}) {
		t.Fatalf("args %q", args)
	}
	for _, a := range args[:i] {
		if a == "-e text" || a[0] == '-' && a != "-e" {
			t.Fatalf("option before --: %q", args)
		}
	}
}
