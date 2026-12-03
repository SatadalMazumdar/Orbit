// SPDX-License-Identifier: GPL-3.0-or-later

package vault

import (
	"math"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Search: BM25 ranking over title (×3), tags (×2), path and body, with prefix matching so results come while
// typing. A query may hold filters: tag:x or #x (has the tag), path:folder/ or in:folder (under a folder),
// "a phrase" (the text contains it), and -word (doesn't contain it).

const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

// Hit is one search result.
type Hit struct {
	Path    string   `json:"path"`
	Kind    string   `json:"kind"` // note | file
	Title   string   `json:"title"`
	Score   float64  `json:"score"`
	Snippet string   `json:"snippet,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Mtime   int64    `json:"mtime"`
}

func tokenize(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, string(cur))
			cur = cur[:0]
		}
	}
	for _, r := range strings.ToLower(s) {
		switch {
		case isCJK(r):
			flush()
			out = append(out, string(r))
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func (d *doc) index(p string) {
	d.terms = map[string]float64{}
	add := func(s string, w float64) {
		for _, t := range tokenize(s) {
			d.terms[t] += w
			d.n += w
		}
	}
	add(d.title, 3)
	add(strings.Join(d.tags, " "), 2)
	add(strings.TrimSuffix(p, ".md"), 1)
	for _, pr := range d.fm.props {
		if pr.key == "title" || pr.key == "tags" || pr.key == "tag" {
			continue
		}
		switch x := pr.value.(type) {
		case string:
			add(x, 1)
		case []any:
			for _, it := range x {
				if s, ok := it.(string); ok {
					add(s, 1)
				}
			}
		}
	}
	add(d.body, 1)
}

type query struct {
	terms   []string
	phrases []string
	not     []string
	tags    []string
	folders []string
}

func parseQuery(q string) query {
	var out query
	for len(q) > 0 {
		q = strings.TrimLeft(q, " \t\n")
		if q == "" {
			break
		}
		if q[0] == '"' {
			end := strings.IndexByte(q[1:], '"')
			var ph string
			if end < 0 {
				ph, q = q[1:], ""
			} else {
				ph, q = q[1:end+1], q[end+2:]
			}
			if ph = strings.TrimSpace(ph); ph != "" {
				out.phrases = append(out.phrases, strings.ToLower(ph))
				out.terms = append(out.terms, tokenize(ph)...)
			}
			continue
		}
		word := q
		if i := strings.IndexAny(q, " \t\n"); i >= 0 {
			word, q = q[:i], q[i:]
		} else {
			q = ""
		}
		lw := strings.ToLower(word)
		switch {
		case strings.HasPrefix(lw, "tag:") && len(word) > 4:
			out.tags = append(out.tags, strings.TrimPrefix(lw[4:], "#"))
		case strings.HasPrefix(word, "#") && len(word) > 1:
			out.tags = append(out.tags, lw[1:])
		case strings.HasPrefix(lw, "path:") && len(word) > 5:
			out.folders = append(out.folders, strings.Trim(word[5:], "/"))
		case strings.HasPrefix(lw, "in:") && len(word) > 3:
			out.folders = append(out.folders, strings.Trim(word[3:], "/"))
		case strings.HasPrefix(word, "-") && len(word) > 1:
			out.not = append(out.not, strings.ToLower(word[1:]))
		default:
			out.terms = append(out.terms, tokenize(word)...)
		}
	}
	return out
}

// SearchOpts narrows a search.
type SearchOpts struct {
	Limit int
	Notes bool // notes only (no other files)
}

// Search ranks notes and files against q. An empty q (or one with filters only) lists the newest first.
func (v *Vault) Search(q string, o SearchOpts) []Hit {
	if o.Limit <= 0 || o.Limit > 200 {
		o.Limit = 20
	}
	pq := parseQuery(q)
	v.mu.Lock()
	defer v.mu.Unlock()
	v.refresh()

	// document frequencies and the average length, over notes
	var docs []*item
	var total float64
	for _, it := range v.items {
		if it.doc != nil && it.doc.terms != nil {
			docs = append(docs, it)
			total += it.doc.n
		}
	}
	avg := 1.0
	if len(docs) > 0 {
		avg = max(total/float64(len(docs)), 1)
	}
	// expand each query term to the index terms it is a prefix of (the term itself scores best)
	type exp struct {
		term  string
		exact bool
	}
	expand := make([][]exp, len(pq.terms))
	if len(pq.terms) > 0 {
		vocab := map[string]bool{}
		for _, it := range docs {
			for t := range it.doc.terms {
				vocab[t] = true
			}
		}
		for i, qt := range pq.terms {
			for t := range vocab {
				if t == qt {
					expand[i] = append(expand[i], exp{t, true})
				} else if utf8.RuneCountInString(qt) >= 2 && strings.HasPrefix(t, qt) {
					expand[i] = append(expand[i], exp{t, false})
				}
			}
		}
	}
	df := map[string]int{}
	for _, e := range expand {
		for _, x := range e {
			df[x.term] = 0
		}
	}
	if len(df) > 0 {
		for _, it := range docs {
			for t := range df {
				if it.doc.terms[t] > 0 {
					df[t]++
				}
			}
		}
	}
	N := float64(len(docs))

	var hits []Hit
	for _, it := range v.items {
		if it.dir || o.Notes && it.doc == nil {
			continue
		}
		if !v.passes(it, pq) {
			continue
		}
		score := 0.0
		if len(pq.terms) > 0 {
			matched := 0
			for _, e := range expand {
				best := 0.0
				for _, x := range e {
					var tf, dl float64
					if it.doc != nil && it.doc.terms != nil {
						tf, dl = it.doc.terms[x.term], it.doc.n
					} else {
						for _, t := range tokenize(it.path) {
							if t == x.term {
								tf++
							}
						}
						dl = avg
					}
					if tf == 0 {
						continue
					}
					idf := math.Log(1 + (N-float64(df[x.term])+0.5)/(float64(df[x.term])+0.5))
					s := idf * tf * (bm25K1 + 1) / (tf + bm25K1*(1-bm25B+bm25B*dl/avg))
					if !x.exact {
						s *= 0.6
					}
					best = max(best, s)
				}
				if best > 0 {
					matched++
				}
				score += best
			}
			if matched < len(expand) { // every term must match
				continue
			}
		}
		h := Hit{Path: it.path, Kind: "file", Title: path.Base(it.path), Score: math.Round(score*1000) / 1000, Mtime: it.mtime.UnixMilli()}
		if it.doc != nil {
			h.Kind, h.Title, h.Tags = "note", it.doc.title, it.doc.tags
			h.Snippet = snippet(it.doc.body, pq)
			if strings.EqualFold(it.doc.title, strings.Join(pq.terms, " ")) {
				h.Score += 5 // the exact title
			}
		}
		hits = append(hits, h)
	}
	slices.SortFunc(hits, func(a, b Hit) int {
		if a.Score != b.Score {
			if a.Score > b.Score {
				return -1
			}
			return 1
		}
		if a.Mtime != b.Mtime {
			if a.Mtime > b.Mtime {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	if len(hits) > o.Limit {
		hits = hits[:o.Limit]
	}
	return nonNil(hits)
}

func (v *Vault) passes(it *item, q query) bool {
	for _, f := range q.folders {
		if f != "" && !strings.HasPrefix(strings.ToLower(it.path), strings.ToLower(f)+"/") {
			return false
		}
	}
	for _, t := range q.tags {
		if it.doc == nil || !hasTag(it.doc.tags, t) {
			return false
		}
	}
	if len(q.phrases) > 0 || len(q.not) > 0 {
		text := strings.ToLower(it.path)
		if it.doc != nil {
			text = strings.ToLower(it.doc.title + "\n" + it.doc.body)
		}
		for _, p := range q.phrases {
			if !strings.Contains(text, p) {
				return false
			}
		}
		for _, n := range q.not {
			if strings.Contains(text, n) {
				return false
			}
		}
	}
	return true
}

// hasTag: the tag, or a nested tag under it (#project matches #project/orbit).
func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		lt := strings.ToLower(t)
		if lt == want || strings.HasPrefix(lt, want+"/") {
			return true
		}
	}
	return false
}

// snippet: about 180 characters of the body around the first match, on one line.
func snippet(body string, q query) string {
	text := strings.Join(strings.Fields(stripMarkup(body)), " ")
	if text == "" {
		return ""
	}
	lower := strings.ToLower(text)
	at := -1
	for _, p := range q.phrases {
		if i := strings.Index(lower, p); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	if at < 0 {
		for _, t := range q.terms {
			if i := strings.Index(lower, t); i >= 0 && (at < 0 || i < at) {
				at = i
			}
		}
	}
	const width = 180
	start := 0
	if at > 60 {
		start = at - 60
	}
	// align to rune boundaries (lower has the same byte offsets as text for most scripts; clamp anyway)
	if start >= len(text) {
		start = 0
	}
	for start > 0 && !utf8.RuneStart(text[start]) {
		start--
	}
	end := min(start+width, len(text))
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end++
	}
	s := text[start:end]
	if start > 0 {
		s = "…" + s
	}
	if end < len(text) {
		s += "…"
	}
	return s
}

// stripMarkup drops front matter leftovers and the noisiest Markdown so snippets read as text.
func stripMarkup(body string) string {
	body = stripCode(body)
	body = wikiRe.ReplaceAllStringFunc(body, func(m string) string {
		sub := wikiRe.FindStringSubmatch(m)
		if sub[3] != "" {
			return sub[3]
		}
		return sub[1]
	})
	r := strings.NewReplacer("**", "", "__", "", "##", "", "# ", "", "> ", "", "- [ ] ", "", "- [x] ", "")
	return r.Replace(body)
}

// Tags counts every tag across notes.
func (v *Vault) Tags() []TagCount {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.refresh()
	counts := map[string]*TagCount{}
	for _, it := range v.items {
		if it.doc == nil {
			continue
		}
		for _, t := range it.doc.tags {
			k := strings.ToLower(t)
			if c := counts[k]; c != nil {
				c.Count++
			} else {
				counts[k] = &TagCount{Tag: t, Count: 1}
			}
		}
	}
	out := make([]TagCount, 0, len(counts))
	for _, c := range counts {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b TagCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(strings.ToLower(a.Tag), strings.ToLower(b.Tag))
	})
	return out
}

// TagCount is a tag and how many notes have it.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// Recent lists the notes changed last.
func (v *Vault) Recent(n int) []Hit { return v.Search("", SearchOpts{Limit: n, Notes: true}) }
