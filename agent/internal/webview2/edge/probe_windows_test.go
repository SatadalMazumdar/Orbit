//go:build windows

package edge

import (
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"orbit/internal/webview2/loader"
)

// TestProbeEmbed creates a real WebView2 controller in a hidden window through the pure-Go loader. It needs a
// Windows desktop with the WebView2 Runtime, so it only runs with ORBIT_PROBE=1:
//
//	GOOS=windows go test -c -o webview2-probe.test.exe ./internal/webview2/edge
//	ORBIT_PROBE=1 webview2-probe.test.exe -test.run TestProbeEmbed -test.v
func TestProbeEmbed(t *testing.T) {
	if os.Getenv("ORBIT_PROBE") != "1" {
		t.Skip("set ORBIT_PROBE=1 to probe this machine")
	}
	rt, err := loader.Find()
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	t.Logf("runtime %s at %s", rt.Version, rt.DLL)

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatalf("CoInitializeEx: %v", err)
	}
	defer windows.CoUninitialize()
	user32 := windows.NewLazySystemDLL("user32.dll")
	cls, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, e := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(cls)), 0, 0, 0, 0, 320, 240, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatalf("CreateWindowEx: %v", e)
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)

	timer := time.AfterFunc(60*time.Second, func() { t.Error("timed out"); os.Exit(1) })
	defer timer.Stop()
	c := NewChromium()
	c.DataPath = t.TempDir()
	start := time.Now()
	if !c.Embed(hwnd) {
		t.Fatal("Embed failed")
	}
	if c.controller == nil || c.webview == nil {
		t.Fatal("no controller")
	}
	t.Logf("controller ready in %v", time.Since(start).Round(time.Millisecond))
	c.controller.vtbl.Close.Call(uintptr(unsafe.Pointer(c.controller)))
}

// The permission handler reads which permission is asked for (an out parameter) and answers what SetPermission
// said for that kind. A fake event-args object stands in for WebView2's, so this runs on any Windows machine.
func TestPermissionRequestedReadsKind(t *testing.T) {
	asked := CoreWebView2PermissionKindUnknownPermission
	put := CoreWebView2PermissionState(99)
	args := &iCoreWebView2PermissionRequestedEventArgs{vtbl: &iCoreWebView2PermissionRequestedEventArgsVtbl{
		GetPermissionKind: NewComProc(func(this uintptr, kind *CoreWebView2PermissionKind) uintptr {
			if kind == nil {
				return 0x80004003 // E_POINTER
			}
			*kind = asked
			return 0
		}),
		PutState: NewComProc(func(this uintptr, state uintptr) uintptr {
			put = CoreWebView2PermissionState(state)
			return 0
		}),
	}}
	e := &Chromium{permissions: map[CoreWebView2PermissionKind]CoreWebView2PermissionState{}}
	e.SetPermission(CoreWebView2PermissionKindCamera, CoreWebView2PermissionStateDeny)
	e.SetPermission(CoreWebView2PermissionKindMicrophone, CoreWebView2PermissionStateAllow)
	for kind, want := range map[CoreWebView2PermissionKind]CoreWebView2PermissionState{
		CoreWebView2PermissionKindCamera:      CoreWebView2PermissionStateDeny,
		CoreWebView2PermissionKindMicrophone:  CoreWebView2PermissionStateAllow,
		CoreWebView2PermissionKindGeolocation: CoreWebView2PermissionStateDefault, // nothing set for it
	} {
		asked, put = kind, 99
		e.PermissionRequested(nil, args)
		if put != want {
			t.Errorf("kind %d: answered %d, want %d", kind, put, want)
		}
	}
}
