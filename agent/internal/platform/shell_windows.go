// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// AppUserModelID, shortcuts and the Jump List (see shell.go). Plain COM through vtables, like the rest of the
// package: IShellLinkW + IPropertyStore + IPersistFile for links, ICustomDestinationList for the Jump List.

var (
	procSetCurrentProcessExplicitAppUserModelID = windows.NewLazySystemDLL("shell32.dll").NewProc("SetCurrentProcessExplicitAppUserModelID")
	procPropVariantClear                        = windows.NewLazySystemDLL("ole32.dll").NewProc("PropVariantClear")

	iidIPropertyStore        = mustGUID("{886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99}")
	clsidDestinationList     = mustGUID("{77F10CF0-3DB5-4966-B520-B7C54FD35ED6}")
	iidICustomDestList       = mustGUID("{6332DEBF-87B5-4670-90C0-5E57B408A49E}")
	clsidEnumerableObjColl   = mustGUID("{2D3468C1-36A7-43B6-AC24-D3F02FD9607A}")
	iidIObjectCollection     = mustGUID("{5632B1A4-E38A-400A-928A-D4CD63230295}")
	iidIObjectArray          = mustGUID("{92CA9DCD-5622-4BBA-A805-5E9F541BD8C9}")
	pkeyAppUserModelID       = propertyKey{mustGUID("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}"), 5}
	pkeyTitle                = propertyKey{mustGUID("{F29F85E0-4FF9-1068-AB91-08002B27B3D9}"), 2}
	errJumpListUnsupported   = errors.New("jump list unavailable")
	jumpCategory             = "Devices"
	maxJumpDevices           = 8
	shortcutDescriptionsOld  = []string{"", appName} // what older versions wrote: replaced by ShortcutDescription
	pinnedShortcutSubfolders = []string{`Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar`,
		`Microsoft\Internet Explorer\Quick Launch\User Pinned\StartMenu`}
)

const (
	slotShellLinkGetPath        = 3 // IShellLinkW
	slotShellLinkGetDescription = 6
	slotShellLinkGetArguments   = 10
	slotShellLinkSetArguments   = 11
	slotPropStoreGetValue       = 5 // IPropertyStore
	slotPropStoreSetValue       = 6
	slotPropStoreCommit         = 7
	slotPersistFileLoad         = 5 // IPersistFile
	slotCDLSetAppID             = 3 // ICustomDestinationList
	slotCDLBeginList            = 4
	slotCDLAppendCategory       = 5
	slotCDLAddUserTasks         = 7
	slotCDLCommitList           = 8
	slotCDLDeleteList           = 10
	slotCDLAbortList            = 11
	slotObjArrayGetCount        = 3 // IObjectArray
	slotObjArrayGetAt           = 4
	slotObjCollAddObject        = 5 // IObjectCollection

	vtLPWSTR      = 31
	stgmRead      = 0
	stgmReadWrite = 2
	clsctxInproc  = 1
	maxLinkText   = 1024
	jumpTitleMax  = 60
)

type propertyKey struct {
	fmtid windows.GUID
	pid   uint32
}

// propVariant is PROPVARIANT (24 bytes on 64-bit): only VT_LPWSTR is used here.
type propVariant struct {
	vt  uint16
	_   [3]uint16
	ptr unsafe.Pointer
	_   uintptr
}

// SetProcessAppID gives this process the explicit AppUserModelID so its windows group with the Start menu
// shortcut, a pinned taskbar icon and the toasts. Call before the first window exists.
func SetProcessAppID() {
	if Packaged() {
		return // the package's AppUserModelID already is the process's
	}
	if err := procSetCurrentProcessExplicitAppUserModelID.Find(); err != nil {
		return
	}
	if hr, _, _ := procSetCurrentProcessExplicitAppUserModelID.Call(uintptr(unsafe.Pointer(wstr(AppID)))); int32(hr) < 0 {
		log.Printf("app id: %v", hrErr("SetCurrentProcessExplicitAppUserModelID", hr))
	}
}

func coCreate(clsid, iid *windows.GUID) (unsafe.Pointer, error) {
	var p unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(clsid)), 0, clsctxInproc, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&p)))
	return p, hrErr("CoCreateInstance", hr)
}

// setLinkString sets a string property on a link's property store (not committed).
func setLinkString(ps unsafe.Pointer, key *propertyKey, val string) error {
	pv := propVariant{vt: vtLPWSTR, ptr: unsafe.Pointer(wstr(val))}
	err := hrErr("IPropertyStore.SetValue", comCall(ps, slotPropStoreSetValue, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&pv))))
	runtime.KeepAlive(pv.ptr)
	return err
}

