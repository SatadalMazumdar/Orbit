// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bytes"
	"errors"
	"image"
	"image/png"
)

// MaxClipboardPixels bounds an image put on the clipboard (decoded as 4 bytes a pixel).
const MaxClipboardPixels = 40 << 20

// decodeClipPNG decodes a PNG for the clipboard, refusing images over MaxClipboardPixels before decoding them.
func decodeClipPNG(b []byte) (image.Image, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxClipboardPixels {
		return nil, errors.New("clipboard: image too large")
	}
	return png.Decode(bytes.NewReader(b))
}
