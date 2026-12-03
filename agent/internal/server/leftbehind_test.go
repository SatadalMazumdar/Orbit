// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestLeftBehindEverywhere(t *testing.T) {
	e, _, cards := p25Env(t)
	e.phone(t, "android-2")
	beeping := false
	oldStart, oldStop := startAlertBeep, stopAlertBeep
	startAlertBeep, stopAlertBeep = func() { beeping = true }, func() { beeping = false }
	t.Cleanup(func() { startAlertBeep, stopAlertBeep = oldStart, oldStop })

	e.asPhoneMsg(t, "android-1", "lb1", model.MsgLeftBehindAlert, model.LeftBehindAlertBody{ID: "bt:buds", On: true, Item: "Buds", Kind: "accessory", Place: "Cafe", Why: "Left home Wi-Fi · 350 m away"})
	if !beeping || len(*cards) != 1 || (*cards)[0].ID != "lb:bt:buds" || !(*cards)[0].Sticky || !strings.HasPrefix((*cards)[0].Text, "Left home Wi-Fi · 350 m away") {
		t.Fatalf("beep %v cards %+v", beeping, *cards)
	}
	if v := e.srv.leftBehindView(); len(v["alerts"].([]lbAlert)) != 1 {
		t.Fatalf("view %+v", v)
	}
	if in := ofType(e.inbox(t, "android-2"), model.MsgLeftBehindAlert); len(in) != 1 || !strings.Contains(string(in[0].Body), `"why":"Left home Wi-Fi`) {
		t.Fatalf("relayed to the other phone: %+v", in)
	}

	// dismissed on this PC: gone here, sound off, every phone told
	if w := e.req("POST", "/api/left-behind", local, "session", `{"id":"bt:buds"}`); w.Code != 200 {
		t.Fatalf("dismiss %d %s", w.Code, w.Body)
	}
	e.srv.bg.Wait()
	if beeping || len(*cards) != 0 {
		t.Fatalf("after dismiss beep %v cards %+v", beeping, *cards)
	}
	in := ofType(e.inbox(t, "android-1"), model.MsgLeftBehindAlert)
	var b model.LeftBehindAlertBody
	if len(in) == 0 || json.Unmarshal(in[len(in)-1].Body, &b) != nil || b.On || b.ID != "bt:buds" {
		t.Fatalf("dismiss msg %+v", in)
	}
	// the same alert again (an echo) stays dismissed
	e.asPhoneMsg(t, "android-1", "lb2", model.MsgLeftBehindAlert, model.LeftBehindAlertBody{ID: "bt:buds", On: true, Item: "Buds"})
	if beeping || len(*cards) != 0 {
		t.Fatal("a dismissed alert came back")
	}

	// a global snooze from a phone: new alerts stay quiet
	e.asPhoneMsg(t, "android-2", "lb3", model.MsgLeftBehindAlert, model.LeftBehindAlertBody{ID: "*", On: false, SnoozeUntil: ptrTime(e.srv.now().Add(lbSnoozeFor))})
	e.asPhoneMsg(t, "android-1", "lb4", model.MsgLeftBehindAlert, model.LeftBehindAlertBody{ID: "phone:p2", On: true, Item: "Pixel"})
	if beeping || len(*cards) != 0 {
		t.Fatal("alert while snoozed")
	}
	if w := e.req("GET", "/api/left-behind", local, "session", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "snoozeUntil") {
		t.Fatalf("get %d %s", w.Code, w.Body)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
