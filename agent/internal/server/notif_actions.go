// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// Replies and buttons for phone notifications (PROTOCOL 47). A phone lists a notification's buttons in its
// `notification`; the dashboard (or a toast's reply box) asks this PC to press one, this PC sends
// `notification_action` to the phone that owns it, and the phone answers with `notification_action_result`. The
// phone decides: it presses only buttons it listed, of a notification still showing, for a paired PC.

const (
	maxNotifActions  = 6
	maxActionTitle   = 40   // characters of a button's label
	maxReplyText     = 4000 // bytes of a reply
	maxActionError   = 200  // characters of the phone's error
	notifActionIndex = 31   // a notification has a handful of actions; anything past this is junk
)

// notifActionWait is how long the dashboard's request waits for the phone's answer (a var for tests).
var notifActionWait = 15 * time.Second

// actionHints are the meanings a phone may give a button (Android's semantic actions).
var actionHints = []string{"reply", "mark_read", "mark_unread", "delete", "archive", "mute", "unmute", "thumbs_up",
	"thumbs_down", "call"}

// notifActionOpen is how long a request the phone hasn't answered blocks the same request again (its inbox time).
const notifActionOpen = ringTTL

// notifActs holds the dashboard requests waiting for the phone's answer, by request id, and the requests the phone
// hasn't answered yet by what they ask (phone, notification, button, text), so a retry after "no answer yet" can't
// send the same reply twice.
type notifActs struct {
	mu   sync.Mutex
	wait map[string]chan model.NotificationActionResultBody
	open map[string]openAction
}

type openAction struct {
	id string
	at time.Time
}

// begin opens a request for what (a new id), or returns the open one's id with dup = true.
func (n *notifActs) begin(what string, now time.Time) (id string, dup bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for k, o := range n.open {
		if now.Sub(o.at) > notifActionOpen {
			delete(n.open, k)
		}
	}
	if o, ok := n.open[what]; ok {
		return o.id, true
	}
	if n.open == nil {
		n.open = map[string]openAction{}
	}
	id = config.RandomHex(8)
	n.open[what] = openAction{id, now}
	return id, false
}

// done closes request id (answered): the same request may be sent again.
func (n *notifActs) done(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for k, o := range n.open {
		if o.id == id {
			delete(n.open, k)
		}
	}
}

func openKey(it model.FeedItem, a model.NotifAction, text string) string {
	return it.From + "\x00" + it.Key + "\x00" + strconv.Itoa(a.Index) + "\x00" + text
}

func (n *notifActs) add(id string) chan model.NotificationActionResultBody {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.wait == nil {
		n.wait = map[string]chan model.NotificationActionResultBody{}
	}
	ch := make(chan model.NotificationActionResultBody, 1)
	n.wait[id] = ch
	return ch
}

// take removes and returns the waiter of id (nil when nobody waits any more).
func (n *notifActs) take(id string) chan model.NotificationActionResultBody {
	n.mu.Lock()
	defer n.mu.Unlock()
	ch := n.wait[id]
	delete(n.wait, id)
	return ch
}

// feedActions keeps a phone's buttons within bounds: at most maxNotifActions, each index once, a clean label, a
// known hint. An extension's notification (docs/EXTENSIONS.md) has no phone to press anything on.
func feedActions(from string, in []model.NotifAction) []model.NotifAction {
	if strings.HasPrefix(from, "x:") || len(in) == 0 {
		return nil
	}
	var out []model.NotifAction
	for _, a := range in {
		if len(out) == maxNotifActions {
			break
		}
		title := platform.CleanDisplay(a.Title, maxActionTitle)
		if title == "" || a.Index < 0 || a.Index > notifActionIndex ||
			slices.ContainsFunc(out, func(o model.NotifAction) bool { return o.Index == a.Index }) {
			continue
		}
		hint := a.Hint
		if !slices.Contains(actionHints, hint) {
			hint = ""
		}
		out = append(out, model.NotifAction{Index: a.Index, Title: title, Reply: a.Reply, Hint: hint})
	}
	return out
}

// replyAction is the item's first button that takes text, preferring one the app calls "reply".
func replyAction(it model.FeedItem) (model.NotifAction, bool) {
	i := slices.IndexFunc(it.Actions, func(a model.NotifAction) bool { return a.Reply && a.Hint == "reply" })
	if i < 0 {
		i = slices.IndexFunc(it.Actions, func(a model.NotifAction) bool { return a.Reply })
	}
	if i < 0 {
		return model.NotifAction{}, false
	}
	return it.Actions[i], true
}

// feedItem is a copy of the feed item id.
func (s *Server) feedItem(id string) (model.FeedItem, bool) {
	s.feedMu.Lock()
	defer s.feedMu.Unlock()
	i := slices.IndexFunc(s.feed, func(it model.FeedItem) bool { return it.ID == id })
	if i < 0 {
		return model.FeedItem{}, false
	}
	return s.feed[i], true
}

// notifActionErr is why an action can't be sent: the HTTP status and a short message. nil = it can.
type notifActionErr struct {
	code int
	msg  string
}

