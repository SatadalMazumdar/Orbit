// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// One-time codes in mirrored notifications (toast "Copy code"): the phone's Otp keywords (android shared Msg.kt,
// PROTOCOL 19.6) plus a 4–8 digit code (digits may be split by single spaces or dashes) that isn't part of a longer
// number, an amount or a word; the code nearest a keyword wins. web/ui/src/lib/core.ts otpCode is the same for the dashboard.
var (
	otpKeyword = regexp.MustCompile(`(?i)\b(otp|one[- ]?time|verification|verify|security code|passcode|pass code|login code|sign[- ]?in code|auth(entication)? code|2fa|code|pin|kod|código|codice|einmal)\b`)
	otpRun     = regexp.MustCompile(`[0-9](?:[ -]?[0-9])*`)
	otpStrip   = strings.NewReplacer(" ", "", "-", "")
)

// otpMax bounds the text searched (a notification's title + text are capped at maxFeedText each): both regexps
// are linear, and so is the rest, so a huge or hostile notification costs little.
const otpMax = 2*maxFeedText + 1

func otpCode(text string) string {
	text = capText(text, otpMax)
	kw := otpKeyword.FindAllStringIndex(text, -1)
	if len(kw) == 0 {
		return ""
	}
	best, bestD, k := "", -1, 0
	for _, m := range otpRun.FindAllStringIndex(text, -1) {
		a, b := m[0], m[1]
		if b-a > 15 { // more than 8 digits whatever the separators
			continue
		}
		code := otpStrip.Replace(text[a:b])
		p1, p1n := utf8.DecodeLastRuneInString(text[:a])
		p2, _ := utf8.DecodeLastRuneInString(text[:a-p1n])
		n1, n1n := utf8.DecodeRuneInString(text[b:])
		n2, _ := utf8.DecodeRuneInString(text[b+n1n:])
		if len(code) < 4 || len(code) > 8 || alnum(p1, p1n) || alnum(n1, n1n) || numSep(p1, p2) || numSep(n1, n2) ||
			afterCurrency(text[:a]) {
			continue
		}
		// Runs and keyword matches both come in order and don't overlap: kw[k] is the first keyword ending
		// after a; kw[k-1] (ends before the run) and kw[k] (overlaps it or starts after it) are the nearest.
		for k < len(kw) && kw[k][1] <= a {
			k++
		}
		d := -1
		if k > 0 {
			d = a - kw[k-1][1]
		}
		if k < len(kw) {
			g := max(kw[k][0]-b, 0)
			if d < 0 || g < d {
				d = g
			}
		}
		if bestD < 0 || d < bestD {
			best, bestD = code, d
		}
	}
	return best
}

// afterCurrency: prefix ends in a currency sign or code (₹ $ € £, rs inr usd eur gbp with an optional dot,
// then optional spaces) — the run that follows is an amount. Only the end of prefix is looked at.
func afterCurrency(prefix string) bool {
	p := strings.TrimRight(prefix, " \t\n\f\r")
	for _, sym := range []string{"₹", "$", "€", "£"} {
		if strings.HasSuffix(p, sym) {
			return true
		}
	}
	p = strings.TrimSuffix(p, ".")
	for _, w := range []string{"rs", "inr", "usd", "eur", "gbp"} {
		if len(p) >= len(w) && strings.EqualFold(p[len(p)-len(w):], w) {
			if r, n := utf8.DecodeLastRuneInString(p[:len(p)-len(w)]); n == 0 || !asciiWord(r) {
				return true
			}
		}
	}
	return false
}

func asciiWord(r rune) bool {
	return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// capText cuts s to at most n bytes without splitting a UTF-8 sequence.
func capText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
func alnum(r rune, size int) bool { return size > 0 && (unicode.IsLetter(r) || unicode.IsNumber(r)) }

func numSep(sep, digit rune) bool { return (sep == '.' || sep == ',') && digit >= '0' && digit <= '9' }