// linkString reads a string property ("" when unset or not a string).
func linkString(ps unsafe.Pointer, key *propertyKey) string {
	var pv propVariant
	if int32(comCall(ps, slotPropStoreGetValue, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&pv)))) < 0 {
		return ""
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&pv)))
	if pv.vt != vtLPWSTR || pv.ptr == nil {
		return ""
	}
	return windows.UTF16PtrToString((*uint16)(pv.ptr))
}

// linkText calls one of IShellLinkW's Get…(buf, cch) methods (GetPath also takes WIN32_FIND_DATAW* and flags).
func linkText(sl unsafe.Pointer, slot int) string {
	buf := make([]uint16, maxLinkText)
	args := []uintptr{uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))}
	if slot == slotShellLinkGetPath {
		args = append(args, 0, 0)
	}
	if int32(comCall(sl, slot, args...)) < 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// setAppIDOnLink sets PKEY_AppUserModel_ID on a link (and commits the property store).
func setAppIDOnLink(sl unsafe.Pointer) error {
	ps, err := queryInterface(sl, &iidIPropertyStore)
	if err != nil {
		return err
	}
	defer release(ps)
	if err := setLinkString(ps, &pkeyAppUserModelID, AppID); err != nil {
		return err
	}
	return hrErr("IPropertyStore.Commit", comCall(ps, slotPropStoreCommit))
}

// linkInfo is what fixShortcut needs to know about a .lnk.
type linkInfo struct {
	target, appID, desc string
}

// fixShortcut gives lnk Orbit's AppUserModelID if it points to exe and has none (or another one); the Start menu
// shortcut (desc true) also gets the current description. Reports whether it wrote the file. Needs COM. Every link
// is first read read-only (other apps' pins may be read-only files); only Orbit's own is reopened for writing.
func fixShortcut(lnk, exe string, desc bool) (bool, error) {
	var info linkInfo
	if err := withLink(lnk, stgmRead, func(sl, _ unsafe.Pointer) error { info = readLink(sl); return nil }); err != nil {
		return false, err
	}
	if !strings.EqualFold(filepath.Clean(info.target), filepath.Clean(exe)) {
		return false, nil
	}
	newDesc := desc && descOutdated(info.desc)
	if info.appID == AppID && !newDesc {
		return false, nil
	}
	return true, withLink(lnk, stgmReadWrite, func(sl, pf unsafe.Pointer) error {
		if t := readLink(sl).target; !strings.EqualFold(filepath.Clean(t), filepath.Clean(exe)) {
			return fmt.Errorf("shortcut %s changed while updating it", filepath.Base(lnk))
		}
		if info.appID != AppID {
			if err := setAppIDOnLink(sl); err != nil {
				return err
			}
		}
		if newDesc {
			if err := hrErr("IShellLink.SetDescription", comCall(sl, slotShellLinkSetDescription, uintptr(unsafe.Pointer(wstr(ShortcutDescription))))); err != nil {
				return err
			}
		}
		return hrErr("IPersistFile.Save", comCall(pf, slotPersistFileSave, 0, 1)) // NULL = the loaded file
	})
}

// withLink loads lnk into a fresh ShellLink object in the given STGM mode and runs f on it. Needs COM.
func withLink(lnk string, mode uintptr, f func(sl, pf unsafe.Pointer) error) error {
	sl, err := coCreate(&clsidShellLink, &iidIShellLinkW)
	if err != nil {
		return err
	}
	defer release(sl)
	pf, err := queryInterface(sl, &iidIPersistFile)
	if err != nil {
		return err
	}
	defer release(pf)
	if err := hrErr("IPersistFile.Load", comCall(pf, slotPersistFileLoad, uintptr(unsafe.Pointer(wstr(lnk))), mode)); err != nil {
		return err
	}
	return f(sl, pf)
}

// descOutdated: the Start menu shortcut still has what an older version wrote.
func descOutdated(d string) bool {
	for _, old := range shortcutDescriptionsOld {
		if d == old {
			return true
		}
	}
	return false
}

func readLink(sl unsafe.Pointer) linkInfo {
	info := linkInfo{target: linkText(sl, slotShellLinkGetPath), desc: linkText(sl, slotShellLinkGetDescription)}
	if ps, err := queryInterface(sl, &iidIPropertyStore); err == nil {
		info.appID = linkString(ps, &pkeyAppUserModelID)
		release(ps)
	}
	return info
}

