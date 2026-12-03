// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package loader

import (
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// envHandler is a well-behaved COM ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler around the
// caller's handler, as WebView2Loader.dll passes its own wrapper too: the runtime queries the handler's interfaces,
// and go-webview2's handlers answer every QueryInterface with S_OK without returning a pointer.
type envHandler struct {
	vtbl  *envHandlerVtbl
	inner *comObject // the caller's handler
	refs  atomic.Int32
}

// comObject is any COM object: a pointer to its vtable (IUnknown's 3 methods, then the interface's).
type comObject struct{ vtbl *[4]uintptr }

type envHandlerVtbl struct {
	QueryInterface, AddRef, Release, Invoke uintptr
}

var (
	iidIUnknown       = windows.GUID{Data1: 0x00000000, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidEnvCompleted   = windows.GUID{Data1: 0x4E8A3389, Data2: 0xC9D8, Data3: 0x4BD2, Data4: [8]byte{0xB6, 0xB5, 0x12, 0x4F, 0xEE, 0x6C, 0xC1, 0x4D}}
	envHandlerMethods = sync.OnceValue(func() *envHandlerVtbl {
		return &envHandlerVtbl{
			QueryInterface: syscall.NewCallback(envQueryInterface),
			AddRef:         syscall.NewCallback(envAddRef),
			Release:        syscall.NewCallback(envRelease),
			Invoke:         syscall.NewCallback(envInvoke),
		}
	})
	// live keeps every wrapper reachable for the Go garbage collector, for good: the runtime may call it at any
	// time, and one 40-byte wrapper per opened window is nothing.
	live sync.Map // *envHandler → struct{}
)

const (
	sOK          = 0
	eNoInterface = 0x80004002
	ePointer     = 0x80004003
)

func newEnvHandler(inner *comObject) *envHandler {
	h := &envHandler{vtbl: envHandlerMethods(), inner: inner}
	h.refs.Store(1) // the caller's reference, dropped after the create call
	live.Store(h, struct{}{})
	return h
}

func envQueryInterface(this *envHandler, riid *windows.GUID, out *uintptr) uintptr {
	if out == nil {
		return ePointer
	}
	if riid != nil && (*riid == iidIUnknown || *riid == iidEnvCompleted) {
		this.refs.Add(1)
		*out = uintptr(unsafe.Pointer(this))
		return sOK
	}
	*out = 0
	return eNoInterface
}

func envAddRef(this *envHandler) uintptr { return uintptr(this.refs.Add(1)) }

func envRelease(this *envHandler) uintptr {
	return uintptr(this.refs.Add(-1))
}

// envInvoke forwards (HRESULT, ICoreWebView2Environment*) to the caller's handler.
func envInvoke(this *envHandler, result, env uintptr) uintptr {
	r, _, _ := syscall.SyscallN(this.inner.vtbl[3], uintptr(unsafe.Pointer(this.inner)), result, env)
	return r
}
