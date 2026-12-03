// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Bluetooth RFCOMM server (PROTOCOL 20.2): a Winsock AF_BTH socket that only bonded devices on an authenticated,
// encrypted link can open, advertised by SDP under a service UUID. Each accepted connection is bridged to a
// net.Pipe so the HTTP server gets deadlines and clean cancellation.

const (
	afBTH             = 32
	bthprotoRFCOMM    = 3
	solRFCOMM         = 3
	soBthAuthenticate = -0x7FFFFFFF // 0x80000001 as an int32
	soBthEncrypt      = 0x00000002
	btPortAny         = 0xFFFFFFFF
	nsBTH             = 16
	rnrRegister       = 0
	rnrDelete         = 2
	sockaddrBthLen    = 30 // packed SOCKADDR_BTH: u16 family · u64 address · GUID · u32 port
)

var (
	rfWS2          = windows.NewLazySystemDLL("ws2_32.dll")
	rfBind         = rfWS2.NewProc("bind")
	rfListen       = rfWS2.NewProc("listen")
	rfAccept       = rfWS2.NewProc("accept")
	rfRecv         = rfWS2.NewProc("recv")
	rfSend         = rfWS2.NewProc("send")
	rfShutdown     = rfWS2.NewProc("shutdown")
	rfSelect       = rfWS2.NewProc("select")
	rfGetsockname  = rfWS2.NewProc("getsockname")
	rfSetService   = rfWS2.NewProc("WSASetServiceW")
	rfBthAPIs      = windows.NewLazySystemDLL("BluetoothApis.dll")
	rfFirstRadio   = rfBthAPIs.NewProc("BluetoothFindFirstRadio")
	rfRadioClose   = rfBthAPIs.NewProc("BluetoothFindRadioClose")
	rfGetRadioInfo = rfBthAPIs.NewProc("BluetoothGetRadioInfo")
)

// BTAddr is a Bluetooth device address as net.Addr ("AA:BB:CC:DD:EE:FF").
type BTAddr string

func (a BTAddr) Network() string { return "bluetooth" }
func (a BTAddr) String() string  { return string(a) }

func formatBT(a uint64) string {
	return fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", byte(a>>40), byte(a>>32), byte(a>>24), byte(a>>16), byte(a>>8), byte(a))
}

// putSockaddrBth writes a packed SOCKADDR_BTH into sa.
func putSockaddrBth(sa *syscall.RawSockaddrAny, addr uint64, svc windows.GUID, port uint32) {
	b := unsafe.Slice((*byte)(unsafe.Pointer(sa)), sockaddrBthLen)
	clear(b)
	binary.LittleEndian.PutUint16(b[0:], afBTH)
	binary.LittleEndian.PutUint64(b[2:], addr)
	binary.LittleEndian.PutUint32(b[10:], svc.Data1)
	binary.LittleEndian.PutUint16(b[14:], svc.Data2)
	binary.LittleEndian.PutUint16(b[16:], svc.Data3)
	copy(b[18:26], svc.Data4[:])
	binary.LittleEndian.PutUint32(b[26:], port)
}

func sockaddrBth(sa *syscall.RawSockaddrAny) (addr uint64, port uint32) {
	b := unsafe.Slice((*byte)(unsafe.Pointer(sa)), sockaddrBthLen)
	return binary.LittleEndian.Uint64(b[2:]) & 0xFFFFFFFFFFFF, binary.LittleEndian.Uint32(b[26:])
}

type rfListener struct {
	s     windows.Handle
	local BTAddr
	qs    *windows.WSAQUERYSET // kept for deregistration
	pins  []any                // memory qs points into
	once  sync.Once
}

