// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// The loopback peer check on macOS with public libproc calls (the same data as `lsof -i`): every process of this
// user (proc_listallpids + PROC_PIDT_SHORTBSDINFO's uid) has its socket descriptors (PROC_PIDLISTFDS) looked at
// (PROC_PIDFDSOCKETINFO) for the TCP socket whose local end is the client end of the connection. Other users'
// processes can't be inspected (the kernel refuses), so "not found among mine" means another user (or a process
// that already closed it).
//
// The check never guesses: it answers ErrUnsupported (accept; the launch token still guards the dashboard, as
// before) when the struct sizes the kernel returns differ from procinfo.go, when it can't find its own server end
// of the same connection in this process (a layout or decoding problem), when one of this user's processes
// couldn't be inspected, or when the scan takes too long.

import (
	"errors"
	"log"
	"net/netip"
	"os"
	"sync"
	"time"
	"unsafe"

	"orbit/internal/cocoa"
)

const (
	peerScanBudget = 2 * time.Second
	peerCacheTTL   = 3 * time.Second // the client's 4-tuple can't be reused this soon (TIME_WAIT)
)

var errPeerOtherUser = errors.New("the connection belongs to another user's process (or it closed)")

var libproc struct {
	once        sync.Once
	ok          bool
	listAllPids func(buf unsafe.Pointer, size int32) int32
	pidInfo     func(pid, flavor int32, arg uint64, buf unsafe.Pointer, size int32) int32
	pidFdInfo   func(pid, fd, flavor int32, buf unsafe.Pointer, size int32) int32
}

var peerCache struct {
	sync.Mutex
	m       map[[2]netip.AddrPort]peerResult
	warned  bool
	scratch []procFdInfo
	si      socketFdInfo
}

type peerResult struct {
	ok  bool
	err error
	at  time.Time
}

func libprocInit() bool {
	libproc.once.Do(func() {
		libproc.ok = cocoa.Func(&libproc.listAllPids, "", "proc_listallpids") &&
			cocoa.Func(&libproc.pidInfo, "", "proc_pidinfo") &&
			cocoa.Func(&libproc.pidFdInfo, "", "proc_pidfdinfo")
	})
	return libproc.ok
}

// LoopbackPeerIsCurrentUser reports whether the process owning the client end of a loopback TCP connection
// (client → server) runs as this macOS user.
func LoopbackPeerIsCurrentUser(client, server netip.AddrPort) (bool, error) {
	client = netip.AddrPortFrom(client.Addr().Unmap(), client.Port())
	server = netip.AddrPortFrom(server.Addr().Unmap(), server.Port())
	if !client.IsValid() || !client.Addr().IsLoopback() {
		return false, errors.New("not a loopback connection")
	}
	if !server.IsValid() || !libprocInit() {
		return false, ErrUnsupported
	}
	peerCache.Lock()
	defer peerCache.Unlock()
	k := [2]netip.AddrPort{client, server}
	now := time.Now()
	if r, ok := peerCache.m[k]; ok && now.Sub(r.at) < peerCacheTTL {
		return r.ok, r.err
	}
	ok, err := peerScan(client, server, now.Add(peerScanBudget))
	if err == ErrUnsupported && !peerCache.warned {
		peerCache.warned = true
		log.Printf("dashboard: can't tell which user opened it (libproc); relying on the launch token")
	}
	if peerCache.m == nil || len(peerCache.m) > 64 {
		peerCache.m = map[[2]netip.AddrPort]peerResult{}
	}
	peerCache.m[k] = peerResult{ok, err, now}
	return ok, err
}

// peerScan does the work; callers hold peerCache.
func peerScan(client, server netip.AddrPort, deadline time.Time) (bool, error) {
	self := int32(os.Getpid())
	uid := uint32(os.Getuid())

	// This process first: the server end of the same connection must be here (proves the layout and decoding);
	// the client end may be too (Orbit talking to itself).
	sawServer, sawClient := false, false
	if !pidSockets(self, func(in *inSockInfo) bool {
		sawServer = sawServer || tcpEnds(in, server, client)
		sawClient = sawClient || tcpEnds(in, client, server)
		return false
	}) {
		return false, ErrUnsupported
	}
	if !sawServer {
		return false, ErrUnsupported
	}
	if sawClient {
		return true, nil
	}

	n := libproc.listAllPids(nil, 0)
	if n <= 0 {
		return false, ErrUnsupported
	}
	pids := make([]int32, n+64)
	n = libproc.listAllPids(unsafe.Pointer(&pids[0]), int32(len(pids)*4))
	if n <= 0 {
		return false, ErrUnsupported
	}
	uncertain := int(n) >= len(pids) // the list may be cut short
	for _, pid := range pids[:min(int(n), len(pids))] {
		if pid <= 0 || pid == self {
			continue
		}
		if time.Now().After(deadline) {
			return false, ErrUnsupported
		}
		owner, alive := pidUID(pid)
		if !alive || owner != uid {
			continue
		}
		found := false
		if !pidSockets(pid, func(in *inSockInfo) bool { found = tcpEnds(in, client, server); return found }) {
			if _, still := pidUID(pid); still {
				uncertain = true // one of mine that couldn't be inspected
			}
			continue
		}
		if found {
			return true, nil
		}
	}
	if uncertain {
		return false, ErrUnsupported
	}
	return false, errPeerOtherUser
}

// pidUID is the effective uid of pid; alive is false when it has gone.
func pidUID(pid int32) (uid uint32, alive bool) {
	var info procBSDShortInfo
	if libproc.pidInfo(pid, procPidTShortBSDInfo, 0, unsafe.Pointer(&info), int32(procBSDShortInfoSize)) != int32(procBSDShortInfoSize) {
		return 0, false
	}
	return info.UID, true
}

// pidSockets calls fn for each TCP socket of pid until it returns true. False when pid's descriptors couldn't be
// listed or a socket's info had an unexpected size. Callers hold peerCache.
func pidSockets(pid int32, fn func(in *inSockInfo) bool) bool {
	if len(peerCache.scratch) == 0 {
		peerCache.scratch = make([]procFdInfo, 256)
	}
	var got int
	for {
		buf := peerCache.scratch
		size := len(buf) * procFdInfoSize
		r := libproc.pidInfo(pid, procPidListFDs, 0, unsafe.Pointer(&buf[0]), int32(size))
		if r <= 0 {
			return false
		}
		if int(r) < size {
			got = int(r) / procFdInfoSize
			break
		}
		if size >= procPidListFDsMaxSize*procFdInfoSize {
			return false
		}
		peerCache.scratch = make([]procFdInfo, len(buf)*2)
	}
	si := &peerCache.si
	for _, fd := range peerCache.scratch[:got] {
		if fd.Type != proxFDTypeSocket {
			continue
		}
		*si = socketFdInfo{}
		r := libproc.pidFdInfo(pid, fd.FD, procPidFDSocketInfo, unsafe.Pointer(si), int32(socketFdInfoSize))
		if r == 0 {
			continue // closed meanwhile
		}
		if int(r) != socketFdInfoSize {
			return false
		}
		if in := si.tcp(); in != nil && fn(in) {
			return true
		}
	}
	return true
}
