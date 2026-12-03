// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"testing"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

func TestDeliveryStage(t *testing.T) {
	for _, c := range []struct {
		text string
		want deliveryStage
	}{
		{"Your order has been placed\nThe restaurant will confirm it soon", stagePlaced},
		{"Order confirmed! Biryani Blues is preparing your food", stagePreparing},
		{"Ramesh has picked up your order", stageOnTheWay},
		{"Your order is out for delivery", stageOnTheWay},
		{"Arriving in 4 mins\nRamesh is near your location", stageArriving},
		{"Your order has been delivered. Enjoy your meal!", stageDelivered},
		{"Your order was cancelled. Refund initiated", stageCancelled},
		// Blinkit
		{"Order packed\nYour items are packed and ready", stagePreparing},
		{"Your order is out for delivery\nRahul will reach you in 6 mins", stageOnTheWay},
		{"Rahul has reached your location", stageArriving},
		{"We've received your order", stagePlaced},
		// Zomato
		{"Order accepted\nThe restaurant is preparing your food", stagePreparing},
		{"Valet assigned\nYour food is being cooked", stagePreparing},
		{"Your food is on the way!", stageOnTheWay},
		{"Order delivered\nHope you enjoy it", stageDelivered},
		// ads and reminders: no stage
		{"Craving pizza? Order now and get 50% off", stageNone},
		{"Groceries delivered in 10 minutes", stageNone},
		{"New arrivals in your favourite store", stageNone},
	} {
		if got := deliveryStageOf(c.text); got != c.want {
			t.Errorf("%q: stage %d, want %d", c.text, got, c.want)
		}
	}
	for text, want := range map[string]int{"Arriving in 12 mins": 12, "Delivery in 10-15 minutes": 15, "in 1 min": 1,
		"Order #4821": 0, "999 minutes": 0, "₹ 250 off": 0} {
		if got := deliveryETA(text); got != want {
			t.Errorf("eta %q: %d, want %d", text, got, want)
		}
	}
}

