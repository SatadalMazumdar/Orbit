# internal/webview2

Vendored from [github.com/jchv/go-webview2](https://github.com/jchv/go-webview2) at
`v0.0.0-20260205173254-56598839c808` (MIT, see [LICENSE](LICENSE)):

- `edge/` = `pkg/edge`, `internal/w32/` = `internal/w32`.

Orbit's changes:

- `edge/corewebview2.go` calls `loader` (this folder) instead of go-webview2's `webviewloader`, which embedded
  Microsoft's `WebView2Loader.dll` and mapped it into memory with go-winloader. `loader/` is new, Orbit's own code:
  it finds the installed WebView2 Runtime and calls `EmbeddedBrowserWebView.dll` loaded normally from its installed
  path (see `loader/loader_windows.go` and docs/TRANSPARENCY.md).
- Import paths rewritten; `//go:build windows` added to every file; gofmt.
