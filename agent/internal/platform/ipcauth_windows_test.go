// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func testPipeName(t *testing.T) string {
	return fmt.Sprintf(`\\.\pipe\orbit-test-%d-%d`, windows.GetCurrentProcessId(), time.Now().UnixNano())
}

// TestPipeRoundTrip: a server of this user passes the client's owner check.
func TestPipeRoundTrip(t *testing.T) {
	name := testPipeName(t)
	stop, err := pipeServe(name, func(cmd string) string { return "echo " + cmd })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if got, err := pipeCall(name, "ping", 2*time.Second); err != nil || got != "echo ping" {
		t.Fatalf("pipeCall = %q, %v", got, err)
	}
}

// TestPipeServeDetectsSquatter: the first instance is created with FILE_FLAG_FIRST_PIPE_INSTANCE, so a name
// someone else created first is an error (logged), never a second instance next to theirs.
func TestPipeServeDetectsSquatter(t *testing.T) {
	name := testPipeName(t)
	n16, _ := windows.UTF16PtrFromString(name)
	h, err := windows.CreateNamedPipe(n16, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_WAIT, windows.PIPE_UNLIMITED_INSTANCES, 512, 512, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	stop, err := pipeServe(name, func(string) string { return "" })
	if err == nil {
		stop()
		t.Fatal("pipeServe succeeded on a taken name")
	}
	if !strings.Contains(err.Error(), "already taken") {
		t.Fatalf("err = %v", err)
	}
}

// TestProcessIsCurrentUser: this process is; the System process (pid 4) is not, and an unreadable token counts as
// not this user (pipeCall then refuses the pipe: ErrPipeImpostor).
func TestProcessIsCurrentUser(t *testing.T) {
	if ok, err := processIsCurrentUser(windows.GetCurrentProcessId()); !ok || err != nil {
		t.Fatalf("self: %v %v", ok, err)
	}
	if ok, _ := processIsCurrentUser(4); ok {
		t.Fatal("System process counted as this user")
	}
}
