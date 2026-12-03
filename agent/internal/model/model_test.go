// SPDX-License-Identifier: GPL-3.0-or-later

package model

import "testing"

func TestBTName(t *testing.T) {
	for in, want := range map[string]string{
		"Pixel 7":                     "pixel 7",
		"  Pixel   7 ":                "pixel 7",
		"Pixel 7 Hands-Free HF Audio": "pixel 7",
		"Pixel 7 Hands-Free AG Audio": "pixel 7",
		"Pixel 7 Hands-Free":          "pixel 7",
		"Pixel 7 (Hands-Free)":        "pixel 7",
		"Alex’s Galaxy S24":           "alex's galaxy s24",
		"Alexʼs Galaxy S24":           "alex's galaxy s24",
		"Galaxy​ S24 – Ultra":         "galaxy s24 - ultra",
		"ÉCRAN Téléphone":             "écran téléphone",
		"Hands-Free":                  "hands-free",
		"":                            "",
	} {
		if got := BTName(in); got != want {
			t.Errorf("BTName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSameBTName(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Alex's Galaxy", "Alex’s Galaxy", true},
		{"ALEX’S GALAXY", "Alex’s Galaxy", true},
		{"Alex’s Galaxy Hands-Free HF Audio", "Alex’s Galaxy", true},
		{"Other", "Alex’s Galaxy", false},
		{"", "", false},
	} {
		if got := SameBTName(c.a, c.b); got != c.want {
			t.Errorf("SameBTName(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
