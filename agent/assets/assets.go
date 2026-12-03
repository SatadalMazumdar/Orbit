// SPDX-License-Identifier: GPL-3.0-or-later

// Package assets embeds the app icon.
package assets

import _ "embed"

//go:embed icon.ico
var IconICO []byte

//go:embed icon.png
var IconPNG []byte

// MacIconPNG is the macOS app icon (1024 px, Big Sur grid with its own plate and shadow).
//
//go:embed macicon.png
var MacIconPNG []byte

// MenuBarPNG is the macOS menu bar glyph (36 px = 18 pt @2x, black + alpha; used as a template image).
//
//go:embed menubar.png
var MenuBarPNG []byte