// readShortcut loads lnk read-only (probe and tests).
func readShortcut(lnk string) (info linkInfo, err error) {
	err = withCOM(func() error {
		sl, err := coCreate(&clsidShellLink, &iidIShellLinkW)
		if err != nil {
			return err
		}
		defer release(sl)
		pf, err := queryInterface(sl, &iidIPersistFile)
		if err != nil {
			return err
		}
		defer release(pf)
		if err := hrErr("IPersistFile.Load", comCall(pf, slotPersistFileLoad, uintptr(unsafe.Pointer(wstr(lnk))), stgmRead)); err != nil {
			return err
		}
		info = readLink(sl)
		return nil
	})
	return info, err
}

// FixShortcuts gives the Start menu shortcut and the user's pinned Orbit shortcuts (taskbar, Start on Windows 10)
// Orbit's AppUserModelID when they lack it, so they keep grouping with the window after SetProcessAppID, and
// updates the Start menu description. Only links that point to exe are touched. Returns how many were written.
func FixShortcuts(exe string) int {
	paths := []string{shortcutPath()}
	if roaming := knownFolder("APPDATA", windows.FOLDERID_RoamingAppData); roaming != "" {
		for _, sub := range pinnedShortcutSubfolders {
			m, _ := filepath.Glob(filepath.Join(roaming, sub, "*.lnk"))
			paths = append(paths, m...)
		}
	}
	n := 0
	_ = withCOM(func() error {
		for i, p := range paths {
			if _, err := os.Stat(p); err != nil {
				continue
			}
			wrote, err := fixShortcut(p, exe, i == 0)
			if err != nil {
				log.Printf("shortcut %s: %v", filepath.Base(p), err)
				continue
			}
			if wrote {
				log.Printf("shortcut %s: AppUserModelID set", filepath.Base(p))
				n++
			}
		}
		return nil
	})
	return n
}

// ---- Jump List -----------------------------------------------------------------------------------------

// newJumpLink is one Jump List entry: a link to exe with the item's arguments, title and tooltip.
func newJumpLink(exe string, it JumpItem) (unsafe.Pointer, error) {
	sl, err := coCreate(&clsidShellLink, &iidIShellLinkW)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			release(sl)
		}
	}()
	for _, set := range []struct {
		slot      int
		what, val string
	}{
		{slotShellLinkSetPath, "SetPath", exe},
		{slotShellLinkSetArguments, "SetArguments", it.Args},
		{slotShellLinkSetWorkingDir, "SetWorkingDirectory", filepath.Dir(exe)},
		{slotShellLinkSetDescription, "SetDescription", CleanDisplay(it.Desc, 200)},
	} {
		if err := hrErr("IShellLink."+set.what, comCall(sl, set.slot, uintptr(unsafe.Pointer(wstr(set.val))))); err != nil {
			return nil, err
		}
	}
	if err := hrErr("IShellLink.SetIconLocation", comCall(sl, slotShellLinkSetIcon, uintptr(unsafe.Pointer(wstr(exe))), 0)); err != nil {
		return nil, err
	}
	ps, err := queryInterface(sl, &iidIPropertyStore)
	if err != nil {
		return nil, err
	}
	defer release(ps)
	if err := setLinkString(ps, &pkeyTitle, CleanDisplay(it.Title, jumpTitleMax)); err != nil {
		return nil, err
	}
	if err := hrErr("IPropertyStore.Commit", comCall(ps, slotPropStoreCommit)); err != nil {
		return nil, err
	}
	ok = true
	return sl, nil
}

// newCollection builds an IObjectCollection of links for items (skipping those whose Args are in skip).
func newCollection(exe string, items []JumpItem, skip map[string]bool) (coll unsafe.Pointer, n int, err error) {
	coll, err = coCreate(&clsidEnumerableObjColl, &iidIObjectCollection)
	if err != nil {
		return nil, 0, err
	}
	for _, it := range items {
		if skip[it.Args] {
			continue
		}
		sl, err := newJumpLink(exe, it)
		if err != nil {
			release(coll)
			return nil, 0, err
		}
		hr := comCall(coll, slotObjCollAddObject, uintptr(sl))
		release(sl) // the collection holds its own reference
		if err := hrErr("IObjectCollection.AddObject", hr); err != nil {
			release(coll)
			return nil, 0, err
		}
		n++
	}
	return coll, n, nil
}

