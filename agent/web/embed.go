// SPDX-License-Identifier: GPL-3.0-or-later

// Package web embeds the dashboard (static/). index.html contains the literal __ORBIT_BOOT__, replaced with the
// boot JSON {id, port, version, lock?, mustChangePin?} — never a secret (PROTOCOL 19.4).
package web

import "embed"

//go:embed static
var Static embed.FS
