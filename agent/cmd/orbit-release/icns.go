// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/png"
)

// icnsTypes are the PNG icon entries of an .icns, smallest first (the @2x types are the same pixels as the next
// size up; macOS picks by type).
var icnsTypes = []struct {
	typ string
	px  int
}{
	{"icp4", 16}, {"icp5", 32}, {"ic11", 32}, {"ic12", 64}, {"ic07", 128},
	{"ic13", 256}, {"ic08", 256}, {"ic14", 512}, {"ic09", 512}, {"ic10", 1024},
}

// makeICNS builds an Apple icon file from a square PNG: every entry up to the source size, box-filtered down,
// never scaled up.
func makeICNS(pngData []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return nil, fmt.Errorf("icon: %w", err)
	}
	b := img.Bounds()
	if b.Dx() != b.Dy() || b.Dx() < 16 {
		return nil, fmt.Errorf("icon: %dx%d, want a square of at least 16 px", b.Dx(), b.Dy())
	}
	src := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	sized := map[int][]byte{}
	out := []byte("icns\x00\x00\x00\x00")
	for _, t := range icnsTypes {
		if t.px > b.Dx() {
			continue
		}
		if sized[t.px] == nil {
			var buf bytes.Buffer
			if err := enc.Encode(&buf, shrink(src, t.px)); err != nil {
				return nil, err
			}
			sized[t.px] = buf.Bytes()
		}
		out = append(out, t.typ...)
		out = binary.BigEndian.AppendUint32(out, uint32(8+len(sized[t.px])))
		out = append(out, sized[t.px]...)
	}
	binary.BigEndian.PutUint32(out[4:], uint32(len(out)))
	return out, nil
}

// shrink scales a square image down to n×n with a box filter: each output pixel is the area-weighted average of
// the source pixels under it (premultiplied alpha, so transparent edges don't darken).
func shrink(src *image.RGBA, n int) *image.RGBA {
	w := src.Bounds().Dx()
	dst := image.NewRGBA(image.Rect(0, 0, n, n))
	if n == w {
		copy(dst.Pix, src.Pix)
		return dst
	}
	cover := boxWeights(w, n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var sum [4]float64
			for _, cy := range cover[y] {
				for _, cx := range cover[x] {
					wt := cy.w * cx.w
					p := src.Pix[cy.i*src.Stride+cx.i*4:]
					for c := range sum {
						sum[c] += wt * float64(p[c])
					}
				}
			}
			d := dst.Pix[y*dst.Stride+x*4:]
			for c := range sum {
				d[c] = uint8(min(255, sum[c]+0.5))
			}
		}
	}
	return dst
}

type tap struct {
	i int
	w float64
}

// boxWeights lists, for each of n output pixels, the source pixels (of w) it covers and by how much (summing to 1).
func boxWeights(w, n int) [][]tap {
	scale := float64(w) / float64(n)
	out := make([][]tap, n)
	for o := range out {
		lo, hi := float64(o)*scale, float64(o+1)*scale
		for i := int(lo); i < w && float64(i) < hi; i++ {
			if c := min(hi, float64(i+1)) - max(lo, float64(i)); c > 1e-9 {
				out[o] = append(out[o], tap{i, c / scale})
			}
		}
	}
	return out
}