func TestDeliveryCard(t *testing.T) {
	f := newFeat(t, nil)
	cards := stubCards(t)
	send := func(typ string, b model.NotificationBody) {
		t.Helper()
		body, _ := json.Marshal(b)
		f.srv.handle(model.Msg{ID: config.RandomHex(4), Type: typ, From: "phone1", FromName: "Pixel", To: "self1", Time: f.now, Body: body})
	}
	card := func() platform.IslandCard {
		t.Helper()
		if len(*cards) != 1 {
			t.Fatalf("cards %+v", *cards)
		}
		return (*cards)[0]
	}
	const id = deliveryCardPrefix + "phone1:in.swiggy.android"
	notes := len(f.desk.notes)

	// Only a time and "your order": on its way (a custom-layout tracker's words).
	send(model.MsgNotification, model.NotificationBody{Key: "b1", Pkg: "com.grofers.customerapp", Title: "Blinkit", Text: "Your order · 9 mins"})
	if c := card(); c.Title != "Blinkit · On the way" || c.Ends.IsZero() {
		t.Fatalf("eta only %+v", c)
	}
	f.srv.HideCard(deliveryCardPrefix + "phone1:com.grofers.customerapp")

	// An ad from a tracked app: nothing.
	send(model.MsgNotification, model.NotificationBody{Key: "ad", Pkg: "in.swiggy.android", App: "Swiggy", Title: "Hungry?", Text: "Order now, 60% off"})
	if len(*cards) != 0 {
		t.Fatalf("ad made a card: %+v", *cards)
	}

	// Placed: a wide card (the default) with the steps.
	send(model.MsgNotification, model.NotificationBody{Key: "k1", Pkg: "in.swiggy.android", App: "Swiggy", Title: "Order placed", Text: "Biryani Blues is confirming your order"})
	c := card()
	if c.ID != id || c.Kind != "delivery" || c.Title != "Swiggy · Order placed" || c.Style != platform.CardStyleWide ||
		c.Step != 0 || len(c.Steps) != 5 || c.Progress <= 0 || c.Progress >= 0.2 {
		t.Fatalf("placed %+v", c)
	}

	// The live tracking notification: the stage moves on, a countdown and ETA, and no toast.
	f.desk.mu.Lock()
	notes = len(f.desk.notes)
	f.desk.mu.Unlock()
	send(model.MsgNotification, model.NotificationBody{Key: "live", Pkg: "in.swiggy.android", App: "Swiggy", Live: true,
		Title: "Your order is on the way", Text: "Arriving in 12 mins"})
	c = card()
	if c.Title != "Swiggy · On the way" || c.Step != 2 || c.Ends.IsZero() || time.Until(c.Ends) > 12*time.Minute ||
		c.Note == "" || c.Text != "Arriving in 12 mins" {
		t.Fatalf("on the way %+v", c)
	}
	f.desk.mu.Lock()
	toasts := len(f.desk.notes) - notes
	f.desk.mu.Unlock()
	if toasts != 0 {
		t.Fatalf("live update toasted %d times", toasts)
	}
	// The app's own bar wins; a line without a stage word keeps the stage.
	send(model.MsgNotification, model.NotificationBody{Key: "live", Pkg: "in.swiggy.android", App: "Swiggy", Live: true,
		Title: "Ramesh", Text: "2.1 km away", Progress: 70, ProgressMax: 100})
	if c = card(); c.Step != 2 || c.Progress != 0.7 {
		t.Fatalf("progress %+v", c)
	}

	// × hides it until a later stage.
	f.srv.cardClicked(id, "")
	f.srv.HideCard(id)
	send(model.MsgNotification, model.NotificationBody{Key: "live", Pkg: "in.swiggy.android", Live: true, Title: "Ramesh", Text: "1.4 km away"})
	if len(*cards) != 0 {
		t.Fatalf("dismissed card came back: %+v", *cards)
	}
	send(model.MsgNotification, model.NotificationBody{Key: "live", Pkg: "in.swiggy.android", Live: true, Title: "Arriving now", Text: "Ramesh is at your doorstep"})
	if c = card(); c.Title != "Swiggy · Arriving" || c.Step != 3 {
		t.Fatalf("arriving %+v", c)
	}

	// Delivered: green, full, gone after a few minutes; the tracking notification going away leaves it.
	send(model.MsgNotification, model.NotificationBody{Key: "done", Pkg: "in.swiggy.android", Title: "Order delivered", Text: "Enjoy your meal!"})
	send(model.MsgNotificationRemoved, model.NotificationBody{Key: "live"})
	if c = card(); c.Accent != "live" || c.Progress != 1 || c.Step != 4 || time.Until(c.Until) > deliveryDoneTTL {
		t.Fatalf("delivered %+v", c)
	}

	// The next order starts over; its live notification going away (cancelled) removes it.
	send(model.MsgNotification, model.NotificationBody{Key: "live2", Pkg: "in.swiggy.android", Live: true, Title: "Order confirmed", Text: "Preparing your food"})
	if c = card(); c.Step != 1 {
		t.Fatalf("new order %+v", c)
	}
	send(model.MsgNotificationRemoved, model.NotificationBody{Key: "live2"})
	if len(*cards) != 0 {
		t.Fatalf("removed order kept its card: %+v", *cards)
	}

	// Styles; a cancelled order; the setting off.
	f.cfg.Update(func(c *config.Config) error { c.Island.DeliveryStyle = config.DeliveryBar; return nil })
	send(model.MsgNotification, model.NotificationBody{Key: "z1", Pkg: "com.zeptoconsumerapp", Title: "Order placed", Text: "Packing your items"})
	if c = card(); c.Style != platform.CardStyleBar || c.Steps != nil || c.Title != "Zepto · Preparing" {
		t.Fatalf("bar %+v", c)
	}
	send(model.MsgNotification, model.NotificationBody{Key: "z2", Pkg: "com.zeptoconsumerapp", Title: "Order cancelled", Text: "Refund initiated"})
	if len(*cards) != 0 {
		t.Fatalf("cancelled order kept its card: %+v", *cards)
	}
	off := false
	f.cfg.Update(func(c *config.Config) error { c.Island.Deliveries = &off; return nil })
	send(model.MsgNotification, model.NotificationBody{Key: "b1", Pkg: "com.grofers.customerapp", Title: "Order placed", Text: "Arriving in 9 mins"})
	if len(*cards) != 0 {
		t.Fatalf("setting off: %+v", *cards)
	}
}
