// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"strings"
	"testing"
)

// PROTOCOL 34: the theme is validated, stored and handed to the islands; "system" takes the OS accent.
func TestTheme(t *testing.T) {
	type call struct {
		mode   string
		accent uint32
		custom bool
	}
	var got []call
	oldS, oldA := setTheme, systemAccent
	t.Cleanup(func() { setTheme, systemAccent = oldS, oldA })
	setTheme = func(m string, a uint32, c bool) { got = append(got, call{m, a, c}) }
	systemAccent = func() (uint32, bool) { return 0x0078D4, true }
	e := newEnv(t, nil)
	if w := e.req("PUT", "/api/config", local, "session", `{"theme":{"mode":"dark","palette":"rose"}}`); w.Code != 200 {
		t.Fatalf("put %d %s", w.Code, w.Body)
	}
	if last := got[len(got)-1]; last != (call{"dark", 0xF43F5E, true}) {
		t.Fatalf("islands %+v", got)
	}
	e.req("PUT", "/api/config", local, "session", `{"theme":{"palette":"system"}}`)
	if last := got[len(got)-1]; last != (call{"dark", 0x0078D4, true}) {
		t.Fatalf("system accent %+v", got)
	}
	if w := e.req("GET", "/api/app/accent", local, "session", ""); !strings.Contains(w.Body.String(), `"#0078d4"`) {
		t.Fatalf("accent %s", w.Body)
	}
	if w := e.req("PUT", "/api/config", local, "session", `{"theme":{"palette":"neon"}}`); w.Code != 400 {
		t.Fatalf("bad palette %d", w.Code)
	}
	e.req("PUT", "/api/config", local, "session", `{"theme":{"mode":"system","palette":"mono"}}`)
	if last := got[len(got)-1]; last.custom || last.mode != "system" {
		t.Fatalf("mono %+v", last)
	}
}
