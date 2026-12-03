// SPDX-License-Identifier: GPL-3.0-or-later

//go:build store

package main

import (
	"strings"
	"testing"
)

// TestStoreBuildHasNoSelfInstall: in the Microsoft Store build the install offer and the install / uninstall
// commands are gone (Windows manages the MSIX package).
func TestStoreBuildHasNoSelfInstall(t *testing.T) {
	if done, _ := installFlow(flags{}); done {
		t.Fatal("install offered")
	}
	if code := cmdInstall(flags{quiet: true}); code == 0 {
		t.Fatal("install succeeded")
	}
	if code := cmdUninstall(flags{quiet: true}); code == 0 {
		t.Fatal("uninstall succeeded")
	}
	if strings.Contains(installUsage, "install") {
		t.Fatalf("usage lists install: %q", installUsage)
	}
}
