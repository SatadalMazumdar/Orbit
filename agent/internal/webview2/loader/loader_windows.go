// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

// Package loader is a pure-Go replacement for Microsoft's WebView2Loader.dll (docs/TRANSPARENCY.md, "The
// binary"). go-webview2 embeds that DLL and maps it into memory by hand when it isn't on disk — which, with Orbit's
// System32-only DLL search, was every start. In-memory PE loading is a malware technique scanners rightly dislike,
// so Orbit does what the loader itself does instead, with nothing embedded:
//
//  1. find the installed Evergreen WebView2 Runtime in EdgeUpdate's registry keys (machine-wide, then per-user),
//  2. load <runtime>\EBWebView\<arch>\EmbeddedBrowserWebView.dll from that full path with LoadLibraryEx (an
//     ordinary, Microsoft-signed DLL from Program Files),
//  3. call its CreateWebViewEnvironmentWithOptionsInternal export, as WebView2Loader.dll does.
//
// WEBVIEW2_* environment overrides (browser folder, user data, extra arguments) are never read. No runtime found →
// an error, and the dashboard falls back to Edge in app mode, then the default browser.
package loader

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// runtimeGUID is the EdgeUpdate app id of the stable "Microsoft Edge WebView2 Runtime" (the only channel Orbit
// uses; Edge's preview channels are for development).
const runtimeGUID = "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

// Runtime is an installed WebView2 Runtime.
type Runtime struct {
	Version string // e.g. 156.0.4314.58
	Dir     string // ...\EdgeWebView\Application\<version>
	DLL     string // Dir\EBWebView\<arch>\EmbeddedBrowserWebView.dll
}

// Find locates the installed runtime: EdgeUpdate's ClientState "EBWebView" (the version folder) or Clients
// "location" + "pv", machine-wide (32-bit registry view, where EdgeUpdate lives) before per-user. Only folders
// whose client DLL exists count.
func Find() (Runtime, error) {
	type src struct {
		root registry.Key
		path string
		view uint32
	}
	var tried []string
	for _, s := range []src{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\ClientState\` + runtimeGUID, registry.WOW64_32KEY},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + runtimeGUID, registry.WOW64_32KEY},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\ClientState\` + runtimeGUID, 0},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + runtimeGUID, 0},
	} {
		k, err := registry.OpenKey(s.root, s.path, registry.QUERY_VALUE|s.view)
		if err != nil {
			continue
		}
		pv, _, _ := k.GetStringValue("pv")
		dir, _, _ := k.GetStringValue("EBWebView") // ClientState: the version folder itself
		if loc, _, err := k.GetStringValue("location"); err == nil && dir == "" && pv != "" && validVersion(pv) {
			dir = filepath.Join(loc, pv) // Clients: the Application folder
		}
		k.Close()
		if dir == "" || !validVersion(pv) {
			continue
		}
		rt := Runtime{Version: pv, Dir: dir, DLL: clientDLL(dir)}
		if ok, err := isFile(rt.DLL); ok {
			return rt, nil
		} else if err != nil {
			tried = append(tried, err.Error())
		}
	}
	if len(tried) > 0 {
		return Runtime{}, fmt.Errorf("WebView2 Runtime: %s", strings.Join(tried, "; "))
	}
	return Runtime{}, errNotInstalled
}

var errNotInstalled = errors.New("the WebView2 Runtime is not installed")

// validVersion: dotted digits only (it becomes part of a path).
func validVersion(v string) bool {
	if v == "" || v == "0.0.0.0" {
		return false
	}
	for _, r := range v {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

func clientDLL(dir string) string {
	arch := map[string]string{"amd64": "x64", "386": "x86", "arm64": "arm64"}[runtime.GOARCH]
	return filepath.Join(dir, "EBWebView", arch, "EmbeddedBrowserWebView.dll")
}

func isFile(p string) (bool, error) {
	if !filepath.IsAbs(p) {
		return false, fmt.Errorf("%s: not an absolute path", p)
	}
	st, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return st.Mode().IsRegular(), nil
}

// GetInstalledVersion returns the installed runtime's version, "" (and no error) when there is none.
func GetInstalledVersion() (string, error) {
	rt, err := Find()
	if errors.Is(err, errNotInstalled) {
		return "", nil
	}
	return rt.Version, err
}

var client struct {
	once   sync.Once
	create *windows.Proc
	err    error
}

// load maps the client DLL once (kept loaded for the life of the process, like WebView2Loader does while
// environments exist). Its own dependencies resolve from its folder in the runtime and System32 only.
func load() (*windows.Proc, error) {
	client.once.Do(func() {
		rt, err := Find()
		if err != nil {
			client.err = err
			return
		}
		h, err := windows.LoadLibraryEx(rt.DLL, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
		if err != nil {
			client.err = fmt.Errorf("load %s: %w", rt.DLL, err)
			return
		}
		dll := &windows.DLL{Name: rt.DLL, Handle: h}
		client.create, client.err = dll.FindProc("CreateWebViewEnvironmentWithOptionsInternal")
	})
	return client.create, client.err
}

// webView2RunTimeType: the runtime is an installed Evergreen runtime (WebView2Loader's kInstalled).
const runTimeInstalled = 0

// CreateCoreWebView2EnvironmentWithOptions mirrors WebView2Loader's function (go-webview2's edge package calls it).
// browserExecutableFolder must be nil: Orbit only uses the installed Evergreen runtime. The result is the
// HRESULT; the environment arrives through environmentCompletedHandle.
func CreateCoreWebView2EnvironmentWithOptions(browserExecutableFolder, userDataFolder *uint16, environmentOptions uintptr, environmentCompletedHandle unsafe.Pointer) (uintptr, error) {
	if browserExecutableFolder != nil {
		return 0, errors.New("a fixed-version WebView2 browser folder is not supported")
	}
	create, err := load()
	if err != nil {
		return 0, err
	}
	if environmentCompletedHandle == nil {
		return ePointer, nil
	}
	h := newEnvHandler((*comObject)(environmentCompletedHandle))
	defer envRelease(h)            // the runtime AddRefs what it keeps
	const checkRunningInstance = 1 // WebView2Loader always passes true
	hr, _, _ := create.Call(checkRunningInstance, runTimeInstalled, uintptr(unsafe.Pointer(userDataFolder)),
		environmentOptions, uintptr(unsafe.Pointer(h)))
	return uint32ptr(hr), nil
}

// uint32ptr keeps the HRESULT's 32 bits (the upper half of the register is undefined).
func uint32ptr(r uintptr) uintptr { return uintptr(uint32(r)) }
