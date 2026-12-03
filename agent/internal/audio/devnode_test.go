// SPDX-License-Identifier: GPL-3.0-or-later

package audio

import "testing"

func TestDevnodeAddr(t *testing.T) {
	for in, want := range map[string]string{
		`BTHENUM\{0000111F-0000-1000-8000-00805F9B34FB}_VID&00010046_PID&1200\7&4AF2E5&0&0200000000A1_C00000000`: "02:00:00:00:00:A1",
		`BTHENUM\{0000111f-0000-1000-8000-00805f9b34fb}_LOCALMFG&0002\7&4af2e5&0&0200000000a1_C00000000`:         "02:00:00:00:00:A1",
		`BTHENUM\{0000111F-0000-1000-8000-00805F9B34FB}_VID&00010046_PID&1200\7&4AF2E5&0&0200000000A1`:           "02:00:00:00:00:A1",
		`HDAUDIO\FUNC_01&VEN_10EC&DEV_0897&SUBSYS_104387FB&REV_1004\4&3118EB73&0&0001`:                           "",
		``:             "",
		`no backslash`: "",
	} {
		if got := devnodeAddr(in); got != want {
			t.Errorf("devnodeAddr(%q) = %q, want %q", in, got, want)
		}
	}
}
