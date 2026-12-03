// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func sampleContacts() model.ContactsSyncBody {
	return model.ContactsSyncBody{
		Contacts: []model.Contact{
			{ID: "3", Name: "Zoë Ångström", Numbers: []model.ContactNumber{{Number: "+44 20 7946 0958", Label: "Work"}}},
			{ID: "1", Name: "ana Silva", Starred: true, Numbers: []model.ContactNumber{{Number: "+1 (555) 010-0100", Label: "Mobile"}}},
			{ID: "2", Name: "José Álvarez", Numbers: []model.ContactNumber{{Number: "555 0199"}, {Number: "  "}}},
			{ID: "4", Name: "No Number", Numbers: []model.ContactNumber{{Number: "n/a"}}},
			{ID: "5", Name: "Bob", Numbers: []model.ContactNumber{{Number: "+15550177"}}},
		},
		Recents: []model.RecentCall{
			{Number: "5550100100", Type: model.RecentMissed, Time: t0().Add(-time.Hour)},
			{Number: "+15550177", Name: "Bob", Type: model.RecentOut, Time: t0(), DurationSec: 42},
			{Number: "999", Type: model.RecentIn, Time: t0().Add(-2 * time.Hour)},
		},
	}
}

func names(cs []model.Contact) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

func TestContactsFilter(t *testing.T) {
	var c contactsCache
	c.replace("p", sampleContacts(), t0())
	all, rec, synced, ask := c.get("p", "", t0())
	eq(t, "A–Z, only contacts with a number", names(all), []string{"ana Silva", "Bob", "José Álvarez", "Zoë Ångström"})
	if !synced.Equal(t0()) || ask {
		t.Errorf("synced %v ask %v", synced, ask)
	}
	if len(all[2].Numbers) != 1 {
		t.Errorf("blank number kept: %+v", all[2].Numbers)
	}
	if len(rec) != 3 || rec[0].Name != "Bob" || rec[1].Name != "ana Silva" || rec[2].Name != "" {
		t.Errorf("recents newest first, names filled from contacts: %+v", rec)
	}
	for q, want := range map[string][]string{
		"zoe":           {"Zoë Ångström"},
		"ANGSTROM":      {"Zoë Ångström"},
		"jose alv":      {"José Álvarez"},
		"álv JOSÉ":      {"José Álvarez"},
		"silva ana":     {"ana Silva"},
		"5550100":       {"ana Silva"},
		"(555) 010":     {"ana Silva"},
		"+1 555-010":    {"ana Silva"},
		"0199":          {"José Álvarez"},
		"555":           {"ana Silva", "Bob", "José Álvarez"},
		"7946 0958":     {"Zoë Ångström"},
		"nobody":        {},
		"No Number":     {},
		"a1":            {},
		"  ":            {"ana Silva", "Bob", "José Álvarez", "Zoë Ångström"},
		"Zoë":          {"Zoë Ångström"}, // decomposed accent in the query
		"bob 15550177":  {},               // mixed words: name must hold every word
		"Bob\t":         {"Bob"},
		"20 7946 09 58": {"Zoë Ångström"},
	} {
		got, _, _, _ := c.get("p", q, t0())
		eq(t, "q="+q, names(got), want)
	}
	_, rec, _, _ = c.get("p", "ana", t0())
	if len(rec) != 1 || rec[0].Type != model.RecentMissed {
		t.Errorf("recents by contact name: %+v", rec)
	}
	_, rec, _, _ = c.get("p", "99", t0())
	if len(rec) != 1 || rec[0].Number != "999" {
		t.Errorf("recents by number: %+v", rec)
	}
	if n := c.name("p", "+1 555 010 0100"); n != "ana Silva" {
		t.Errorf("name for number: %q", n)
	}
	if n := c.name("p", "0100"); n != "" {
		t.Errorf("short suffixes must not match: %q", n)
	}
}

