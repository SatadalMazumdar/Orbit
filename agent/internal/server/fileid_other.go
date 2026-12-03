// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !unix && !windows

package server

import "os"

// fileIdentity: unknown on this platform (size and time are still checked).
func fileIdentity(*os.File) string { return "" }
