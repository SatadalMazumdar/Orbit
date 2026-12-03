// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"strings"
	"unicode/utf8"
)

// agentTitleMax is the longest title (in characters) an agent message keeps: about two lines on the phone's call
// screen and one on the island. Agents often put everything in the title; the rest moves to the body.
const agentTitleMax = 90

// splitTitle keeps the title short: one line of words (spaces collapsed). A longer title becomes its first sentence
// when that fits, or its words up to the limit with "…", and the full text goes to the top of the body, so nothing
// the agent wrote is lost and no screen overflows.
func splitTitle(title, body string) (string, string) {
	title = strings.Join(strings.Fields(title), " ")
	if utf8.RuneCountInString(title) <= agentTitleMax {
		return title, body
	}
	runes := []rune(title)
	short, rest := "", ""
	for i, r := range runes[:agentTitleMax] { // the first sentence, when it is long enough to say something
		if (r == '?' || r == '.' || r == '!' || r == ':') && i >= 15 && i+1 < len(runes) && runes[i+1] == ' ' {
			short, rest = string(runes[:i+1]), strings.TrimSpace(string(runes[i+1:]))
			break
		}
	}
	if short == "" {
		cut := string(runes[:agentTitleMax-1])
		if sp := strings.LastIndexByte(cut, ' '); sp > len(cut)/2 {
			cut = cut[:sp]
		}
		short, rest = strings.TrimRight(cut, " ,;:-")+"…", title
	}
	if strings.TrimSpace(body) == "" {
		return short, rest
	}
	return short, rest + "\n\n" + body
}