func TestContactsLimitsAndStale(t *testing.T) {
	var c contactsCache
	if _, _, _, ask := c.get("p", "", t0()); !ask {
		t.Fatal("empty cache must ask")
	}
	if _, _, _, ask := c.get("p", "", t0().Add(5*time.Second)); ask {
		t.Fatal("asked again within 15 s")
	}
	var b model.ContactsSyncBody
	for i := range contactsMax + 10 {
		b.Contacts = append(b.Contacts, model.Contact{ID: model.FlexID(rune('a' + i%26)), Name: "x", Numbers: []model.ContactNumber{{Number: "1"}}})
	}
	for range recentsMax + 5 {
		b.Recents = append(b.Recents, model.RecentCall{Number: "1", Type: model.RecentIn, Time: t0()})
	}
	c.replace("p", b, t0())
	all, rec, _, ask := c.get("p", "", t0().Add(time.Minute))
	if len(all) != contactsMax || len(rec) != recentsMax || ask {
		t.Fatalf("limits: %d %d ask %v", len(all), len(rec), ask)
	}
	if _, _, _, ask := c.get("p", "", t0().Add(31*time.Minute)); !ask {
		t.Fatal("stale cache must ask")
	}
}

func TestContactsEndpoint(t *testing.T) {
	e := newEnv(t, nil)
	e.telPhone(t, "android-1", "")
	e.phone(t, "android-2")
	w := e.req("GET", "/api/contacts/android-1", local, testKey, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `{"contacts":[],"recents":[]}`) {
		t.Fatalf("get: %d %s", w.Code, w.Body)
	}
	if ms := e.inbox(t, "android-1"); len(ms) != 1 || ms[0].Type != model.MsgContactsRequest {
		t.Errorf("contacts_request: %+v", ms)
	}
	if w = e.req("GET", "/api/contacts/android-2", local, testKey, ""); w.Code != 400 {
		t.Errorf("phone without telephony: %d", w.Code)
	}
	if w = e.req("GET", "/api/contacts/nope", local, testKey, ""); w.Code != 404 {
		t.Errorf("unknown phone: %d", w.Code)
	}
	// After a call the phone broadcasts its contacts: cached here, not queued for the other phone.
	e.msg(t, model.Msg{ID: "k1", Type: model.MsgContactsSync, From: "android-1", To: "*", Time: t0(), Body: body(sampleContacts())}, nil)
	if ms := e.inbox(t, "android-2"); slices.ContainsFunc(ms, func(m model.Msg) bool { return m.Type == model.MsgContactsSync }) {
		t.Errorf("contacts_sync queued for another phone: %+v", ms)
	}
	w = e.req("GET", "/api/contacts/android-1?q="+url.QueryEscape("josé"), local, testKey, "")
	var r struct {
		Contacts []model.Contact
		Recents  []model.RecentCall
		SyncedAt *time.Time
	}
	if json.Unmarshal(w.Body.Bytes(), &r) != nil || r.SyncedAt == nil || len(r.Contacts) != 1 || r.Contacts[0].ID != "2" || len(r.Recents) != 0 {
		t.Fatalf("filtered: %s", w.Body)
	}
	// SMS threads without a name get it from the contacts.
	e.msg(t, model.Msg{ID: "s1", Type: model.MsgSMSSync, From: "android-1", To: "self1", Time: t0(),
		Body: json.RawMessage(`{"threads":[{"threadId":"7","address":"+15550100100","messages":[]},{"threadId":"8","address":"12345","messages":[]}]}`)}, nil)
	w = e.req("GET", "/api/sms/android-1", local, testKey, "")
	var s struct{ Threads []model.SMSThread }
	if json.Unmarshal(w.Body.Bytes(), &s) != nil || len(s.Threads) != 2 {
		t.Fatalf("sms: %s", w.Body)
	}
	for _, th := range s.Threads {
		if want := map[model.FlexID]string{"7": "ana Silva", "8": ""}[th.ThreadID]; th.Name != want {
			t.Errorf("thread %s name %q, want %q", th.ThreadID, th.Name, want)
		}
	}
}