// removedArgs reads the arguments of the links in an IObjectArray (GetRemovedDestinations / BeginList).
func removedArgs(arr unsafe.Pointer) []string {
	var count uint32
	if arr == nil || int32(comCall(arr, slotObjArrayGetCount, uintptr(unsafe.Pointer(&count)))) < 0 {
		return nil
	}
	var out []string
	for i := range count {
		var sl unsafe.Pointer
		if int32(comCall(arr, slotObjArrayGetAt, uintptr(i), uintptr(unsafe.Pointer(&iidIShellLinkW)), uintptr(unsafe.Pointer(&sl)))) < 0 || sl == nil {
			continue
		}
		if a := linkText(sl, slotShellLinkGetArguments); a != "" {
			out = append(out, a)
		}
		release(sl)
	}
	return out
}

// SetJumpList replaces Orbit's Jump List: tasks under Tasks, devices (at most 8) under "Devices". Entries the user
// removed from Devices come back in removed (by Args) and are left out, as Windows requires.
func SetJumpList(tasks, devices []JumpItem) (removed []string, err error) {
	exe, err := launchExe()
	if err != nil {
		return nil, err
	}
	return setJumpList(AppUserModelID(), exe, tasks, devices)
}

func setJumpList(appID, exe string, tasks, devices []JumpItem) (removed []string, err error) {
	if len(devices) > maxJumpDevices {
		devices = devices[:maxJumpDevices]
	}
	err = withCOM(func() error {
		cdl, err := coCreate(&clsidDestinationList, &iidICustomDestList)
		if err != nil {
			return fmt.Errorf("%w: %v", errJumpListUnsupported, err)
		}
		defer release(cdl)
		if err := hrErr("SetAppID", comCall(cdl, slotCDLSetAppID, uintptr(unsafe.Pointer(wstr(appID))))); err != nil {
			return err
		}
		var slots uint32
		var arr unsafe.Pointer
		if err := hrErr("BeginList", comCall(cdl, slotCDLBeginList, uintptr(unsafe.Pointer(&slots)),
			uintptr(unsafe.Pointer(&iidIObjectArray)), uintptr(unsafe.Pointer(&arr)))); err != nil {
			return err
		}
		removed = removedArgs(arr)
		release(arr)
		committed := false
		defer func() {
			if !committed {
				comCall(cdl, slotCDLAbortList)
			}
		}()
		skip := map[string]bool{}
		for _, a := range removed {
			skip[a] = true
		}
		if len(devices) > 0 {
			coll, n, err := newCollection(exe, devices, skip)
			if err != nil {
				return err
			}
			hr := uintptr(0)
			if n > 0 {
				hr = comCall(cdl, slotCDLAppendCategory, uintptr(unsafe.Pointer(wstr(jumpCategory))), uintptr(coll))
			}
			release(coll)
			if int32(hr) < 0 {
				// E_ACCESSDENIED: the user turned off "Show recently opened items in Start, Jump Lists…";
				// custom categories need it, tasks don't.
				if uint32(hr) != eAccessDenied {
					log.Printf("jump list: %v", hrErr("AppendCategory", hr))
				}
			}
		}
		coll, _, err := newCollection(exe, tasks, nil)
		if err != nil {
			return err
		}
		hr := comCall(cdl, slotCDLAddUserTasks, uintptr(coll))
		release(coll)
		if err := hrErr("AddUserTasks", hr); err != nil {
			return err
		}
		if err := hrErr("CommitList", comCall(cdl, slotCDLCommitList)); err != nil {
			return err
		}
		committed = true
		return nil
	})
	return removed, err
}

// ClearJumpList deletes Orbit's Jump List (uninstall).
func ClearJumpList() error { return deleteJumpList(AppID) }

func deleteJumpList(appID string) error {
	return withCOM(func() error {
		cdl, err := coCreate(&clsidDestinationList, &iidICustomDestList)
		if err != nil {
			return err
		}
		defer release(cdl)
		return hrErr("DeleteList", comCall(cdl, slotCDLDeleteList, uintptr(unsafe.Pointer(wstr(appID)))))
	})
}

// OpenShellSettings opens one of ShellPages (Settings app) through the shell.
func OpenShellSettings(page string) error {
	uri, ok := ShellPages[page]
	if !ok {
		return fmt.Errorf("unknown settings page %q", page)
	}
	return shellOpen(uri, "")
}
