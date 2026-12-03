// SPDX-License-Identifier: GPL-3.0-or-later

// Package cocoa is a small pure-Go bridge to the macOS Objective-C runtime (github.com/ebitengine/purego), so the
// Mac app builds with CGO_ENABLED=0 from any OS, like the Windows exe. It only has what Orbit uses: messages,
// strings, a few value types, classes defined in Go, blocks, autorelease pools and running work on the main thread.
//
// Rules (Cocoa's, enforced nowhere): AppKit objects only on the main thread ([Main], [Async]); the main goroutine
// stays on the main thread (this package's init locks it) and runs the app ([Run]); Go functions handed to
// Objective-C (methods, blocks) must not panic — [Recover] logs instead of crashing.
package cocoa
