// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"time"
)

// isoSector is the ISO 9660 logical block size.
const isoSector = 2048

// isoTimes pins every timestamp in an ISO 9660 image (genisoimage output: volume descriptors, directory records
// and their Rock Ridge TF entries) to t, so the image is reproducible. genisoimage stamps the volume with the
// build time and each file with its access and change times, which no option or touch can fix.
func isoTimes(path string, t time.Time) error {
	img, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	n, err := walkISOTimes(img, func(stamp []byte) { putISOTime(stamp, t) })
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := writeFile(path, img); err != nil {
		return err
	}
	fmt.Printf("%s: %d timestamps set to %s\n", path, n, t.Format(time.RFC3339))
	return nil
}

// walkISOTimes calls fn with every timestamp field of img: 17-byte text dates in the volume descriptors, 7-byte
// (or 17-byte long-form) binary dates in directory records and Rock Ridge TF entries. It returns how many.
func walkISOTimes(img []byte, fn func(stamp []byte)) (int, error) {
	count := 0
	visit := func(b []byte) { fn(b); count++ }
	seen := map[uint32]bool{}
	for s := 16; ; s++ {
		vd, err := isoBlock(img, uint32(s), isoSector)
		if err != nil {
			return 0, err
		}
		if string(vd[1:6]) != "CD001" {
			return 0, fmt.Errorf("sector %d: not a volume descriptor", s)
		}
		if vd[0] == 255 { // terminator
			break
		}
		if vd[0] != 1 && vd[0] != 2 { // primary (Rock Ridge tree) or supplementary (Joliet)
			continue
		}
		for _, off := range []int{813, 830, 864} { // creation, modification, effective (expiration stays unset)
			visit(vd[off : off+17])
		}
		root := vd[156 : 156+34]
		visit(root[18:25])
		if err := walkISODir(img, root, vd[0] == 1, seen, visit); err != nil {
			return 0, err
		}
	}
	return count, nil
}

// walkISODir visits the dates of every record in the directory extent of rec, recursing into subdirectories;
// susp says whether records carry Rock Ridge (SUSP) entries.
func walkISODir(img, rec []byte, susp bool, seen map[uint32]bool, visit func([]byte)) error {
	lba, size := binary.LittleEndian.Uint32(rec[2:]), binary.LittleEndian.Uint32(rec[10:])
	if seen[lba] {
		return nil
	}
	seen[lba] = true
	ext, err := isoBlock(img, lba, int(size))
	if err != nil {
		return err
	}
	for off := 0; off < len(ext); {
		n := int(ext[off])
		if n == 0 { // records don't cross sectors: the rest of this one is padding
			off = (off/isoSector + 1) * isoSector
			continue
		}
		if n < 34 || off+n > len(ext) {
			return fmt.Errorf("directory at block %d: bad record length %d at %d", lba, n, off)
		}
		r := ext[off : off+n]
		visit(r[18:25])
		nameLen := int(r[32])
		if susp {
			start := 33 + nameLen + (nameLen+1)%2
			if start > n {
				return fmt.Errorf("directory at block %d: name overruns record at %d", lba, off)
			}
			if err := walkSUSP(img, r[start:], visit); err != nil {
				return err
			}
		}
		dot := nameLen == 1 && r[33] <= 1 // "." or ".."
		if r[25]&2 != 0 && !dot {
			if err := walkISODir(img, r, susp, seen, visit); err != nil {
				return err
			}
		}
		off += n
	}
	return nil
}

// walkSUSP visits the timestamps of the Rock Ridge TF entries in a system use area, following continuation
// areas (CE).
func walkSUSP(img, area []byte, visit func([]byte)) error {
	for hops := 0; hops < 16; hops++ {
		var next []byte
		for len(area) >= 4 {
			sig, n := string(area[:2]), int(area[2])
			if n < 4 || n > len(area) {
				break // padding or garbage after the last entry
			}
			e := area[:n]
			switch sig {
			case "TF":
				if err := walkTF(e, visit); err != nil {
					return err
				}
			case "CE":
				if n < 28 {
					return errors.New("short CE entry")
				}
				lba, off, size := binary.LittleEndian.Uint32(e[4:]), binary.LittleEndian.Uint32(e[12:]),
					binary.LittleEndian.Uint32(e[20:])
				blk, err := isoBlock(img, lba, int(off+size))
				if err != nil {
					return err
				}
				next = blk[off:]
			case "ST":
				area = nil
				continue
			}
			area = area[n:]
		}
		if next == nil {
			return nil
		}
		area = next
	}
	return errors.New("too many SUSP continuation areas")
}

// walkTF visits the stamps of one TF entry: one per flag bit 0–6, 17 bytes each in long form (bit 7), else 7.
func walkTF(e []byte, visit func([]byte)) error {
	if len(e) < 5 {
		return errors.New("short TF entry")
	}
	flags, size, p := e[4], 7, 5
	if flags&0x80 != 0 {
		size = 17
	}
	for bit := 0; bit < 7; bit++ {
		if flags&(1<<bit) == 0 {
			continue
		}
		if p+size > len(e) {
			return errors.New("short TF entry")
		}
		visit(e[p : p+size])
		p += size
	}
	return nil
}

// isoBlock returns size bytes of img from block lba.
func isoBlock(img []byte, lba uint32, size int) ([]byte, error) {
	off := int64(lba) * isoSector
	if size < 0 || off+int64(size) > int64(len(img)) {
		return nil, fmt.Errorf("block %d (+%d bytes) is past the end of the image", lba, size)
	}
	return img[off : off+int64(size)], nil
}

// putISOTime writes t (UTC) into an ISO 9660 date field: 7-byte binary or 17-byte text form.
func putISOTime(b []byte, t time.Time) {
	t = t.UTC()
	if len(b) == 17 {
		copy(b, t.Format("20060102150405")+"00")
		b[16] = 0
		return
	}
	copy(b, []byte{byte(t.Year() - 1900), byte(t.Month()), byte(t.Day()), byte(t.Hour()), byte(t.Minute()),
		byte(t.Second()), 0})
}
