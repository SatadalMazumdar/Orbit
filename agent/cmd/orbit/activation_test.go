// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"slices"
	"testing"
)

func TestActivationArgs(t *testing.T) {
	bg := []string{"--background"}
	for _, c := range []struct{ in, want []string }{
		{nil, nil},
		{[]string{"-ToastActivated"}, bg},
		{[]string{"-ToastActivated", "-Embedding"}, bg},
		{[]string{"/Embedding"}, bg},
		{[]string{"mcp"}, []string{"mcp"}},
		{[]string{"-ToastActivated", "mcp"}, []string{"-ToastActivated", "mcp"}},
		{[]string{"--background"}, bg},
		{[]string{"tel:+15550100"}, []string{"dial", "tel:+15550100"}},
		{[]string{"CallTo:+15550100"}, []string{"dial", "CallTo:+15550100"}},
		{[]string{"dial", "tel:1"}, []string{"dial", "tel:1"}},
	} {
		if got := activationArgs(c.in); !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
}