// prepareNotifAction checks a request against the feed: the item, its button, the reply text and the pairing.
func (s *Server) prepareNotifAction(id string, index int, text string) (model.FeedItem, model.NotifAction, string, *notifActionErr) {
	it, found := s.feedItem(id)
	if !found || !validID(id) {
		return it, model.NotifAction{}, "", &notifActionErr{http.StatusNotFound, "That notification is gone"}
	}
	i := slices.IndexFunc(it.Actions, func(a model.NotifAction) bool { return a.Index == index })
	if i < 0 {
		return it, model.NotifAction{}, "", &notifActionErr{http.StatusNotFound, "That button is gone"}
	}
	a := it.Actions[i]
	text = strings.TrimSpace(text)
	switch {
	case !a.Reply:
		text = ""
	case text == "":
		return it, a, "", &notifActionErr{http.StatusBadRequest, "Type a reply first"}
	case len(text) > maxReplyText:
		return it, a, "", &notifActionErr{http.StatusBadRequest, "That reply is too long"}
	}
	if !s.pairedPhone(it.From) {
		return it, a, "", &notifActionErr{http.StatusConflict, "This PC isn't paired with " + cmp.Or(it.FromName, "that phone") + ", so it can't reply for it"}
	}
	return it, a, text, nil
}

// sendNotifAction sends request id to the phone that owns the item.
func (s *Server) sendNotifAction(id string, it model.FeedItem, a model.NotifAction, text, origin string) {
	b := model.NotificationActionBody{RequestID: id, Key: it.Key, Index: a.Index, Title: a.Title, Text: text}
	s.send(withOrigin(s.newMsg(model.MsgNotificationAction, it.From, b), origin))
}

// postNotificationAction: POST /api/notifications/{id}/action (local) {"index", "text"?} → presses that button on the
// phone (with text: replies) and waits up to 15 s for the phone's answer: 200 {"ok":true} when done,
// 202 {"ok":true,"pending":true} when the phone hasn't answered yet (asleep, or asking its user), 409 {"error"} when
// the phone refused or failed, 404 when the item or button is gone, 400 for a missing or too long reply.
func (s *Server) postNotificationAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Index *int   `json:"index"`
		Text  string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Index == nil {
		writeErr(w, http.StatusBadRequest, "index is required")
		return
	}
	it, a, text, perr := s.prepareNotifAction(r.PathValue("id"), *in.Index, in.Text)
	if perr != nil {
		writeErr(w, perr.code, perr.msg)
		return
	}
	id, dup := s.nacts.begin(openKey(it, a, text), s.now())
	if dup { // the same request is still out there: the phone answers it once
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "pending": true})
		return
	}
	// waiting before sending: an answer can't arrive before its waiter
	ch := s.nacts.add(id)
	s.sendNotifAction(id, it, a, text, originOf(r))
	t := time.NewTimer(notifActionWait)
	defer t.Stop()
	select {
	case res := <-ch:
		if !res.OK {
			writeErr(w, http.StatusConflict, cmp.Or(res.Error, "The phone couldn't do that"))
			return
		}
		ok(w)
	case <-t.C:
		s.nacts.take(id) // a late answer shows as a toast when it failed (onNotifActionResult)
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "pending": true})
	case <-r.Context().Done():
		s.nacts.take(id)
	}
}

// onNotifActionResult: the phone's answer (to this PC, from a paired phone: handle checked both). A dashboard
// request still waiting gets it; otherwise (a toast's reply, or a request that stopped waiting) a failure shows as
// a toast and a success says nothing.
func (s *Server) onNotifActionResult(m model.Msg, from string) {
	var b model.NotificationActionResultBody
	if json.Unmarshal(m.Body, &b) != nil || !validID(b.RequestID) {
		return
	}
	b.Error = platform.CleanDisplay(b.Error, maxActionError)
	s.nacts.done(b.RequestID)
	if ch := s.nacts.take(b.RequestID); ch != nil {
		ch <- b
		return
	}
	if !b.OK {
		s.notify(platform.Note{Device: from, Title: "Not sent", Text: cmp.Or(b.Error, "The phone couldn't do that"), Silent: true})
	}
}

// ToastReply handles a toast's Send ("orbit:notif:reply:<feed id>:<index>") with the typed text. The arguments name
// the feed item and the button only; the phone still checks the button is one it listed.
func (s *Server) ToastReply(args, text string) {
	rest, ok := strings.CutPrefix(args, platform.ToastReplyPrefix)
	id, idx, _ := strings.Cut(rest, ":")
	index, err := strconv.Atoi(idx)
	if !ok || err != nil {
		logf("toast: ignored a reply")
		return
	}
	it, a, text, perr := s.prepareNotifAction(id, index, text)
	if perr != nil {
		if perr.code != http.StatusNotFound || it.ID != "" { // a gone item: the toast was old, nothing to say
			s.notify(platform.Note{Title: "Not sent", Text: perr.msg, Silent: true})
		} else {
			logf("toast: reply: notification gone")
		}
		return
	}
	if !a.Reply {
		logf("toast: reply to a button without a text box")
		return
	}
	id, dup := s.nacts.begin(openKey(it, a, text), s.now())
	if dup {
		logf("toast: reply already sent, waiting for the phone")
		return
	}
	s.sendNotifAction(id, it, a, text, model.OriginLocal) // typed into this PC's own toast: the user is here
}
