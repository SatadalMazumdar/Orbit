// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin && !linux

package platform

// gatewayIfaces: no routing table reader on this OS, so no network is identified (and none trusted).
func gatewayIfaces(ifs []gwIface) []gwIface { return ifs }