// ListenRFCOMM opens an RFCOMM server for the service uuid ("xxxxxxxx-xxxx-…") and registers it in SDP as name. It fails without a
// Bluetooth radio, and refuses to run if Windows won't enforce authentication and encryption.
func ListenRFCOMM(uuid, name string) (net.Listener, error) {
	service, gerr := windows.GUIDFromString("{" + uuid + "}")
	if gerr != nil {
		return nil, gerr
	}
	s, err := windows.Socket(afBTH, windows.SOCK_STREAM, bthprotoRFCOMM)
	if err != nil {
		return nil, fmt.Errorf("no Bluetooth adapter: %w", err)
	}
	fail := func(what string, err error) (net.Listener, error) {
		windows.Closesocket(s)
		return nil, fmt.Errorf("bluetooth %s: %w", what, err)
	}
	on := uint32(1)
	for _, opt := range []int32{soBthAuthenticate, soBthEncrypt} {
		if err := windows.Setsockopt(s, solRFCOMM, opt, (*byte)(unsafe.Pointer(&on)), 4); err != nil {
			return fail("security", err)
		}
	}
	var sa syscall.RawSockaddrAny
	putSockaddrBth(&sa, 0, windows.GUID{}, btPortAny)
	if r, _, e := rfBind.Call(uintptr(s), uintptr(unsafe.Pointer(&sa)), sockaddrBthLen); int32(r) != 0 {
		return fail("bind", e)
	}
	if r, _, e := rfListen.Call(uintptr(s), 4); int32(r) != 0 {
		return fail("listen", e)
	}
	n := int32(sockaddrBthLen)
	if r, _, e := rfGetsockname.Call(uintptr(s), uintptr(unsafe.Pointer(&sa)), uintptr(unsafe.Pointer(&n))); int32(r) != 0 {
		return fail("getsockname", e)
	}
	_, port := sockaddrBth(&sa)
	local := new(syscall.RawSockaddrAny)
	putSockaddrBth(local, 0, windows.GUID{}, port)
	svc := service
	inst, _ := windows.UTF16PtrFromString(name)
	csa := &windows.CSAddrInfo{LocalAddr: windows.SocketAddress{Sockaddr: local, SockaddrLength: sockaddrBthLen},
		SocketType: windows.SOCK_STREAM, Protocol: bthprotoRFCOMM}
	qs := &windows.WSAQUERYSET{ServiceInstanceName: inst, ServiceClassId: &svc, NameSpace: nsBTH, NumberOfCsAddrs: 1, SaBuffer: csa}
	qs.Size = uint32(unsafe.Sizeof(*qs))
	if r, _, e := rfSetService.Call(uintptr(unsafe.Pointer(qs)), rnrRegister, 0); int32(r) != 0 {
		return fail("SDP register", e)
	}
	return &rfListener{s: s, local: BTAddr(BluetoothRadioAddr()), qs: qs, pins: []any{local, &svc, inst, csa}}, nil
}

func (l *rfListener) Accept() (net.Conn, error) {
	for tries := 0; ; tries++ {
		var sa syscall.RawSockaddrAny
		n := int32(sockaddrBthLen)
		r, _, e := rfAccept.Call(uintptr(l.s), uintptr(unsafe.Pointer(&sa)), uintptr(unsafe.Pointer(&n)))
		if windows.Handle(r) != windows.InvalidHandle {
			addr, _ := sockaddrBth(&sa)
			return bridge(windows.Handle(r), l.local, BTAddr(formatBT(addr))), nil
		}
		switch {
		case errors.Is(e, windows.WSAEINTR) || errors.Is(e, windows.WSAENOTSOCK):
			return nil, net.ErrClosed
		case tries < 20 && (errors.Is(e, windows.WSAECONNRESET) || errors.Is(e, windows.WSAECONNABORTED) ||
			errors.Is(e, windows.WSAENOBUFS) || errors.Is(e, windows.WSAEMFILE)):
			time.Sleep(50 * time.Millisecond << min(tries, 4)) // the peer left before accept, or a brief shortage
		default:
			return nil, e // http.Server.Serve ends; the agent listens again on its next sync
		}
	}
}

func (l *rfListener) Close() error {
	l.once.Do(func() {
		rfSetService.Call(uintptr(unsafe.Pointer(l.qs)), rnrDelete, 0)
		windows.Closesocket(l.s)
	})
	return nil
}

func (l *rfListener) Addr() net.Addr { return l.local }

// rfConn is the HTTP side of the pipe, with Bluetooth addresses. Closing it closes the pipe only, so the send
// pump still delivers the response's last bytes and then ends the bridge itself on EOF; if it is stuck in send()
// on a peer that stopped reading, endLinger ends the bridge anyway (a no-op once the pumps have ended it).
type rfConn struct {
	net.Conn
	local, remote net.Addr
	end           func()
}

const endLinger = 2 * time.Second

