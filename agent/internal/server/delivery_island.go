// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// Orders on the island (PROTOCOL 38). A paired phone's notifications from food, grocery and parcel apps (Zomato,
// Swiggy, Blinkit, Zepto…) become one live "delivery" card per app: "<App> · <stage>", the app's latest line, a
// progress bar (the app's own when its notification has one, else the stage: placed, preparing, on the way,
// arriving, delivered) and a countdown when the text says "in N min". The phone forwards these apps' ongoing
// tracking notifications too (Live); those update only the card, never a toast. A new order or a new stage opens
// the island; "Delivered" stays 5 min; a cancelled order or the tracking notification going away removes it; ×
// hides it until the next stage. The island setting "Order tracking" (config island.deliveries) turns it off.

const (
	deliveryCardPrefix = "delivery:"
	deliveryDoneTTL    = 5 * time.Minute
	deliveryStaleTTL   = 3 * time.Hour
	deliveryNearMin    = 5 // "arriving in N min": arriving at most this far out, else still on the way // a card nobody updates (the phone went away) doesn't stay forever
)

// deliveryApps are the apps tracked: package → name on the card.
var deliveryApps = map[string]string{
	"com.application.zomato":           "Zomato",
	"in.swiggy.android":                "Swiggy",
	"com.grofers.customerapp":          "Blinkit",
	"com.zeptoconsumerapp":             "Zepto",
	"com.bigbasket.mobileapp":          "bigbasket",
	"com.dunzo.user":                   "Dunzo",
	"com.done.faasos":                  "EatSure",
	"com.flipkart.android":             "Flipkart",
	"in.amazon.mShop.android.shopping": "Amazon",
	"com.myntra.android":               "Myntra",
	"com.jio.jiomart":                  "JioMart",
	"com.ubercab.eats":                 "Uber Eats",
	"com.dd.doordash":                  "DoorDash",
	"com.grubhub.android":              "Grubhub",
	"com.deliveroo.orderapp":           "Deliveroo",
	"com.instacart.client":             "Instacart",
	"com.global.foodpanda.android":     "foodpanda",
}

type deliveryStage int

const (
	stageNone deliveryStage = iota
	stagePlaced
	stagePreparing
	stageOnTheWay
	stageArriving
	stageDelivered
	stageCancelled
)

// deliverySteps are the steps an order card names (stagePlaced … stageDelivered).
var deliverySteps = []string{"Placed", "Preparing", "On the way", "Arriving", "Delivered"}

var stageInfo = map[deliveryStage]struct {
	label    string
	progress float64
}{
	stagePlaced:    {"Order placed", 0.12},
	stagePreparing: {"Preparing", 0.35},
	stageOnTheWay:  {"On the way", 0.62},
	stageArriving:  {"Arriving", 0.88},
	stageDelivered: {"Delivered", 1},
}

// stageWords, latest stage first: the first stage with a phrase in the text wins ("picked up and arriving" is
// arriving). Phrases are specific enough that ads ("get it delivered in 10 minutes", "order now") match nothing.
var stageWords = []struct {
	stage deliveryStage
	words []string
}{
	{stageCancelled, []string{"order cancelled", "order canceled", "order has been cancelled", "order has been canceled",
		"order was cancelled", "order was canceled", "has been cancelled", "has been canceled", "was cancelled", "was canceled"}},
	{stageDelivered, []string{"has been delivered", "was delivered", "order delivered", "is delivered", "got delivered",
		"delivered successfully", "successfully delivered", "enjoy your meal", "enjoy your order", "delivery completed",
		"order completed"}},
	{stageArriving, []string{"arriving", "almost there", "near your location", "reached your location",
		"has reached", "at your doorstep", "at your door", "is at your", "has arrived", "arrived", "minutes away",
		"mins away", "min away", "around the corner", "reached your", "is outside", "at the gate", "rider has reached",
		"valet has reached", "partner has reached"}},
	{stageOnTheWay, []string{"out for delivery", "on the way", "on its way", "on their way", "picked up", "en route",
		"is coming", "heading to you", "heading your way", "dispatched", "shipped", "left the store", "left the restaurant",
		"rider is", "delivery partner is", "valet is", "order is out", "is out for", "order picked", "picked your order",
		"will arrive", "will reach", "reaching you", "reaching in", "reach you in", "arrives in", "arriving by",
		"will be delivered", "delivery in", "on route", "food is on", "order is on"}},
	{stagePreparing, []string{"being prepared", "preparing your", "is preparing", "food is ready", "order is ready", "being packed",
		"packing your", "order is packed", "has been packed", "rider assigned", "delivery partner assigned", "partner assigned", "accepted your order",
		"order accepted", "being cooked", "cooking your", "order packed", "packed your", "ready for pickup",
		"valet assigned", "executive assigned", "is being packed", "packing", "restaurant accepted", "store accepted"}},
	{stagePlaced, []string{"order placed", "order confirmed", "order received", "has been placed", "was placed",
		"order is confirmed", "confirmed your order", "received your order", "thanks for your order",
		"thank you for your order", "order is placed", "order successful", "order is successful", "we've received",
		"we have received", "order booked", "order is booked"}},
}

