// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"orbit/internal/model"
)

// Contacts and recent calls (PROTOCOL 17): per phone, in memory only (never written to disk), filled by
// contacts_sync. GET /api/contacts/{phoneId}?q= filters by name (case and accents ignored) or number (digits).

const (
	contactsMax      = 3000
	recentsMax       = 50
	contactsStale    = 30 * time.Minute
	contactsAskEvery = 15 * time.Second
	minSuffix        = 7 // digits two numbers must share at the end to be the same ("+1 555 0100" = "5550100")
)

type contactsBox struct {
	contacts []model.Contact // A–Z
	names    []string        // folded names, parallel to contacts
	digits   [][]string      // digits of each contact's numbers, parallel to contacts
	recents  []model.RecentCall
	syncedAt time.Time
	askedAt  time.Time
}

type contactsCache struct {
	mu sync.Mutex
	m  map[string]*contactsBox
}

// drop forgets a phone (unpaired).
func (c *contactsCache) drop(phone string) {
	c.mu.Lock()
	delete(c.m, phone)
	c.mu.Unlock()
}

func (c *contactsCache) box(phone string) *contactsBox {
	if c.m == nil {
		c.m = map[string]*contactsBox{}
	}
	b := c.m[phone]
	if b == nil {
		b = &contactsBox{}
		c.m[phone] = b
	}
	return b
}

// replace stores a full sync: contacts with a number, A–Z, ≤ 3000; recents newest first, ≤ 50.
func (c *contactsCache) replace(phone string, body model.ContactsSyncBody, now time.Time) {
	type row struct {
		c    model.Contact
		name string
		ds   []string
	}
	rows := make([]row, 0, min(len(body.Contacts), contactsMax))
	for _, ct := range body.Contacts {
		ct.Name = strings.TrimSpace(ct.Name)
		var nums []model.ContactNumber
		var ds []string
		for _, n := range ct.Numbers {
			n.Number = strings.TrimSpace(n.Number)
			if d := digitsOf(n.Number); d != "" {
				nums, ds = append(nums, n), append(ds, d)
			}
		}
		if len(nums) == 0 {
			continue
		}
		ct.Numbers = nums
		rows = append(rows, row{ct, fold(ct.Name), ds})
	}
	slices.SortStableFunc(rows, func(a, b row) int { return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.c.Name, b.c.Name)) })
	rows = rows[:min(len(rows), contactsMax)]
	recents := slices.Clone(body.Recents)
	recents = slices.DeleteFunc(recents, func(r model.RecentCall) bool { return strings.TrimSpace(r.Number) == "" && r.Name == "" })
	slices.SortStableFunc(recents, func(a, b model.RecentCall) int { return b.Time.Compare(a.Time) })
	recents = recents[:min(len(recents), recentsMax)]

	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.box(phone)
	b.contacts, b.names, b.digits = make([]model.Contact, len(rows)), make([]string, len(rows)), make([][]string, len(rows))
	for i, r := range rows {
		b.contacts[i], b.names[i], b.digits[i] = r.c, r.name, r.ds
	}
	b.recents, b.syncedAt = recents, now
	for i := range b.recents { // name unknown to the call log: take it from the contacts
		if b.recents[i].Name == "" {
			b.recents[i].Name = b.nameFor(b.recents[i].Number)
		}
	}
}

// nameFor returns the contact name of a number ("" if unknown). Caller holds the lock.
func (b *contactsBox) nameFor(number string) string {
	d := digitsOf(number)
	if d == "" {
		return ""
	}
	for i, ds := range b.digits {
		if slices.ContainsFunc(ds, func(x string) bool { return sameDigits(x, d) }) {
			return b.contacts[i].Name
		}
	}
	return ""
}

// name returns phone's contact name for number ("" if unknown or not synced).
func (c *contactsCache) name(phone, number string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b := c.m[phone]; b != nil {
		return b.nameFor(number)
	}
	return ""
}

// get returns the contacts and recents matching q (all for ""), and whether a sync should be requested now
// (empty or stale, not asked recently).
func (c *contactsCache) get(phone, q string, now time.Time) (contacts []model.Contact, recents []model.RecentCall, syncedAt time.Time, ask bool) {
	m := newMatcher(q)
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.box(phone)
	contacts, recents = []model.Contact{}, []model.RecentCall{}
	for i, ct := range b.contacts {
		if m.match(b.names[i], b.digits[i]) {
			ct.Numbers = slices.Clone(ct.Numbers)
			contacts = append(contacts, ct)
		}
	}
	for _, r := range b.recents {
		if m.match(fold(r.Name), []string{digitsOf(r.Number)}) {
			recents = append(recents, r)
		}
	}
	if (b.syncedAt.IsZero() || now.Sub(b.syncedAt) > contactsStale) && now.Sub(b.askedAt) > contactsAskEvery {
		b.askedAt, ask = now, true
	}
	return contacts, recents, b.syncedAt, ask
}

