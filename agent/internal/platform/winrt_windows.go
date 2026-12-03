// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"fmt"
	"log"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Just enough WinRT for toasts, called through raw vtables (no cgo, no go-ole):
//
//	XmlDocument.LoadXml(xml) → ToastNotification(doc) → ToastNotificationManager.CreateToastNotifierWithId(aumid).Show
//
// plus the COM class (IClassFactory → INotificationActivationCallback) that receives toast clicks.
// Interface ids and vtable slots are from windows.ui.notifications.h / windows.data.xml.dom.h
// (slots 0–5 are IUnknown + IInspectable).

var (
	combase = windows.NewLazySystemDLL("combase.dll")

	procRoInitialize           = combase.NewProc("RoInitialize")
	procRoActivateInstance     = combase.NewProc("RoActivateInstance")
	procRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	procWindowsCreateString    = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString    = combase.NewProc("WindowsDeleteString")
	procCoRegisterClassObject  = combase.NewProc("CoRegisterClassObject")

	iidIUnknown                         = mustGUID("{00000000-0000-0000-C000-000000000046}")
	iidIClassFactory                    = mustGUID("{00000001-0000-0000-C000-000000000046}")
	iidINotificationActivationCallback  = mustGUID("{53E31837-6600-4A81-9395-75CFFE746F94}")
	iidIXmlDocument                     = mustGUID("{F7F3A506-1E87-42D6-BCFB-B8C809FA5494}")
	iidIXmlDocumentIO                   = mustGUID("{6CD0E74E-EE65-4489-9EBF-CA43E87BA637}")
	iidIToastNotificationManagerStatics = mustGUID("{50AC103F-D235-4598-BBEF-98FE4D1A3AD4}")
	iidIToastNotificationFactory        = mustGUID("{04124B20-82C6-4229-B109-FD9ED4662B53}")
)

const (
	slotQueryInterface = 0
	slotRelease        = 2
	slotLoadXml        = 6 // IXmlDocumentIO
	slotCreateWithID   = 7 // IToastNotificationManagerStatics::CreateToastNotifierWithId
	slotCreateToast    = 6 // IToastNotificationFactory::CreateToastNotification
	slotShow           = 6 // IToastNotifier::Show

	sFalse            = 1
	eNoInterface      = 0x80004002
	classENoAggregate = 0x80040110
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

type hstring uintptr

func newHString(s string) (hstring, error) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h hstring
	hr, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	return h, hrErr("WindowsCreateString", hr)
}

func (h hstring) free() { procWindowsDeleteString.Call(uintptr(h)) }

func release(obj unsafe.Pointer) {
	if obj != nil {
		comCall(obj, slotRelease)
	}
}

