// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"net/netip"
	"testing"
	"unsafe"
)

// Sizes and offsets from <sys/proc_info.h> on 64-bit macOS (see procinfo.go). Only meaningful on 64-bit hosts.
func TestProcInfoLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit layouts")
	}
	var si socketFdInfo
	var in inSockInfo
	var sh procBSDShortInfo
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"proc_fdinfo", unsafe.Sizeof(procFdInfo{}), 8},
		{"proc_bsdshortinfo", unsafe.Sizeof(sh), 64},
		{"pbsi_uid", unsafe.Offsetof(sh.UID), 36},
		{"proc_fileinfo", unsafe.Sizeof(procFileInfo{}), 24},
		{"vinfo_stat", unsafe.Sizeof(vinfoStat{}), 136},
		{"sockbuf_info", unsafe.Sizeof(sockbufInfo{}), 24},
		{"in_sockinfo", unsafe.Sizeof(in), 80},
		{"insi_lport", unsafe.Offsetof(in.LPort), 4},
		{"insi_gencnt", unsafe.Offsetof(in.GenCnt), 8},
		{"insi_vflag", unsafe.Offsetof(in.VFlag), 24},
		{"insi_faddr", unsafe.Offsetof(in.FAddr), 32},
		{"insi_laddr", unsafe.Offsetof(in.LAddr), 48},
		{"insi_v4", unsafe.Offsetof(in.V4TOS), 64},
		{"insi_v6", unsafe.Offsetof(in.V6), 68},
		{"tcp_sockinfo", unsafe.Sizeof(tcpSockInfo{}), 120},
		{"socket_info", unsafe.Sizeof(socketInfo{}), 768},
		{"soi_so", unsafe.Offsetof(si.PSI.So), 136},
		{"soi_family", unsafe.Offsetof(si.PSI.Family), 160},
		{"soi_error", unsafe.Offsetof(si.PSI.Error), 178},
		{"soi_rcv", unsafe.Offsetof(si.PSI.Rcv), 184},
		{"soi_kind", unsafe.Offsetof(si.PSI.Kind), 232},
		{"soi_proto", unsafe.Offsetof(si.PSI.Proto), 240},
		{"socket_fdinfo", unsafe.Sizeof(si), 792},
		{"psi", unsafe.Offsetof(si.PSI), 24},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
}

func fakeTCP(t *testing.T, vflag uint8, local, remote netip.AddrPort) *socketFdInfo {
	t.Helper()
	si := &socketFdInfo{}
	si.PSI.Kind, si.PSI.Family = sockInfoTCP, darwinAFInet
	if vflag == iniIPv6 {
		si.PSI.Family = darwinAFInet6
	}
	in := si.tcp()
	if in == nil {
		t.Fatal("no tcp info")
	}
	in.VFlag = vflag
	// The kernel stores the network-order u_short as is: bytes [hi, lo] at the start of the int.
	put := func(dst *int32, port uint16) {
		b := (*[4]byte)(unsafe.Pointer(dst))
		b[0], b[1] = byte(port>>8), byte(port)
	}
	put(&in.LPort, local.Port())
	put(&in.FPort, remote.Port())
	in.LAddr, in.FAddr = local.Addr().As16(), remote.Addr().As16()
	if vflag == iniIPv4 { // in4in6_addr: 12 zero bytes, then the IPv4 address
		in.LAddr, in.FAddr = [16]byte{}, [16]byte{}
		l4, r4 := local.Addr().As4(), remote.Addr().As4()
		copy(in.LAddr[12:], l4[:])
		copy(in.FAddr[12:], r4[:])
	}
	return si
}

func TestTCPEnds(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 || !littleEndian() {
		t.Skip("macOS layout: 64-bit little-endian")
	}
	client := netip.MustParseAddrPort("127.0.0.1:53124")
	server := netip.MustParseAddrPort("127.0.0.1:17800")
	si := fakeTCP(t, iniIPv4, client, server)
	if !tcpEnds(si.tcp(), client, server) {
		t.Error("client end not matched")
	}
	if tcpEnds(si.tcp(), server, client) {
		t.Error("reversed ends matched")
	}
	if tcpEnds(si.tcp(), netip.MustParseAddrPort("127.0.0.1:53125"), server) {
		t.Error("other port matched")
	}
	if !tcpEnds(si.tcp(), netip.MustParseAddrPort("[::ffff:127.0.0.1]:53124"), server) {
		t.Error("mapped address not matched")
	}
	// An IPv6 socket carrying IPv4-mapped addresses (dual-stack listener).
	mapped := fakeTCP(t, iniIPv6, netip.MustParseAddrPort("[::ffff:127.0.0.1]:17800"), netip.MustParseAddrPort("[::ffff:127.0.0.1]:53124"))
	if !tcpEnds(mapped.tcp(), server, client) {
		t.Error("v6 socket with mapped addresses not matched")
	}
	v6 := fakeTCP(t, iniIPv6, netip.MustParseAddrPort("[::1]:50000"), netip.MustParseAddrPort("[::1]:17800"))
	if !tcpEnds(v6.tcp(), netip.MustParseAddrPort("[::1]:50000"), netip.MustParseAddrPort("[::1]:17800")) {
		t.Error("v6 loopback not matched")
	}
	si.PSI.Kind = 1 // SOCKINFO_IN (UDP)
	if si.tcp() != nil {
		t.Error("non-TCP socket read as TCP")
	}
	if got := netPort(0x901F); got != 8080 {
		t.Errorf("netPort = %d", got)
	}
}

func littleEndian() bool {
	x := uint16(1)
	return *(*byte)(unsafe.Pointer(&x)) == 1
}
