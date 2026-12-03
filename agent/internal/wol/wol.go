// SPDX-License-Identifier: GPL-3.0-or-later

// Package wol builds and sends Wake-on-LAN magic packets (PROTOCOL 4.2).
package wol

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
)

// ParseMAC accepts AABBCCDDEEFF with ':' '-' '.' or no separators and returns AA:BB:CC:DD:EE:FF.
func ParseMAC(s string) (string, error) {
	h := strings.Map(func(r rune) rune {
		if r == ':' || r == '-' || r == '.' {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 6 {
		return "", fmt.Errorf("invalid MAC address %q", s)
	}
	parts := make([]string, 6)
	for i, x := range b {
		parts[i] = fmt.Sprintf("%02X", x)
	}
	return strings.Join(parts, ":"), nil
}

// MagicPacket is 6×0xFF followed by the MAC 16 times (102 bytes).
func MagicPacket(mac string) ([]byte, error) {
	m, err := ParseMAC(mac)
	if err != nil {
		return nil, err
	}
	hw, _ := hex.DecodeString(strings.ReplaceAll(m, ":", ""))
	p := make([]byte, 0, 102)
	for i := 0; i < 6; i++ {
		p = append(p, 0xFF)
	}
	for i := 0; i < 16; i++ {
		p = append(p, hw...)
	}
	return p, nil
}

// Targets lists where packets go: broadcast (if a valid IPv4), 255.255.255.255 and the directed
// broadcast of every up, non-loopback IPv4 interface.
func Targets(broadcast string) []net.IP {
	var out []net.IP
	seen := map[string]bool{}
	add := func(ip net.IP) {
		if ip = ip.To4(); ip != nil && !seen[ip.String()] {
			seen[ip.String()] = true
			out = append(out, ip)
		}
	}
	if broadcast != "" {
		add(net.ParseIP(strings.TrimSpace(broadcast)))
	}
	add(net.IPv4bcast)
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if b := DirectedBroadcast(a); b != nil {
				add(b)
			}
		}
	}
	return out
}

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0).To4(), Mask: net.CIDRMask(10, 32)}

// DirectedBroadcast returns ip|^mask for a LAN-ish IPv4 network (nil for /31, /32, link-local and Tailscale).
func DirectedBroadcast(a net.Addr) net.IP {
	n, ok := a.(*net.IPNet)
	if !ok {
		return nil
	}
	ip := n.IP.To4()
	ones, bits := n.Mask.Size()
	if ip == nil || bits != 32 || ones > 30 || ip.IsLinkLocalUnicast() || cgnat.Contains(ip) {
		return nil
	}
	b := make(net.IP, 4)
	for i := range b {
		b[i] = ip[i] | ^n.Mask[i]
	}
	return b
}

// Send transmits the magic packet to ports 9 and 7 of every target and returns the addresses that took it.
func Send(mac, broadcast string) (sentTo []string, err error) {
	pkt, err := MagicPacket(mac)
	if err != nil {
		return nil, err
	}
	// Go enables SO_BROADCAST on UDP sockets (Linux and Windows), so one unbound socket reaches every target.
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	var last error
	for _, ip := range Targets(broadcast) {
		ok := false
		for _, port := range []int{9, 7} {
			if _, err := conn.WriteToUDP(pkt, &net.UDPAddr{IP: ip, Port: port}); err != nil {
				last = err
			} else {
				ok = true
			}
		}
		if ok {
			sentTo = append(sentTo, ip.String())
		}
	}
	if len(sentTo) == 0 {
		if last == nil {
			last = errors.New("no network to send on")
		}
		return nil, fmt.Errorf("magic packet not sent: %w", last)
	}
	return sentTo, nil
}
