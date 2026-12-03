// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows && !orbitdebug

package platform

// debugWebView enables WebView2 devtools and the context menu; only builds tagged orbitdebug have it.
const debugWebView = false
