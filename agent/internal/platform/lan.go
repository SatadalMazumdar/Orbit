// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"net/netip"
	"strings"
)

// LANNet is one connected LAN adapter the home network transport may serve on (PROTOCOL 20.1).
type LANNet struct {
	// Name is what the trusted list stores for this network: the Wi-Fi SSID, or for Ethernet the Windows network
	// profile name ("Network 2", a domain name; "Ethernet {<network GUID>}" when the profile can't be read or
	// is the generic one every gateway-less network shares). "" = not identified (yet): never trusted.
	//
	// On macOS and Linux it is named after the default gateway instead (langw.go): "<SSID> · gw <MAC> · <subnet>",
	// or without the SSID when the OS doesn't give it.
	Name string
	// Key is the gateway identity ("gw <MAC> · <subnet>") on macOS and Linux, "" on Windows and while not
	// identified: a trusted entry with the same key matches whatever label it carries.
	Key   string
	Type  string         // "wifi" | "ethernet"
	Addrs []netip.Prefix // its private IPv4 addresses with their on-link prefix
}

// GenericNetworkName reports a profile name Windows gives every network it couldn't identify: it names no network
// in particular, so it is never trusted (wired networks so named are keyed on their GUID instead).
func GenericNetworkName(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "Unidentified network")
}

// GUIDNetworkName reports a wired network keyed on its network GUID rather than a profile name.
func GUIDNetworkName(name string) bool { return strings.HasPrefix(name, "Ethernet {") }