// deliveryOwnOrder: the text is about the user's own order (not an offer).
var deliveryOwnOrder = regexp.MustCompile(`(?i)\byour (?:\w+ )?(?:order|food|items|groceries|package|parcel|delivery)\b`)

// deliveryMinutes finds "in 12 min", "12 mins", "10-15 minutes" (the upper end of a range).
var deliveryMinutes = regexp.MustCompile(`(?i)\b(\d{1,3})(?:\s*(?:-|–|to)\s*(\d{1,3}))?\s*(?:min|mins|minute|minutes)\b`)

// deliveryStageOf is the stage the text announces (stageNone when it says none).
func deliveryStageOf(text string) deliveryStage {
	t := strings.ToLower(text)
	for _, sw := range stageWords {
		for _, w := range sw.words {
			if strings.Contains(t, w) {
				return sw.stage
			}
		}
	}
	return stageNone
}

// deliveryETA is the minutes the text says the order is away (0 = none, or implausible).
func deliveryETA(text string) int {
	m := deliveryMinutes.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(cmp.Or(m[2], m[1]))
	if n <= 0 || n > 180 {
		return 0
	}
	return n
}

// deliveryOrder is what the card shows now for one app on one phone.
type deliveryOrder struct {
	key       string // the notification it last came from
	live      bool   // … an ongoing tracking one
	stage     deliveryStage
	dismissed deliveryStage // × on this stage: hidden until a later one
}

type deliveryState struct {
	mu     sync.Mutex
	orders map[string]*deliveryOrder // card ID → order
}

var deliveryStates sync.Map // *Server → *deliveryState

func (s *Server) deliveries() *deliveryState {
	v, _ := deliveryStates.LoadOrStore(s, &deliveryState{orders: map[string]*deliveryOrder{}})
	return v.(*deliveryState)
}

// deliveryIslandOn: the setting (default on); never in demo mode.
func (s *Server) deliveryIslandOn() bool { return !s.opt.Demo && s.cfg.Get().Island.DeliveriesOn() }

