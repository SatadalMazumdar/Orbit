// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSplitTitle(t *testing.T) {
	long := "Should I deploy the new billing service to production now? The migration touches the invoices table and takes about ten minutes."
	cases := []struct{ title, body, wantTitle, wantBody string }{
		{"Deploy now?", "ctx", "Deploy now?", "ctx"},
		{"  Deploy\n  now? ", "", "Deploy now?", ""},
		{long, "", "Should I deploy the new billing service to production now?",
			"The migration touches the invoices table and takes about ten minutes."},
		{long, "More.", "Should I deploy the new billing service to production now?",
			"The migration touches the invoices table and takes about ten minutes.\n\nMore."},
	}
	for _, c := range cases {
		gt, gb := splitTitle(c.title, c.body)
		if gt != c.wantTitle || gb != c.wantBody {
			t.Errorf("splitTitle(%q)\n got %q / %q\nwant %q / %q", c.title, gt, gb, c.wantTitle, c.wantBody)
		}
	}
	// No sentence end: words up to the limit, the whole text in the body.
	words := strings.Repeat("word ", 40)
	gt, gb := splitTitle(words, "b")
	if utf8.RuneCountInString(gt) > agentTitleMax || !strings.HasSuffix(gt, "word…") || !strings.HasPrefix(gb, strings.TrimSpace(words)) || !strings.HasSuffix(gb, "\n\nb") {
		t.Errorf("no sentence: %q / %q", gt, gb)
	}
}
