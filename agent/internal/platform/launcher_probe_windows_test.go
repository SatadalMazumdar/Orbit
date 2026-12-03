// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

// TestLauncherProbe exercises the quick launcher (PROTOCOL 23.4) on the real desktop: the hotkey presets (each
// registered for a moment next to Win+Alt+O, then unregistered), and the window with a stand-in page served on
// 127.0.0.1: shown on the screen under the mouse and in front, resized by the page's height with its top fixed,
// hidden, shown again without reloading, and toggled off. Needs WebView2 and an unlocked desktop. Run on the PC with
//
//	ORBIT_PROBE=1 platform.test.exe -test.run TestLauncherProbe -test.v
func TestLauncherProbe(t *testing.T) {
	if os.Getenv("ORBIT_PROBE") != "1" {
		t.Skip("set ORBIT_PROBE=1 to probe this machine")
	}

	// Hotkeys: the flyout's and each launcher preset side by side; replacing one preset with another; unknown ids.
	if _, err := SetHotkey(true, func() {}); err != nil && !errors.Is(err, ErrHotkeyTaken) {
		t.Fatalf("SetHotkey: %v", err)
	}
	for _, k := range LauncherKeys {
		name, err := SetLauncherHotkey(k.ID, func() {})
		t.Logf("launcher hotkey %s: %q %v", k.ID, name, err)
		if err == nil && name != k.Name {
			t.Fatalf("name %q, want %q", name, k.Name)
		}
		if err != nil && !errors.Is(err, ErrHotkeyTaken) {
			t.Fatalf("SetLauncherHotkey(%s): %v", k.ID, err)
		}
	}
	if _, err := SetLauncherHotkey("ctrl+q", func() {}); err == nil {
		t.Fatal("an unknown preset registered")
	}
	if _, err := SetLauncherHotkey("", nil); err != nil {
		t.Fatalf("unregister launcher: %v", err)
	}
	if _, err := SetHotkey(false, nil); err != nil {
		t.Fatalf("unregister: %v", err)
	}

	// The window, with a page that counts its loads.
	var loads, launches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		loads.Add(1)
		fmt.Fprint(w, `<!doctype html><body style="margin:0;background:#222;color:#eee"><input autofocus placeholder="probe">`)
	}))
	defer srv.Close()
	launch := func() string { launches.Add(1); return srv.URL + "/#launch=probe&launcher=1" }
	if !OpenLauncher(launch) {
		t.Skip("no WebView2 here")
	}
	hwnd := waitLauncher(t, true)
	if n := launches.Load(); n != 1 {
		t.Fatalf("launch ran %d times", n)
	}
	before := windowRect(hwnd)
	t.Logf("shown at %+v, foreground %v", before, launcherFront(hwnd))
	time.Sleep(2 * time.Second) // the page loads

	SizeLauncher(LauncherMaxH + 500) // clamped
	time.Sleep(300 * time.Millisecond)
	tall := windowRect(hwnd)
	SizeLauncher(0) // clamped to the field alone
	time.Sleep(300 * time.Millisecond)
	short := windowRect(hwnd)
	t.Logf("tall %+v, short %+v", tall, short)
	if tall.Top != before.Top || short.Top != before.Top || tall.Left != before.Left || short.Bottom >= tall.Bottom {
		t.Fatalf("resize moved the top or did not resize: %+v %+v %+v", before, tall, short)
	}
	if want := scaleDPI(LauncherMinH, dpiForWindow(hwnd)); short.Bottom-short.Top != want {
		t.Fatalf("short height %d, want %d", short.Bottom-short.Top, want)
	}

	HideLauncher()
	waitLauncher(t, false)
	if !OpenLauncher(launch) {
		t.Fatal("second open")
	}
	waitLauncher(t, true)
	if launches.Load() != 1 || loads.Load() != 1 {
		t.Fatalf("the second open reloaded: launch %d, page loads %d", launches.Load(), loads.Load())
	}
	OpenLauncher(launch) // toggles off
	waitLauncher(t, false)
}

// waitLauncher waits for the launcher window to show (or hide) and returns it.
func waitLauncher(t *testing.T, shown bool) uintptr {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		lnch.Lock()
		h := lnch.hwnd
		lnch.Unlock()
		if h == 0 {
			continue
		}
		if vis, _, _ := procIsWindowVisible.Call(h); (vis != 0) == shown {
			return h
		}
	}
	t.Fatalf("the launcher did not %s", map[bool]string{true: "show", false: "hide"}[shown])
	return 0
}

func windowRect(hwnd uintptr) rect {
	var r rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}
