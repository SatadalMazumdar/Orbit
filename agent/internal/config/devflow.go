// SPDX-License-Identifier: GPL-3.0-or-later

package config

import "slices"

// Developer flow settings (PROTOCOL 28).

// MaxBridgePorts caps the localhost ports this PC shares with its paired PCs.
const MaxBridgePorts = 32

// Bridge lists the localhost ports paired PCs may open through Orbit (PROTOCOL 28.2); empty = none (default).
type Bridge struct {
	Ports []int `json:"ports"`
}

// ValidBridgePort: a TCP port that may be shared (1–65535).
func ValidBridgePort(p int) bool { return p > 0 && p <= 65535 }

// fix drops invalid and repeated ports, keeps at most MaxBridgePorts in order and reports whether anything changed.
func (b *Bridge) fix() bool {
	out := make([]int, 0, len(b.Ports))
	for _, p := range b.Ports {
		if ValidBridgePort(p) && !slices.Contains(out, p) && len(out) < MaxBridgePorts {
			out = append(out, p)
		}
	}
	changed := !slices.Equal(out, b.Ports) // nil → [] alone isn't worth a save
	b.Ports = out
	return changed
}

// Fix is fix for callers outside the package (the dashboard's PUT).
func (b *Bridge) Fix() { b.fix() }

// BridgeAllowed reports whether port is one this PC shares.
func (c Config) BridgeAllowed(port int) bool { return slices.Contains(c.Bridge.Ports, port) }