// deliveryCard updates the app's order card from a phone notification. It reports whether the notification is a
// tracked order's (a Live one then shows only on the card).
func (s *Server) deliveryCard(phone, phoneName string, b model.NotificationBody, appLabel string) bool {
	name, ok := deliveryApps[b.Pkg]
	if !ok || !s.deliveryIslandOn() {
		return false
	}
	text := strings.TrimSpace(b.Title + "\n" + b.Text)
	stage, eta := deliveryStageOf(text), deliveryETA(text)
	if stage == stageNone && eta > 0 && deliveryOwnOrder.MatchString(text) { // "your order · 8 mins": on its way
		stage = stageOnTheWay
		if eta <= deliveryNearMin {
			stage = stageArriving
		}
	}
	if stage == stageArriving && eta > deliveryNearMin { // "arriving in 25 mins" the whole ride: still on the way
		stage = stageOnTheWay
	}
	id := deliveryCardPrefix + phone + ":" + b.Pkg
	st := s.deliveries()
	st.mu.Lock()
	o := st.orders[id]
	if stage == stageNone {
		if !b.Live && b.ProgressMax <= 0 { // not about an order (an offer, a reminder): nothing to track
			st.mu.Unlock()
			logf("orders: %s: a notification without an order stage", name) // never its text
			return false
		}
		stage = stagePlaced
		if o != nil && o.stage != stageCancelled {
			stage = o.stage // a live update without a stage word (the rider's distance): the stage stays
		}
	}
	if stage == stageCancelled {
		delete(st.orders, id)
		st.mu.Unlock()
		s.HideCard(id)
		return true
	}
	if o == nil || o.stage == stageDelivered && stage < stageDelivered && b.Key != o.key {
		o = &deliveryOrder{} // a new order (after the last one was delivered)
		st.orders[id] = o
	}
	if stage < o.stage && b.Key == o.key {
		stage = o.stage // the app re-posted an older line on the same notification: never go backwards
	}
	o.key, o.stage, o.live = b.Key, stage, b.Live
	logf("orders: %s: stage %d (live %v, bar %d/%d)", name, stage, b.Live, b.Progress, b.ProgressMax)
	hidden := o.dismissed != stageNone && stage <= o.dismissed
	st.mu.Unlock()
	if hidden {
		return true
	}

	info := stageInfo[stage]
	progress := info.progress
	if b.ProgressMax > 0 && b.Progress >= 0 && stage < stageDelivered { // the app's own bar
		progress = max(float64(min(b.Progress, b.ProgressMax))/float64(b.ProgressMax), 0.05)
	}
	line := strings.TrimSpace(b.Text)
	if line == "" || deliveryStageOf(b.Title) != stageNone && len(b.Title) <= len(line) {
		line = cmp.Or(strings.TrimSpace(b.Title), line)
	}
	if name == "" {
		name = cleanLabel(cmp.Or(appLabel, phoneName), otpSourceMax)
	}
	now := time.Now() // the island's clock (island_cards.go)
	c := platform.IslandCard{ID: id, Kind: "delivery", Icon: "package", Title: name + " · " + info.label,
		Text: line, Progress: progress, Until: now.Add(deliveryStaleTTL), Steps: deliverySteps, Step: int(stage - stagePlaced)}
	switch s.cfg.Get().Island.DeliveryLook() {
	case config.DeliverySteps:
		c.Style = platform.CardStyleSteps
	case config.DeliveryWide:
		c.Style = platform.CardStyleWide
	default:
		c.Steps = nil
	}
	switch {
	case stage == stageDelivered:
		c.Accent, c.Icon, c.Until = "live", "check", now.Add(deliveryDoneTTL)
		c.Note = "at " + now.Format("3:04 PM")
	default:
		if eta > 0 {
			c.Ends = now.Add(time.Duration(eta) * time.Minute)
			c.Note = "ETA " + c.Ends.Format("3:04 PM")
		}
	}
	s.ShowCard(c, func(button string) {
		if button != "" {
			return
		}
		st.mu.Lock() // × (or swiped away): hidden until a later stage
		if o := st.orders[id]; o != nil {
			o.dismissed = o.stage
		}
		st.mu.Unlock()
	})
	return true
}

// deliveryGone: a phone's notification went away. The tracking notification of an order not yet delivered takes
// its card with it (the order was cancelled, or the user cleared it on the phone); a plain one (swiped away) doesn't.
func (s *Server) deliveryGone(phone, key string) {
	st := s.deliveries()
	st.mu.Lock()
	var gone string
	for id, o := range st.orders {
		if o.key == key && o.live && strings.HasPrefix(id, deliveryCardPrefix+phone+":") && o.stage < stageDelivered {
			gone = id
			delete(st.orders, id)
			break
		}
	}
	st.mu.Unlock()
	if gone != "" {
		s.HideCard(gone)
	}
}
