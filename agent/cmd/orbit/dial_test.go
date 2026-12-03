// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "testing"

func TestParseTel(t *testing.T) {
	for in, want := range map[string]string{
		"tel:+1-201-555-0123":                "+1-201-555-0123",
		"TEL:+91%2098765%2043210":            "+91 98765 43210",
		"tel:7042;phone-context=example.com": "7042",
		"tel:+1-201-555-0123;ext=1234":       "+1-201-555-0123,1234",
		"tel://5550100":                      "5550100",
		"callto:+44 20 7946 0958":            "+44 20 7946 0958",
		"tel:*123#":                          "*123#",
		" tel:(555) 0100 ":                   "(555) 0100",
		"tel:+15550100?body=x":               "+15550100",
	} {
		got, err := parseTel(in)
		if err != nil || got != want {
			t.Errorf("parseTel(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "tel:", "mailto:a@b.c", "https://x/tel:1", "tel:abc", "tel:1%ZZ", "tel:12&calc.exe",
		"tel:" + string(make([]byte, 70)), "5550100", "tel:+1\"; rm"} {
		if got, err := parseTel(bad); err == nil {
			t.Errorf("parseTel(%q) = %q, want an error", bad, got)
		}
	}
}

func TestDialPipe(t *testing.T) {
	if _, ok := dialPipe("show"); ok {
		t.Error("dialPipe took another command")
	}
	if resp, ok := dialPipe("dial x&y"); !ok || resp != "bad number" {
		t.Errorf("bad number: %q %v", resp, ok)
	}
	if resp, ok := dialPipe("dial +1 555 0100"); !ok || resp != "ok" {
		t.Errorf("dial: %q %v", resp, ok)
	}
}
