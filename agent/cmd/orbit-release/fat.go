// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"fmt"
)

// fatAlign is the slice alignment in a universal binary (2^14, what lipo uses for arm64 and x86_64).
const fatAlign = 14

// universal joins thin Mach-O executables into one universal (fat) binary, as lipo -create does: a big-endian
// fat header, one fat_arch per slice, then the slices at 16 KiB-aligned offsets.
func universal(slices ...[]byte) ([]byte, error) {
	type arch struct{ cpu, sub, off, size uint32 }
	archs := make([]arch, len(slices))
	seen := map[macho.Cpu]bool{}
	off := alignUp(8+20*len(slices), 1<<fatAlign)
	for i, b := range slices {
		f, err := macho.NewFile(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("slice %d: %w", i, err)
		}
		if seen[f.Cpu] {
			return nil, fmt.Errorf("slice %d: %v twice", i, f.Cpu)
		}
		seen[f.Cpu] = true
		archs[i] = arch{uint32(f.Cpu), f.SubCpu, uint32(off), uint32(len(b))}
		off = alignUp(off+len(b), 1<<fatAlign)
	}
	out := make([]byte, 0, off)
	out = binary.BigEndian.AppendUint32(out, macho.MagicFat)
	out = binary.BigEndian.AppendUint32(out, uint32(len(archs)))
	for _, a := range archs {
		for _, v := range []uint32{a.cpu, a.sub, a.off, a.size, fatAlign} {
			out = binary.BigEndian.AppendUint32(out, v)
		}
	}
	for i, a := range archs {
		out = append(out, make([]byte, int(a.off)-len(out))...)
		out = append(out, slices[i]...)
	}
	return out, nil
}

// machoCPU reports the CPU type of a thin Mach-O file.
func machoCPU(b []byte) (macho.Cpu, error) {
	f, err := macho.NewFile(bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	return f.Cpu, nil
}

func alignUp(n, a int) int { return (n + a - 1) &^ (a - 1) }
