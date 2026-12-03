// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"os"
	"strings"
	"testing"
)

// TestStartupTaskProbe checks the StartupTask vtables on the real machine without package identity, changing
// nothing: the activation factory must resolve (a wrong interface id fails with E_NOINTERFACE there) and GetAsync
// must fail only because this test process isn't packaged. Run on the PC with
//
//	ORBIT_PROBE=1 platform.test.exe -test.run TestStartupTaskProbe -test.v
func TestStartupTaskProbe(t *testing.T) {
	if os.Getenv("ORBIT_PROBE") != "1" {
		t.Skip("set ORBIT_PROBE=1 to probe this machine")
	}
	if Packaged() {
		t.Fatalf("test process has package identity %q", AppUserModelID())
	}
	if AppUserModelID() != AppID {
		t.Fatalf("unpackaged AppUserModelID %q", AppUserModelID())
	}
	err := withWinRT(func() error {
		statics, err := activationFactory("Windows.ApplicationModel.StartupTask", &iidIStartupTaskStatics)
		if err == nil {
			release(statics)
		}
		return err
	})
	if err != nil {
		t.Fatalf("IStartupTaskStatics: %v", err)
	}
	st, err := startupTaskState()
	t.Logf("unpackaged startup task: state %d, err %v", st, err)
	if err == nil || strings.Contains(err.Error(), "0x80004002") { // E_NOINTERFACE
		t.Fatalf("want a package-identity error, got %v", err)
	}
}
