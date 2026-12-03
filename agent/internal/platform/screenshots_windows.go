// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PC screenshots on Windows (PROTOCOL 31): the Screenshots known folder, the Snipping Tool's clipboard image, the
// lock / secure desktop check, Explorer's Quick Access pin and "show in folder".

var (
	shell32ss = windows.NewLazySystemDLL("shell32.dll")

	procGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")
	procGetClipboardOwner          = user32.NewProc("GetClipboardOwner")
	procOpenInputDesktop           = user32.NewProc("OpenInputDesktop")
	procCloseDesktop               = user32.NewProc("CloseDesktop")
	procGetUserObjectInformationW  = user32.NewProc("GetUserObjectInformationW")
	procILCreateFromPathW          = shell32ss.NewProc("ILCreateFromPathW")
	procILFree                     = shell32ss.NewProc("ILFree")
	procSHOpenFolderAndSelectItems = shell32ss.NewProc("SHOpenFolderAndSelectItems")
)

const cfDIBV5 = 17

// ownImageSeq is the clipboard sequence number right after Orbit's own last image write (SetClipboardImage), so
// the screenshot watcher doesn't take a phone's screenshot (or an island Copy) for a new one.
var ownImageSeq atomic.Uint32

func noteOwnImage() { ownImageSeq.Store(ClipboardSeq()) }

// ScreenshotDirs is the user's Screenshots folder (FOLDERID_Screenshots: PrtSc with Win, the Snipping Tool's
// auto-save), wherever they moved it.
func ScreenshotDirs() []string {
	p, err := windows.KnownFolderPath(windows.FOLDERID_Screenshots, 0)
	if err != nil || p == "" {
		p = filepath.Join(PicturesDir(), "Screenshots")
	}
	return []string{p}
}

// IsSystemScreenshot: every new PNG in the Screenshots folder is one.
func IsSystemScreenshot(path string) bool {
	name := filepath.Base(path)
	return !strings.HasPrefix(name, ".") && strings.EqualFold(filepath.Ext(name), ".png")
}

// ClipboardSeq is GetClipboardSequenceNumber (0 when the window station doesn't allow it).
func ClipboardSeq() uint32 {
	r, _, _ := procGetClipboardSequenceNumber.Call()
	return uint32(r)
}

// ClipboardShot returns the clipboard's image when a screenshot tool put it there (the clipboard owner's process
// is the Snipping Tool, the Win+Shift+S overlay or Snip & Sketch) and Orbit didn't; nil otherwise. seq is the
// sequence number it was read at. Private clips (password managers' markers) are never read.
func ClipboardShot() (img image.Image, seq uint32, err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	seq = ClipboardSeq()
	if seq != 0 && seq == ownImageSeq.Load() {
		return nil, seq, nil
	}
	owner, _, _ := procGetClipboardOwner.Call()
	if owner == 0 {
		return nil, seq, nil
	}
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(owner), &pid)
	if !IsScreenshotTool(processPath(pid)) {
		return nil, seq, nil
	}
	if err := openClipboard(); err != nil {
		return nil, seq, err
	}
	defer procCloseClipboard.Call()
	f := clipFormats()
	if formatAvailable(f.exclude) || formatAvailable(f.ignore) || dwordIsZero(f.history) || dwordIsZero(f.cloud) {
		return nil, seq, nil
	}
	pngFormat, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(wstr("PNG"))))
	if formatAvailable(pngFormat) {
		if b := clipBytes(pngFormat, 25<<20); len(b) > 8 {
			if im, err := decodeClipPNG(b); err == nil {
				return im, seq, nil
			}
		}
	}
	for _, cf := range []uintptr{cfDIBV5, cfDIB} {
		if !formatAvailable(cf) {
			continue
		}
		b := clipBytes(cf, 4*MaxClipboardPixels+1024)
		if b == nil {
			continue
		}
		im, err := DecodeDIB(b)
		if err != nil {
			return nil, seq, err
		}
		return im, seq, nil
	}
	return nil, seq, nil
}

// clipBytes copies clipboard format f (≤ max bytes) out of the open clipboard; nil when absent or larger.
func clipBytes(f uintptr, max int) []byte {
	h, _, _ := procGetClipboardData.Call(f)
	if h == 0 {
		return nil
	}
	size, _, _ := procGlobalSize.Call(h)
	if size == 0 || int(size) > max {
		return nil
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return nil
	}
	defer procGlobalUnlock.Call(h)
	return bytes.Clone(unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), int(size)))
}

// ScreenLocked: the input desktop isn't the user's "Default" desktop (the lock screen, UAC's secure desktop,
// Ctrl+Alt+Del), or this process can't even open it (which only happens on those).
func ScreenLocked() bool {
	const desktopReadObjects = 0x0001
	h, _, _ := procOpenInputDesktop.Call(0, 0, desktopReadObjects)
	if h == 0 {
		return true
	}
	defer procCloseDesktop.Call(h)
	const uoiName = 2
	buf := make([]uint16, 64)
	var need uint32
	if r, _, _ := procGetUserObjectInformationW.Call(h, uoiName, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2),
		uintptr(unsafe.Pointer(&need))); r == 0 {
		return true
	}
	return !strings.EqualFold(windows.UTF16ToString(buf), "Default")
}

// ShowInFolder opens the file's folder in Explorer with the file selected (as `explorer /select,`).
func ShowInFolder(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	return withCOM(func() error {
		pidl, _, _ := procILCreateFromPathW.Call(uintptr(unsafe.Pointer(wstr(abs))))
		if pidl == 0 {
			return errors.New("show in folder: no such item")
		}
		defer procILFree.Call(pidl)
		if hr, _, _ := procSHOpenFolderAndSelectItems.Call(pidl, 0, 0, 0); int32(hr) < 0 {
			return fmt.Errorf("SHOpenFolderAndSelectItems: 0x%08x", uint32(hr))
		}
		return nil
	})
}

// PinFolder pins dir to (or unpins it from) Explorer's Quick Access with the shell verbs "pintohome" and
// "unpinfromhome", which Windows registers on folders.
func PinFolder(dir string, pin bool) error {
	verb := "pintohome"
	if !pin {
		verb = "unpinfromhome"
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		if pin {
			return errors.New("pin: not a folder")
		}
	}
	return withCOM(func() error {
		return windows.ShellExecute(0, wstr(verb), wstr(dir), nil, nil, windows.SW_HIDE)
	})
}
