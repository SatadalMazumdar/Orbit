// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"os"
	"testing"
	"time"
)

// TestMain keeps the clipboard history in memory: on Windows and macOS the default is the real file in the
// user's data folder, so native test runs read (and rewrote) the developer's own history. Tests that want a
// file stub clipStorage themselves.
func TestMain(m *testing.M) {
	clipStorage = func(*Server) (string, clipVault) { return "", nil }
	hookPollGone = time.Hour // tests that ask permission don't poll all the time; TestAgentHookAbandoned lowers it
	os.Exit(m.Run())
}