// matcher: every word of the query in the folded name, or (for a number-like query) its digits in a number.
type matcher struct {
	words  []string
	digits string
}

func newMatcher(q string) matcher {
	q = strings.TrimSpace(q)
	m := matcher{words: strings.Fields(fold(q))}
	if strings.IndexFunc(q, func(r rune) bool { return !strings.ContainsRune("0123456789+-() ./#*", r) }) < 0 {
		m.digits = digitsOf(q)
	}
	return m
}

func (m matcher) match(name string, numbers []string) bool {
	if len(m.words) == 0 {
		return true
	}
	if m.digits != "" && slices.ContainsFunc(numbers, func(d string) bool { return strings.Contains(d, m.digits) }) {
		return true
	}
	for _, w := range m.words {
		if !strings.Contains(name, w) {
			return false
		}
	}
	return true
}

func digitsOf(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// sameDigits: equal, or one ends with the other and they share at least minSuffix digits (country/trunk prefix).
func sameDigits(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if len(a) < len(b) {
		a, b = b, a
	}
	return a == b || (len(b) >= minSuffix && strings.HasSuffix(a, b))
}

// fold lower-cases s and strips accents: "Zoë Ångström" → "zoe angstrom". Combining marks are dropped too.
func fold(s string) string {
	var sb strings.Builder
	for _, r := range s {
		r = unicode.ToLower(r)
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if f, ok := foldMap[r]; ok {
			sb.WriteString(f)
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

var foldMap = func() map[rune]string {
	m := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'ł': "l", 'đ': "d", 'ð': "d", 'þ': "th", 'ı': "i", 'ħ': "h", 'ŧ': "t", 'ŀ': "l"}
	for base, rs := range map[string]string{
		"a": "àáâãäåāăąǎǟǡǻȁȃȧạảấầẩẫậắằẳẵặ",
		"c": "çćĉċč",
		"d": "ďḍ",
		"e": "èéêëēĕėęěȅȇȩẹẻẽếềểễệ",
		"g": "ĝğġģǧǵ",
		"h": "ĥḥ",
		"i": "ìíîïĩīĭįǐȉȋỉị",
		"j": "ĵǰ",
		"k": "ķǩ",
		"l": "ĺļľḷ",
		"n": "ñńņňǹṅṇ",
		"o": "òóôõöōŏőơǒǫȍȏȯọỏốồổỗộớờởỡợ",
		"r": "ŕŗřȑȓṛ",
		"s": "śŝşšșṡṣ",
		"t": "ţťțṭ",
		"u": "ùúûüũūŭůűųưǔǖǘǚǜȕȗụủứừửữự",
		"w": "ŵẁẃẅ",
		"y": "ýÿŷȳỳỵỷỹ",
		"z": "źżžẓ",
	} {
		for _, r := range rs {
			m[r] = base
		}
	}
	return m
}()

// ---- messages and endpoint -----------------------------------------------------------------------------

func (s *Server) onContactsSync(m model.Msg) {
	var b model.ContactsSyncBody
	if json.Unmarshal(m.Body, &b) != nil {
		return
	}
	s.cts.replace(m.From, b, s.now())
	logf("contacts: synced %d contacts, %d recent calls from %s", len(b.Contacts), len(b.Recents), s.phoneName(m.From, m.FromName))
}

// getContacts: {"contacts":[…],"recents":[…],"syncedAt"}; asks the phone when empty or older than 30 min.
func (s *Server) getContacts(w http.ResponseWriter, r *http.Request) {
	d, ok := s.telephonyPhone(w, r, r.PathValue("phoneId"))
	if !ok {
		return
	}
	q := r.URL.Query().Get("q")
	if len(q) > 100 {
		q = q[:100]
	}
	contacts, recents, synced, ask := s.cts.get(d.ID, q, s.now())
	if ask && !s.opt.Demo {
		logf("contacts: asking %s for its contacts", d.Name)
		s.send(s.newMsgFor(r, model.MsgContactsRequest, d.ID, struct{}{}))
	}
	out := struct {
		Contacts []model.Contact    `json:"contacts"`
		Recents  []model.RecentCall `json:"recents"`
		SyncedAt *time.Time         `json:"syncedAt,omitempty"`
	}{Contacts: contacts, Recents: recents}
	if !synced.IsZero() {
		out.SyncedAt = &synced
	}
	writeJSON(w, http.StatusOK, out)
}