func (c *rfConn) Close() error {
	err := c.Conn.Close()
	time.AfterFunc(endLinger, c.end)
	return err
}

func (c *rfConn) LocalAddr() net.Addr  { return c.local }
func (c *rfConn) RemoteAddr() net.Addr { return c.remote }

const sdBoth = 2

// fdSet1 is a winsock fd_set holding one socket.
type fdSet1 struct {
	count uint32
	fd    [1]windows.Handle
}

// readable waits up to d for data (or the peer closing) on s; ok false = select failed (socket gone).
func readable(s windows.Handle, d time.Duration) (ready, ok bool) {
	set := fdSet1{count: 1, fd: [1]windows.Handle{s}}
	tv := windows.Timeval{Sec: int32(d / time.Second), Usec: int32(d % time.Second / time.Microsecond)}
	r, _, _ := rfSelect.Call(0, uintptr(unsafe.Pointer(&set)), 0, 0, uintptr(unsafe.Pointer(&tv)))
	n := int32(r)
	return n > 0, n >= 0
}

// bridge pumps the socket both ways through a net.Pipe; either side closing ends both (the HTTP side through
// the send pump reading EOF, or rfConn.Close's linger timer). The socket has one owner: the handle is closed only after both pumps have left
// their recv/send (the last one out closes it), so neither can ever call into a closed handle — or one Windows
// already reused for another socket. Ending a bridge shuts the link down, which wakes a blocked send; recv only
// waits in short select() rounds, re-checking whether the bridge ended. end runs once and, whoever calls it,
// before either pump has left (leave calls it first), so the handle it shuts down is still open.
func bridge(s windows.Handle, local, remote net.Addr) net.Conn {
	a, b := net.Pipe()
	var (
		once   sync.Once
		closed atomic.Bool
		left   atomic.Int32
	)
	left.Store(2)
	end := func() { // called by a pump before it leaves: the handle is still open
		once.Do(func() {
			closed.Store(true)
			rfShutdown.Call(uintptr(s), sdBoth)
			b.Close()
		})
	}
	leave := func() {
		end()
		if left.Add(-1) == 0 {
			windows.Closesocket(s)
		}
	}
	go func() { // radio → HTTP server
		defer leave()
		buf := make([]byte, 8<<10)
		for !closed.Load() {
			ready, ok := readable(s, 500*time.Millisecond)
			if !ok {
				return
			}
			if !ready {
				continue
			}
			r, _, _ := rfRecv.Call(uintptr(s), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
			n := int32(r)
			if n <= 0 {
				return
			}
			if _, err := b.Write(buf[:n]); err != nil {
				return
			}
		}
	}()
	go func() { // HTTP server → radio
		defer leave()
		buf := make([]byte, 8<<10)
		for {
			n, err := b.Read(buf)
			for p := buf[:n]; len(p) > 0; {
				if closed.Load() {
					return
				}
				r, _, _ := rfSend.Call(uintptr(s), uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), 0)
				if int32(r) <= 0 {
					return
				}
				p = p[int32(r):]
			}
			if err != nil {
				return
			}
		}
	}()
	return &rfConn{Conn: a, local: local, remote: remote, end: end}
}

// bluetoothRadioInfo is BLUETOOTH_RADIO_INFO.
type bluetoothRadioInfo struct {
	Size         uint32
	Address      uint64
	Name         [248]uint16
	Class        uint32
	LmpSub       uint16
	Manufacturer uint16
}

// BluetoothRadioAddr is this PC's Bluetooth address ("AA:BB:CC:DD:EE:FF"), or "" without a radio.
func BluetoothRadioAddr() string {
	if rfFirstRadio.Find() != nil {
		return ""
	}
	params := uint32(4) // BLUETOOTH_FIND_RADIO_PARAMS{dwSize}
	var radio windows.Handle
	find, _, _ := rfFirstRadio.Call(uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&radio)))
	if find == 0 {
		return ""
	}
	defer rfRadioClose.Call(find)
	defer windows.CloseHandle(radio)
	info := bluetoothRadioInfo{}
	info.Size = uint32(unsafe.Sizeof(info))
	if r, _, _ := rfGetRadioInfo.Call(uintptr(radio), uintptr(unsafe.Pointer(&info))); r != 0 || info.Address == 0 {
		return ""
	}
	return formatBT(info.Address)
}
