// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// Layouts from macOS <sys/proc_info.h> (identical on arm64 and x86_64, both LP64) for the loopback peer check in
// peer_darwin.go, plus the pure matching on them. Go lays these out like C (natural alignment); procinfo_test.go
// pins every size and the offsets the check reads, so they are verified on any OS:
//
//	struct proc_fdinfo        8   proc_fd 0, proc_fdtype 4
//	struct proc_bsdshortinfo  64  pbsi_uid 36
//	struct proc_fileinfo      24
//	struct vinfo_stat         136
//	struct sockbuf_info       24
//	struct in_sockinfo        80  insi_fport 0, insi_lport 4, insi_vflag 24, insi_faddr 32, insi_laddr 48
//	struct tcp_sockinfo       120 (tcpsi_ini first)
//	struct socket_info        768 soi_family 160, soi_kind 232, soi_proto 240 (union; largest member un_sockinfo
//	                              = 2 uint64 + 2 × SOCK_MAXADDRLEN 255, padded to 528)
//	struct socket_fdinfo      792 pfi 0, psi 24
//
// At run time the check also refuses to judge (ErrUnsupported) unless the kernel returns exactly these sizes and
// it finds its own server end of the connection, so a layout change can't turn into a wrong answer.

import (
	"net/netip"
	"unsafe"
)

const (
	procPidListFDs        = 1  // PROC_PIDLISTFDS
	procPidTShortBSDInfo  = 13 // PROC_PIDT_SHORTBSDINFO (allowed for any process: no same-user check)
	procPidFDSocketInfo   = 3  // PROC_PIDFDSOCKETINFO
	proxFDTypeSocket      = 2  // PROX_FDTYPE_SOCKET
	sockInfoTCP           = 2  // SOCKINFO_TCP
	iniIPv4, iniIPv6      = 1, 2
	darwinAFInet          = 2
	darwinAFInet6         = 30
	procFdInfoSize        = int(unsafe.Sizeof(procFdInfo{}))
	procBSDShortInfoSize  = int(unsafe.Sizeof(procBSDShortInfo{}))
	socketFdInfoSize      = int(unsafe.Sizeof(socketFdInfo{}))
	procPidListFDsMaxSize = 1 << 16 // fds per process the check looks at
)

type procFdInfo struct {
	FD   int32
	Type uint32
}

type procBSDShortInfo struct {
	PID, PPID, PGID, Status            uint32
	Comm                               [16]byte
	Flags                              uint32
	UID, GID, RUID, RGID, SVUID, SVGID uint32
	_                                  uint32
}

type procFileInfo struct {
	OpenFlags, Status uint32
	Offset            int64
	Type              int32
	GuardFlags        uint32
}

type vinfoStat struct {
	Dev                                    uint32
	Mode, Nlink                            uint16
	Ino                                    uint64
	UID, GID                               uint32
	Atime, AtimeNsec, Mtime, MtimeNsec     int64
	Ctime, CtimeNsec, Birthtime, BirthNsec int64
	Size, Blocks                           int64
	Blksize                                int32
	Flags, Gen, Rdev                       uint32
	_                                      [2]int64
}

type sockbufInfo struct {
	CC, Hiwat, Mbcnt, Mbmax, Lowat uint32
	Flags, Timeo                   int16
}

type inSockInfo struct {
	FPort, LPort int32 // network byte order in the low 16 bits
	GenCnt       uint64
	Flags, Flow  uint32
	VFlag, TTL   uint8
	_            uint32
	FAddr, LAddr [16]byte // in4in6_addr (IPv4 in the last 4 bytes) or in6_addr
	V4TOS        uint8
	V6           struct {
		Hlim    uint8
		Cksum   int32
		IfIndex uint16
		Hops    int16
	}
}

type tcpSockInfo struct {
	Ini   inSockInfo
	State int32
	Timer [4]int32
	MSS   int32
	Flags uint32
	_     uint32
	TP    uint64
}

type socketInfo struct {
	Stat                                                 vinfoStat
	So, PCB                                              uint64
	Type, Protocol, Family                               int32
	Options, Linger, State, QLen, IncQLen, QLimit, Timeo int16
	Error                                                uint16
	OOBMark                                              uint32
	Rcv, Snd                                             sockbufInfo
	Kind                                                 int32
	_                                                    uint32
	Proto                                                [528]byte
}

type socketFdInfo struct {
	PFI procFileInfo
	PSI socketInfo
}

// tcp is the TCP part of a socket's info; nil for other sockets.
func (s *socketFdInfo) tcp() *inSockInfo {
	if s.PSI.Kind != sockInfoTCP || (s.PSI.Family != darwinAFInet && s.PSI.Family != darwinAFInet6) {
		return nil
	}
	return &(*tcpSockInfo)(unsafe.Pointer(&s.PSI.Proto[0])).Ini
}

// netPort decodes insi_lport / insi_fport (a network-order u_short in an int; macOS is little-endian).
func netPort(v int32) uint16 {
	p := uint16(v)
	return p>>8 | p<<8
}

func (in *inSockInfo) addr(raw *[16]byte) netip.Addr {
	switch {
	case in.VFlag&iniIPv4 != 0:
		return netip.AddrFrom4([4]byte(raw[12:16]))
	case in.VFlag&iniIPv6 != 0:
		return netip.AddrFrom16(*raw).Unmap()
	}
	return netip.Addr{}
}

// tcpEnds reports whether a TCP socket's local end is local and its remote end is remote (IPv4-mapped addresses
// count as IPv4).
func tcpEnds(in *inSockInfo, local, remote netip.AddrPort) bool {
	if in == nil || netPort(in.LPort) != local.Port() || netPort(in.FPort) != remote.Port() {
		return false
	}
	return in.addr(&in.LAddr) == local.Addr().Unmap() && in.addr(&in.FAddr) == remote.Addr().Unmap()
}