func queryInterface(obj unsafe.Pointer, iid *windows.GUID) (unsafe.Pointer, error) {
	var out unsafe.Pointer
	hr := comCall(obj, slotQueryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hrErr("QueryInterface", hr)
}

func activationFactory(class string, iid *windows.GUID) (unsafe.Pointer, error) {
	h, err := newHString(class)
	if err != nil {
		return nil, err
	}
	defer h.free()
	var out unsafe.Pointer
	hr, _, _ := procRoGetActivationFactory.Call(uintptr(h), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hrErr("RoGetActivationFactory "+class, hr)
}

// winrtInit joins the WinRT multithreaded apartment on the calling (locked) thread and registers the
// click activator there.
func winrtInit() error {
	hr, _, _ := procRoInitialize.Call(1) // RO_INIT_MULTITHREADED
	if err := hrErr("RoInitialize", hr); err != nil {
		return err
	}
	var cookie uint32
	const clsctxLocalServer, regclsMultipleUse = 4, 1
	hr, _, _ = procCoRegisterClassObject.Call(uintptr(unsafe.Pointer(&toastCLSID)), uintptr(unsafe.Pointer(activatorFactory())),
		clsctxLocalServer, regclsMultipleUse, uintptr(unsafe.Pointer(&cookie)))
	if err := hrErr("CoRegisterClassObject", hr); err != nil {
		// Toasts still work; only clicks won't reach us.
		log.Printf("toast: %v", err)
	}
	return nil
}

// showToast shows one toast (XML payload) for the AppUserModelID. Must run on the winrtInit thread.
func showToast(appID, payload string) error {
	cls, err := newHString("Windows.Data.Xml.Dom.XmlDocument")
	if err != nil {
		return err
	}
	var doc unsafe.Pointer
	hr, _, _ := procRoActivateInstance.Call(uintptr(cls), uintptr(unsafe.Pointer(&doc)))
	cls.free()
	if err := hrErr("RoActivateInstance XmlDocument", hr); err != nil {
		return err
	}
	defer release(doc)
	docIO, err := queryInterface(doc, &iidIXmlDocumentIO)
	if err != nil {
		return err
	}
	defer release(docIO)
	x, err := newHString(payload)
	if err != nil {
		return err
	}
	hr = comCall(docIO, slotLoadXml, uintptr(x))
	x.free()
	if err := hrErr("LoadXml", hr); err != nil {
		return err
	}
	xmlDoc, err := queryInterface(doc, &iidIXmlDocument)
	if err != nil {
		return err
	}
	defer release(xmlDoc)

	factory, err := activationFactory("Windows.UI.Notifications.ToastNotification", &iidIToastNotificationFactory)
	if err != nil {
		return err
	}
	defer release(factory)
	var toast unsafe.Pointer
	if err := hrErr("CreateToastNotification", comCall(factory, slotCreateToast, uintptr(xmlDoc), uintptr(unsafe.Pointer(&toast)))); err != nil {
		return err
	}
	defer release(toast)

	mgr, err := activationFactory("Windows.UI.Notifications.ToastNotificationManager", &iidIToastNotificationManagerStatics)
	if err != nil {
		return err
	}
	defer release(mgr)
	id, err := newHString(appID)
	if err != nil {
		return err
	}
	defer id.free()
	var notifier unsafe.Pointer
	if err := hrErr("CreateToastNotifierWithId", comCall(mgr, slotCreateWithID, uintptr(id), uintptr(unsafe.Pointer(&notifier)))); err != nil {
		return err
	}
	defer release(notifier)
	return hrErr("ToastNotifier.Show", comCall(notifier, slotShow, uintptr(toast)))
}

// ---- click activator -----------------------------------------------------------------------------------

// comObject is a COM object implemented in Go: a pointer to its vtable. Both objects are static singletons
// (AddRef/Release are no-ops), kept alive by the package variables below.
type comObject struct{ vtbl *[6]uintptr }

var (
	factoryObj, callbackObj comObject
	factoryVtbl, cbVtbl     [6]uintptr
)

// activatorFactory builds (once) the IClassFactory whose instances are the INotificationActivationCallback.
func activatorFactory() *comObject {
	if factoryObj.vtbl != nil {
		return &factoryObj
	}
	one := syscall.NewCallback(func(this uintptr) uintptr { return 1 })
	qi := func(iid *windows.GUID) uintptr {
		return syscall.NewCallback(func(this unsafe.Pointer, riid *windows.GUID, out *unsafe.Pointer) uintptr {
			if *riid != iidIUnknown && *riid != *iid {
				*out = nil
				return eNoInterface
			}
			*out = this
			return 0
		})
	}
	factoryVtbl = [6]uintptr{qi(&iidIClassFactory), one, one,
		syscall.NewCallback(func(this, outer unsafe.Pointer, riid *windows.GUID, out *unsafe.Pointer) uintptr { // CreateInstance
			*out = nil
			switch {
			case outer != nil:
				return classENoAggregate
			case *riid != iidIUnknown && *riid != iidINotificationActivationCallback:
				return eNoInterface
			}
			*out = unsafe.Pointer(&callbackObj)
			return 0
		}),
		syscall.NewCallback(func(this unsafe.Pointer, lock uintptr) uintptr { return 0 }), // LockServer
	}
	cbVtbl = [6]uintptr{qi(&iidINotificationActivationCallback), one, one,
		// Activate(appUserModelId, invokedArgs, data, count): runs on an RPC thread
		syscall.NewCallback(func(this unsafe.Pointer, aumid, args *uint16, data unsafe.Pointer, count uintptr) uintptr {
			go toastClicked(windows.UTF16PtrToString(args), userInput(data, count))
			return 0
		}),
	}
	factoryObj.vtbl, callbackObj.vtbl = &factoryVtbl, &cbVtbl
	return &factoryObj
}

// userInputData is NOTIFICATION_USER_INPUT_DATA: one text box of the toast (its id and what was typed).
type userInputData struct{ key, value *uint16 }

// userInput copies the toast's text boxes (PROTOCOL 41's reply box) out of Activate's array before it returns;
// nil when there are none. At most 8 entries and 8 KiB of text each are read.
func userInput(data unsafe.Pointer, count uintptr) map[string]string {
	if data == nil || count == 0 {
		return nil
	}
	out := map[string]string{}
	for _, d := range unsafe.Slice((*userInputData)(data), min(count, 8)) {
		if d.key == nil {
			continue
		}
		v := ""
		if d.value != nil {
			v = windows.UTF16PtrToString(d.value)
		}
		if len(v) > 8<<10 {
			v = v[:8<<10]
		}
		out[windows.UTF16PtrToString(d.key)] = v
	}
	return out
}
