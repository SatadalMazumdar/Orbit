// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package audio

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Minimal COM plumbing for Core Audio, called through raw vtables (no cgo, no go-ole). Vtable slots are
// counted from the interface declarations in mmdeviceapi.h / audioclient.h / devicetopology.h / ks.h
// (slots 0–2 are IUnknown).

var (
	ole32                = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32.NewProc("CoUninitialize")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree    = ole32.NewProc("CoTaskMemFree")
	procPropVariantClear = ole32.NewProc("PropVariantClear")

	clsidMMDeviceEnumerator = mustGUID("{BCDE0395-E52F-467C-8E3D-C4579291692E}")
	iidIMMDeviceEnumerator  = mustGUID("{A95664D2-9614-4F35-A746-DE8DB63617E6}")
	iidIDeviceTopology      = mustGUID("{2A07407E-6497-4A18-9787-32F79BD0D98F}")
	iidIAudioClient         = mustGUID("{1CB9AD4C-DBFA-4C32-B178-C2F568A703B2}")
	iidIAudioCaptureClient  = mustGUID("{C8ADBD64-E71E-48A0-A4DE-185C395CD317}")
	iidIAudioRenderClient   = mustGUID("{F294ACFC-3146-4483-A7BF-ADDCA7C260E2}")

	// Undocumented IPolicyConfig (Windows 7, 8 and 10 RS1+ / 11), the interface the Sound control panel
	// uses to change the default endpoint. Same ids as EarTrumpet (Interop/MMDeviceAPI/IPolicyConfig.cs,
	// PolicyConfigClient.cs) and SoundSwitch.
	clsidPolicyConfigClient = mustGUID("{870AF99C-171D-4F9E-AF0D-E63DF40C2BC9}")
	iidIPolicyConfig        = mustGUID("{F8679F50-850A-41CF-9C72-430F290290C8}")
)

const (
	clsctxAll           = 0x17
	coinitMultithreaded = 0x0
	rpcEChangedMode     = 0x80010106
	eNotFound           = 0x80070490 // HRESULT_FROM_WIN32(ERROR_NOT_FOUND)

	slotQueryInterface = 0
	slotRelease        = 2

	// IMMDeviceEnumerator
	slotEnumAudioEndpoints      = 3
	slotGetDefaultAudioEndpoint = 4
	slotGetDevice               = 5
	// IMMDeviceCollection
	slotCollGetCount = 3
	slotCollItem     = 4
	// IMMDevice
	slotDevActivate          = 3
	slotDevOpenPropertyStore = 4
	slotDevGetID             = 5
	slotDevGetState          = 6
	// IPropertyStore
	slotPSGetCount = 3
	slotPSGetAt    = 4
	slotPSGetValue = 5
	// IDeviceTopology
	slotTopoGetConnectorCount = 3
	slotTopoGetConnector      = 4
	// IConnector
	slotConnGetDeviceIDConnectedTo = 10
	// IPolicyConfig
	slotSetDefaultEndpoint = 13

	eRender  = 0
	eCapture = 1

	eConsole        = 0
	eMultimedia     = 1
	eCommunications = 2

	stateActive     = 0x1
	stateNotPresent = 0x4
	stateUnplugged  = 0x8
	stateMaskAll    = 0xF

	vtUI4    = 19
	vtLPWSTR = 31
	vtCLSID  = 72
)

func mustGUID(s string) windows.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return g
}

func hrErr(what string, hr uintptr) error {
	if int32(hr) >= 0 {
		return nil
	}
	return fmt.Errorf("%s: %w (0x%08X)", what, syscall.Errno(hr), uint32(hr))
}

// comCall calls vtable slot method of obj. uintptrescapes keeps pointers passed as uintptr arguments (out
// parameters) on the heap and alive during the call: without it a stack copy in the call left the callee
// writing to the old stack and the out variable nil.
//
//go:uintptrescapes
func comCall(obj unsafe.Pointer, method int, args ...uintptr) uintptr {
	fn := *(*uintptr)(unsafe.Add(*(*unsafe.Pointer)(obj), method*int(unsafe.Sizeof(uintptr(0)))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

func release(obj unsafe.Pointer) {
	if obj != nil {
		comCall(obj, slotRelease)
	}
}

func coTaskString(p *uint16) string {
	if p == nil {
		return ""
	}
	s := windows.UTF16PtrToString(p)
	procCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return s
}

// withCOM runs f on a locked OS thread inside the multithreaded apartment and turns panics into errors.
func withCOM(f func() error) (err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("audio: panic: %v", r)
		}
	}()
	if uninit, err := coInit(); err != nil {
		return err
	} else if uninit {
		defer procCoUninitialize.Call()
	}
	return f()
}

// coInit joins the MTA on the current (locked) thread. uninit reports whether CoUninitialize is owed.
func coInit() (uninit bool, err error) {
	hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	switch {
	case int32(hr) >= 0: // S_OK, S_FALSE
		return true, nil
	case uint32(hr) == rpcEChangedMode: // thread is already an STA; the Core Audio objects are free-threaded
		return false, nil
	}
	return false, hrErr("CoInitializeEx", hr)
}

func coCreate(clsid, iid *windows.GUID) (unsafe.Pointer, error) {
	var out unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(clsid)), 0, clsctxAll,
		uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hrErr("CoCreateInstance "+clsid.String(), hr)
}

// propKey is PROPERTYKEY.
type propKey struct {
	fmtid windows.GUID
	pid   uint32
}

// propVariant is PROPVARIANT on 64-bit Windows (24 bytes); only the first union word is read.
type propVariant struct {
	vt  uint16
	_   [3]uint16
	val [2]uintptr
}

func (v *propVariant) clear() { procPropVariantClear.Call(uintptr(unsafe.Pointer(v))) }

// value returns a string / GUID string / uint32 value of the variant, or nil for other types.
func (v *propVariant) value() any {
	switch v.vt {
	case vtLPWSTR:
		return windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&v.val[0])))
	case vtCLSID:
		if g := *(**windows.GUID)(unsafe.Pointer(&v.val[0])); g != nil {
			return g.String()
		}
	case vtUI4:
		return *(*uint32)(unsafe.Pointer(&v.val[0]))
	}
	return nil
}

var (
	pkeyDeviceFriendlyName          = propKey{mustGUID("{A45C254E-DF1C-4EFD-8020-67D146A850E0}"), 14}
	pkeyDeviceDeviceDesc            = propKey{mustGUID("{A45C254E-DF1C-4EFD-8020-67D146A850E0}"), 2}
	pkeyDeviceInterfaceFriendlyName = propKey{mustGUID("{026E516E-B814-414B-83CD-856D6FEF4822}"), 2}
	pkeyDeviceContainerID           = propKey{mustGUID("{8C7ED206-3F8A-4827-B3AB-AE9E1FAEFC6C}"), 2}
)

// propString reads one property as a string ("" when missing or of another type).
func propString(store unsafe.Pointer, key *propKey) string {
	var v propVariant
	if int32(comCall(store, slotPSGetValue, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&v)))) < 0 {
		return ""
	}
	defer v.clear()
	s, _ := v.value().(string)
	return s
}
