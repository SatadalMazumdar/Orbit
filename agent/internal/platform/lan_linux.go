// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

import (
	"os"
	"path/filepath"
)

// gatewayIfaces adds each adapter's default gateway and its MAC from the kernel's own tables (no tool, no
// permission): /proc/net/route and the neighbour cache in /proc/net/arp. A gateway not in the cache yet (just
// joined, no traffic) leaves the network unnamed until the next check.
func gatewayIfaces(ifs []gwIface) []gwIface {
	route, _ := os.ReadFile("/proc/net/route")
	arp, _ := os.ReadFile("/proc/net/arp")
	out := linuxGateways(ifs, string(route), string(arp))
	for i := range out {
		out[i].Wifi = isDir(filepath.Join("/sys/class/net", out[i].Name, "wireless"))
	}
	return out
}
