// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"os"
	"path/filepath"

	"orbit/internal/platform"
)

// dropUpdateStore removes the folder where Orbit up to 4.6 kept the releases it passed on to paired devices
// (%LOCALAPPDATA%\Orbit\updates). Orbit no longer updates itself: new versions are installed by hand.
var dropUpdateStore = func() { _ = os.RemoveAll(filepath.Join(platform.DataDir(), "updates")) }
