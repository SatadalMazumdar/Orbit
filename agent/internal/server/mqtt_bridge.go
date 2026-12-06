// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/mqtt"
	"orbit/internal/platform"
)

// Home Assistant (MQTT) bridge (PROTOCOL 30). While config "mqtt" is enabled this PC keeps one connection to the
// user's broker, publishes Home Assistant MQTT discovery for the devices it knows (online, battery, charging, now
// playing) and buttons for a few of its own actions, and runs the commands Home Assistant sends through the same
// route and permission check as POST /api/devices/{id}/action, as a caller of its own that may do only that.

const (
	haPrefix      = "homeassistant"
	haMaxDevices  = 64
	haCmdPerMin   = 30 // commands per minute, all together
	haTopicPerMin = 10 // the same command per minute
	haPublishWait = 10 * time.Second
	haActionWait  = 15 * time.Second
	haMaxState    = 255 // Home Assistant keeps states up to 255 characters
	haPress       = "PRESS"
	haMaxPeers    = 64 // other Orbit PCs remembered from the broker
)

// haSafe are this PC's actions Home Assistant gets a button for; haPower only with "Allow power actions".
var (
	haSafe  = []string{model.ActLock, model.ActSleep, model.ActPlayPause, model.ActNext}
	haPower = []string{model.ActShutdown, model.ActRestart}
	haNames = map[string][2]string{ // action → name, icon
		model.ActLock: {"Lock", "mdi:lock"}, model.ActSleep: {"Sleep", "mdi:power-sleep"},
		model.ActPlayPause: {"Play/pause", "mdi:play-pause"}, model.ActNext: {"Next track", "mdi:skip-next"},
		model.ActShutdown: {"Shut down", "mdi:power"}, model.ActRestart: {"Restart", "mdi:restart"},
		model.ActRing: {"Ring", "mdi:phone-ring"},
	}
)

const haFocus = "focus" // the focus switch's command (not an action)

// haEvery is how often the device list is turned into state topics (a variable for tests).
var haEvery = 5 * time.Second

// haSettle is how long after connecting other devices' entities wait, so the retained availability and device lists
// of the other Orbit PCs on the broker are in before this PC decides which devices it owns (a variable for tests).
var haSettle = 3 * time.Second

// haPeer is Home Assistant as a caller: power (lock, sleep and — only when allowed — shut down, restart), media and
// ring; everything else, relay to other PCs included, is denied, and nothing ever asks.
func haPeer() *auth.Peer {
	return &auth.Peer{DeviceID: "homeassistant", Name: "Home Assistant", Kind: "homeassistant",
		Perms: map[string]auth.Decision{auth.PermPower: auth.Allow, auth.PermMedia: auth.Allow, auth.PermRing: auth.Allow}}
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/mqtt", s.localOnly(s.getMQTT))
		s.mux.Handle("PUT /api/mqtt", s.localOnly(s.putMQTT))
		s.mux.Handle("GET /api/mqtt/status", s.localOnly(s.getMQTTStatus))
		s.mux.Handle("POST /api/mqtt/test", s.localOnly(s.testMQTT))
	})
}

// ---- state ------------------------------------------------------------------------------------------------

type mqttStatus struct {
	Enabled   bool       `json:"enabled"`
	Connected bool       `json:"connected"`
	Broker    string     `json:"broker,omitempty"` // host:port
	Error     string     `json:"error,omitempty"`
	Entities  int        `json:"entities"`
	Since     *time.Time `json:"since,omitempty"` // connected since
}

// haCmd is what a command topic runs: an action on a device, or the focus switch.
type haCmd struct {
	device string
	action string
}

type mqttBridge struct {
	s       *Server
	changed chan struct{} // config "mqtt" changed
	kick    chan struct{} // publish now (a command ran)
	lim     auth.Limiter

	mu     sync.Mutex
	st     mqttStatus
	cmds   map[string]haCmd // command topic → what it runs: the only commands accepted
	sticky map[string]bool  // "<tid>/<object>" once published: kept while the device is known
	peers  map[string]*haPC // other Orbit PCs on the broker, by <self> (PROTOCOL 30.5); reset on every connect
}

// haPC is another Orbit PC on the same broker: its availability and the other devices it would publish.
type haPC struct {
	online  bool
	devices map[string]bool // <tid>s from its orbit/<pc>/bridge/devices
}

var mqttOf sync.Map // *Server → *mqttBridge

func (s *Server) mqttBridge() *mqttBridge {
	if v, ok := mqttOf.Load(s); ok {
		return v.(*mqttBridge)
	}
	b := &mqttBridge{s: s, changed: make(chan struct{}, 1), kick: make(chan struct{}, 1), cmds: map[string]haCmd{},
		sticky: map[string]bool{}, peers: map[string]*haPC{}}
	b.lim.Window = time.Minute
	v, _ := mqttOf.LoadOrStore(s, b)
	return v.(*mqttBridge)
}

func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// startMQTT runs the bridge until ctx ends, following config changes (Server.Start, not in demo).
func (s *Server) startMQTT(ctx context.Context) {
	b := s.mqttBridge()
	s.cfg.Watch(func(old, new config.Config) {
		if old.MQTT != new.MQTT {
			poke(b.changed)
		}
	})
	go b.manage(ctx)
}

func (b *mqttBridge) status() mqttStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.st
}

func (b *mqttBridge) setStatus(f func(st *mqttStatus)) {
	b.mu.Lock()
	f(&b.st)
	b.mu.Unlock()
}

// connKey is what needs a new connection when it changes (power actions don't).
func connKey(m config.MQTT) string {
	if !m.Enabled {
		return ""
	}
	return strings.Join([]string{m.URL, m.Username, m.Password, m.CA}, "\x00")
}

// manage starts, restarts and stops the connection as config "mqtt" changes.
func (b *mqttBridge) manage(ctx context.Context) {
	cur, stop := "", func() {}
	for {
		m := b.s.cfg.Get().MQTT
		if k := connKey(m); k != cur {
			stop()
			cur, stop = k, func() {}
			if k != "" {
				stop = b.start(ctx, m)
			} else {
				b.setStatus(func(st *mqttStatus) { *st = mqttStatus{} })
			}
		} else {
			poke(b.kick) // power actions on/off: republish
		}
		select {
		case <-ctx.Done():
			stop()
			return
		case <-b.changed:
		}
	}
}

// password decrypts the stored password ("" = none).
func mqttPassword(stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(stored)
	if err == nil {
		var plain []byte
		if plain, err = platform.UnprotectSecret(raw); err == nil {
			return string(plain), nil
		}
	}
	return "", errors.New("the saved MQTT password can't be read here (another user account?): enter it again")
}

func protectMQTTPassword(pass string) (string, error) {
	if pass == "" {
		return "", nil
	}
	enc, err := platform.ProtectSecret([]byte(pass))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(enc), nil
}

// mqttClientID: "orbit-" and this PC's id, letters and digits only (what every broker takes).
func mqttClientID(id, suffix string) string {
	clean := strings.Map(func(r rune) rune {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return -1
	}, id)
	return "orbit" + clean + suffix
}

// haTID is a device id as it appears in topics and Home Assistant ids: [A-Za-z0-9_-], else cleaned with a hash
// so two ids can't meet.
func haTID(id string) string {
	ok := id != "" && len(id) <= 64
	for _, r := range id {
		if !(r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) || r == '_' || r == '-') {
			ok = false
			break
		}
	}
	if ok {
		return id
	}
	h := sha256.Sum256([]byte(id))
	clean := strings.Map(func(r rune) rune {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, id)
	if len(clean) > 40 {
		clean = clean[:40]
	}
	return clean + "_" + hex.EncodeToString(h[:4])
}

func availTopic(self string) string    { return "orbit/" + self + "/availability" }
func entitiesTopic(self string) string { return "orbit/" + self + "/bridge/entities" }
func devicesTopic(self string) string  { return "orbit/" + self + "/bridge/devices" }

// peerTopic splits orbit/<pc>/<suffix> of another Orbit PC ("" = not such a topic, or this PC's own).
func peerTopic(t, self, suffix string) string {
	rest, ok := strings.CutPrefix(t, "orbit/")
	if !ok {
		return ""
	}
	pc, ok := strings.CutSuffix(rest, "/"+suffix)
	if !ok || pc == self || pc == "" || haTID(pc) != pc {
		return ""
	}
	return pc
}

// peerMessage records another Orbit PC's availability or device list (retained or live); false = not one of those.
func (b *mqttBridge) peerMessage(msg mqtt.Message, self string) bool {
	avail, devs := peerTopic(msg.Topic, self, "availability"), peerTopic(msg.Topic, self, "bridge/devices")
	pc := avail + devs
	if pc == "" {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.peers[pc]
	if p == nil {
		if len(msg.Payload) == 0 || len(b.peers) >= haMaxPeers {
			return true
		}
		p = &haPC{}
		b.peers[pc] = p
	}
	if avail != "" {
		p.online = string(msg.Payload) == "online"
	} else {
		var list []string
		p.devices = map[string]bool{}
		if json.Unmarshal(msg.Payload, &list) == nil {
			for _, tid := range list {
				if len(p.devices) < 2*haMaxDevices && tid != "" && haTID(tid) == tid {
					p.devices[tid] = true
				}
			}
		}
	}
	if !p.online && len(p.devices) == 0 {
		delete(b.peers, pc)
	}
	poke(b.kick)
	return true
}

// haOwners decides which other devices this PC publishes and takes commands for (PROTOCOL 30.5). Of the Orbit
// PCs online on the broker, a PC speaks for itself; any other device is owned by the PC with the smallest <self>
// among those that list it — so a phone several PCs know rings once, and another PC takes over when the owner
// goes offline (its will). elsewhere: devices another online Orbit PC knows, whose topics this PC never clears.
func haOwners(self string, peers map[string]*haPC) (owned, elsewhere func(tid string) bool) {
	owned = func(tid string) bool {
		if p := peers[tid]; p != nil && p.online {
			return false
		}
		for pc, p := range peers {
			if p.online && pc < self && p.devices[tid] {
				return false
			}
		}
		return true
	}
	elsewhere = func(tid string) bool {
		if p := peers[tid]; p != nil && p.online {
			return true
		}
		for _, p := range peers {
			if p.online && p.devices[tid] {
				return true
			}
		}
		return false
	}
	return owned, elsewhere
}

// entityTID is the <tid> of an entity key or a discovery topic's device.
func entityTID(key string) string { tid, _, _ := strings.Cut(key, "/"); return tid }

// mqttOptions turns the settings into client options (no callbacks).
func (s *Server) mqttOptions(m config.MQTT, pass, suffix string) mqtt.Options {
	self := haTID(s.cfg.ID())
	return mqtt.Options{URL: m.URL, ClientID: mqttClientID(s.cfg.ID(), suffix), Username: m.Username, Password: pass,
		CAPEM: []byte(m.CA), Will: &mqtt.Message{Topic: availTopic(self), Payload: []byte("offline"), QoS: 1, Retain: true}}
}

// start connects with m and returns the func that publishes "offline", disconnects and waits for it.
func (b *mqttBridge) start(ctx context.Context, m config.MQTT) (stop func()) {
	ep, _ := mqtt.ParseURL(m.URL)
	fail := func(err error) func() {
		b.setStatus(func(st *mqttStatus) { *st = mqttStatus{Enabled: true, Broker: ep.Addr, Error: err.Error()} })
		logf("mqtt: %v", err)
		return func() {}
	}
	pass, err := mqttPassword(m.Password)
	if err != nil {
		return fail(err)
	}
	self := haTID(b.s.cfg.ID())
	resync := make(chan struct{}, 1)
	rebirth := make(chan struct{}, 1)
	prior := make(chan []string, 1)
	o := b.s.mqttOptions(m, pass, "")
	o.OnConnect = func(c *mqtt.Conn) {
		sctx, cancel := context.WithTimeout(ctx, haPublishWait)
		defer cancel()
		b.mu.Lock()
		b.peers = map[string]*haPC{} // the retained ones come again with the subscription
		b.mu.Unlock()
		subs := []mqtt.Sub{{Filter: "orbit/+/cmd/+"}, {Filter: entitiesTopic(self)}, {Filter: "orbit/+/availability"},
			{Filter: "orbit/+/bridge/devices"}}
		if _, err := c.Subscribe(sctx, subs...); err != nil {
			logf("mqtt: subscribe: %v", err)
		}
		c.Publish(sctx, mqtt.Message{Topic: availTopic(self), Payload: []byte("online"), QoS: 1, Retain: true})
		poke(resync)
	}
	o.OnMessage = func(msg mqtt.Message) {
		if msg.Topic == availTopic(self) {
			// the broker published an older connection's will after this one said "online": say it again
			if string(msg.Payload) != "online" {
				poke(rebirth)
			}
			return
		}
		if msg.Topic == entitiesTopic(self) {
			var list []string
			if msg.Retain && json.Unmarshal(msg.Payload, &list) == nil {
				select {
				case prior <- list:
				default:
				}
			}
			return
		}
		if b.peerMessage(msg, self) {
			return
		}
		b.command(msg)
	}
	o.OnState = func(up bool, err error) {
		now := b.s.now()
		b.setStatus(func(st *mqttStatus) {
			st.Enabled, st.Broker, st.Connected = true, ep.Addr, up
			switch {
			case up:
				st.Error, st.Since = "", &now
				logf("mqtt: connected to %s", ep.Addr)
			case err != nil:
				if st.Since != nil || st.Error != mqttErrText(err) {
					logf("mqtt: %s: %s", ep.Addr, mqttErrText(err))
				}
				st.Error, st.Since = mqttErrText(err), nil
			default:
				st.Since = nil
			}
		})
	}
	cl, err := mqtt.NewClient(o)
	if err != nil {
		return fail(err)
	}
	b.setStatus(func(st *mqttStatus) { *st = mqttStatus{Enabled: true, Broker: ep.Addr} })
	runCtx, cancel := context.WithCancel(ctx)
	clientCtx, stopClient := context.WithCancel(context.Background())
	runDone, loopDone := make(chan struct{}), make(chan struct{})
	go func() { cl.Run(clientCtx); close(runDone) }()
	go func() {
		defer close(loopDone)
		b.loop(runCtx, cl, self, resync, rebirth, prior)
		pctx, c := context.WithTimeout(context.Background(), 2*time.Second)
		cl.Publish(pctx, mqtt.Message{Topic: availTopic(self), Payload: []byte("offline"), QoS: 1, Retain: true})
		c()
		stopClient()
		<-runDone
	}()
	return func() {
		cancel()
		<-loopDone
	}
}

// published is what the current connection has published (cleared on every connect).
type published struct {
	conf  map[string]string // discovery topic → payload
	state map[string]string // state topic → payload
	list  string            // the entities list last published
	devs  string            // the device list (orbit/<self>/bridge/devices) last published
	prior []string          // discovery topics an earlier run published (its retained list)
	at    time.Time         // connected (resync)
}

func (b *mqttBridge) loop(ctx context.Context, cl *mqtt.Client, self string, resync, rebirth <-chan struct{}, prior <-chan []string) {
	t := time.NewTicker(haEvery)
	defer t.Stop()
	var pub *published
	var early []string // the retained list can arrive before resync
	for {
		select {
		case <-ctx.Done():
			return
		case <-resync:
			pub = &published{conf: map[string]string{}, state: map[string]string{}, prior: early, at: time.Now()}
			early = nil
		case l := <-prior:
			if pub != nil {
				pub.prior = l
			} else {
				early = l
			}
		case <-rebirth:
			pctx, c := context.WithTimeout(ctx, haPublishWait)
			cl.Publish(pctx, mqtt.Message{Topic: availTopic(self), Payload: []byte("online"), QoS: 1, Retain: true})
			c()
		case <-t.C:
		case <-b.kick:
		}
		if pub != nil && cl.Conn() != nil {
			b.sync(ctx, cl, self, pub)
		}
	}
}

// sync publishes what changed: discovery first, removals, the entities list, then states.
func (b *mqttBridge) sync(ctx context.Context, cl *mqtt.Client, self string, pub *published) {
	ctx, cancel := context.WithTimeout(ctx, haPublishWait)
	defer cancel()
	cfg := b.s.cfg.Get()
	var devs []model.Device
	if b.s.reg != nil {
		devs = b.s.reg.Snapshot(false)
	}
	focus, _ := b.s.focusOn()
	for _, t := range pub.prior { // an earlier run's entities stay sticky while their device is known
		if comp, tid, obj, ok := parseDiscovery(t); ok && comp != "" {
			b.mu.Lock()
			b.sticky[tid+"/"+obj] = true
			b.mu.Unlock()
		}
	}
	b.mu.Lock()
	ents, states := haBuild(haInput{self: cfg.ID, name: cfg.Name, version: b.s.opt.Version, power: cfg.MQTT.PowerActions,
		devs: devs, focus: focus, sticky: b.sticky})
	known := map[string]bool{} // a device's entities stay sticky only while it is known (else the map only grows)
	for _, e := range ents {
		known[entityTID(e.key)] = true
	}
	maps.DeleteFunc(b.sticky, func(k string, _ bool) bool { return !known[entityTID(k)] })
	// other devices: only those this PC owns, and none until the other PCs' retained lists are in (PROTOCOL 30.5)
	owned, elsewhere := haOwners(self, b.peers)
	settled := time.Since(pub.at) >= haSettle
	claims, handed := []string{}, map[string]bool{}
	kept := ents[:0]
	for _, e := range ents {
		tid := entityTID(e.key)
		if tid != self && !slices.Contains(claims, tid) {
			claims = append(claims, tid)
			if !settled || !owned(tid) {
				handed[tid] = true
			}
		}
		if !handed[tid] {
			kept = append(kept, e)
		}
	}
	ents = kept
	keepOff := func(tid string) bool { return tid != self && (!settled || handed[tid] || elsewhere(tid)) } // not ours to clear
	for tid := range handed {
		delete(states, "orbit/"+tid+"/state")
		delete(pub.state, "orbit/"+tid+"/state")
	}
	cmds := map[string]haCmd{}
	for _, e := range ents {
		if e.cmd != "" {
			cmds[e.cmd] = haCmd{device: e.device, action: e.action}
		}
		b.sticky[e.key] = true
	}
	b.cmds = cmds
	b.st.Entities = len(ents)
	b.mu.Unlock()

	put := func(topic, payload string) bool {
		err := cl.Publish(ctx, mqtt.Message{Topic: topic, Payload: []byte(payload), QoS: 1, Retain: true})
		if err != nil {
			logf("mqtt: publish: %v", err)
		}
		return err == nil
	}
	want := map[string]bool{}
	list := make([]string, 0, len(ents))
	for _, e := range ents {
		want[e.topic] = true
		list = append(list, e.topic)
		if pub.conf[e.topic] != e.payload {
			if !put(e.topic, e.payload) {
				return
			}
			pub.conf[e.topic] = e.payload
		}
	}
	for t := range pub.conf {
		if !want[t] {
			if _, tid, _, _ := parseDiscovery(t); !keepOff(tid) && !put(t, "") {
				return
			}
			delete(pub.conf, t)
		}
	}
	keep := pub.prior[:0]
	for _, t := range pub.prior {
		if _, tid, _, ok := parseDiscovery(t); ok && !want[t] {
			if keepOff(tid) {
				if !settled || handed[tid] { // may be ours to clear later
					keep = append(keep, t)
				}
				continue
			}
			if !put(t, "") {
				return
			}
			continue
		}
		keep = append(keep, t)
	}
	pub.prior = keep
	slices.Sort(list)
	lj, _ := json.Marshal(list)
	if string(lj) != pub.list {
		if !put(entitiesTopic(self), string(lj)) {
			return
		}
		pub.list = string(lj)
	}
	slices.Sort(claims)
	if dj, _ := json.Marshal(claims); string(dj) != pub.devs { // after the removals: whoever takes over publishes anew
		if !put(devicesTopic(self), string(dj)) {
			return
		}
		pub.devs = string(dj)
	}
	for t, p := range states {
		if pub.state[t] != p {
			if !put(t, p) {
				return
			}
			pub.state[t] = p
		}
	}
}

// parseDiscovery splits homeassistant/<component>/orbit_<tid>/<object>/config; only Orbit's own topics pass.
func parseDiscovery(t string) (comp, tid, obj string, ok bool) {
	p := strings.Split(t, "/")
	if len(p) != 5 || p[0] != haPrefix || p[4] != "config" || !strings.HasPrefix(p[2], "orbit_") || !mqtt.ValidTopic(t) {
		return "", "", "", false
	}
	switch p[1] {
	case "binary_sensor", "sensor", "button", "switch":
	default:
		return "", "", "", false
	}
	tid = strings.TrimPrefix(p[2], "orbit_")
	if tid == "" || haTID(tid) != tid || p[3] == "" || haTID(p[3]) != p[3] {
		return "", "", "", false
	}
	return p[1], tid, p[3], true
}

// ---- entities ---------------------------------------------------------------------------------------------

type haInput struct {
	self, name, version string
	power               bool // shut down / restart buttons
	devs                []model.Device
	focus               bool
	sticky              map[string]bool
}

type haEntity struct {
	key     string // "<tid>/<object>"
	topic   string // discovery config topic
	payload string
	cmd     string // command topic, "" = none
	device  string // the device id a command runs on
	action  string
}

type haState struct {
	Online   bool   `json:"online"`
	Battery  *int   `json:"battery"`
	Charging *bool  `json:"charging"`
	Title    string `json:"media_title"`
	Artist   string `json:"media_artist"`
	App      string `json:"media_app"`
	Media    string `json:"media_state"`
	Focus    *bool  `json:"focus,omitempty"`
}

// haBuild is the entity list and the state payloads for devs (pure: tested on its own).
func haBuild(in haInput) (ents []haEntity, states map[string]string) {
	selfTID := haTID(in.self)
	states = map[string]string{}
	avail := []map[string]string{{"topic": availTopic(selfTID)}}
	origin := map[string]string{"name": "Orbit", "sw_version": in.version}
	n := 0
	for _, d := range in.devs {
		if d.ID == "" || n >= haMaxDevices {
			continue
		}
		n++
		self := d.Source == "self" || d.ID == in.self
		tid := haTID(d.ID)
		name := d.Name
		if self && in.name != "" {
			name = in.name
		}
		device := map[string]any{"identifiers": []string{"orbit_" + tid}, "name": cutBytes(name, 100), "manufacturer": "Orbit",
			"model": kindModel(d.Kind)}
		if self {
			device["sw_version"] = in.version
		} else {
			device["via_device"] = "orbit_" + selfTID
		}
		stateTopic := "orbit/" + tid + "/state"
		add := func(comp, obj string, extra map[string]any, cmd *haCmd) {
			p := map[string]any{"unique_id": "orbit_" + tid + "_" + obj, "availability": avail, "device": device, "origin": origin}
			mergeMap(p, extra)
			e := haEntity{key: tid + "/" + obj, topic: haPrefix + "/" + comp + "/orbit_" + tid + "/" + obj + "/config"}
			if cmd != nil {
				e.cmd, e.device, e.action = "orbit/"+tid+"/cmd/"+cmd.action, cmd.device, cmd.action
				p["command_topic"] = e.cmd
			}
			b, _ := json.Marshal(p)
			e.payload = string(b)
			ents = append(ents, e)
		}
		st := haState{Online: d.Online || self}
		add("binary_sensor", "online", map[string]any{"name": "Online", "device_class": "connectivity", "state_topic": stateTopic,
			"value_template": "{{ 'ON' if value_json.online else 'OFF' }}", "entity_category": "diagnostic"}, nil)
		if d.Battery != nil || in.sticky[tid+"/battery"] {
			if d.Battery != nil {
				lvl, ch := d.Battery.Level, d.Battery.Charging
				st.Battery, st.Charging = &lvl, &ch
			}
			add("sensor", "battery", map[string]any{"name": "Battery", "device_class": "battery", "unit_of_measurement": "%",
				"state_class": "measurement", "state_topic": stateTopic, "value_template": "{{ value_json.battery }}"}, nil)
			add("binary_sensor", "charging", map[string]any{"name": "Charging", "device_class": "battery_charging",
				"state_topic":    stateTopic,
				"value_template": "{% if value_json.charging is none %}None{% elif value_json.charging %}ON{% else %}OFF{% endif %}"}, nil)
		}
		if d.Media != nil || slices.Contains(d.Caps, model.CapMedia) || in.sticky[tid+"/now_playing"] {
			if m := d.Media; m != nil && m.State != "stopped" && m.Title != "" {
				st.Title, st.Artist, st.App, st.Media = cutBytes(m.Title, haMaxState), cutBytes(m.Artist, haMaxState), cutBytes(m.App, 100), m.State
			}
			add("sensor", "now_playing", map[string]any{"name": "Now playing", "icon": "mdi:music", "state_topic": stateTopic,
				"value_template": "{{ value_json.media_title }}", "json_attributes_topic": stateTopic,
				"json_attributes_template": "{{ {'artist': value_json.media_artist, 'app': value_json.media_app, 'state': value_json.media_state} | tojson }}"}, nil)
		}
		button := func(action string) {
			nm := haNames[action]
			extra := map[string]any{"name": nm[0], "icon": nm[1], "payload_press": haPress}
			if action == model.ActRestart {
				extra["device_class"] = "restart"
			}
			add("button", action, extra, &haCmd{device: d.ID, action: action})
		}
		switch {
		case self:
			acts := slices.Clone(haSafe)
			if in.power {
				acts = append(acts, haPower...)
			}
			for _, a := range acts {
				if slices.Contains(d.Actions, a) {
					button(a)
				}
			}
			f := in.focus
			st.Focus = &f
			add("switch", haFocus, map[string]any{"name": "Focus", "icon": "mdi:target", "state_topic": stateTopic,
				"value_template": "{{ 'ON' if value_json.focus else 'OFF' }}", "payload_on": "ON", "payload_off": "OFF"},
				&haCmd{device: d.ID, action: haFocus})
		case d.Source == "report" && slices.Contains(d.Actions, model.ActRing): // a phone: ring it
			button(model.ActRing)
		}
		b, _ := json.Marshal(st)
		states[stateTopic] = string(b)
	}
	return ents, states
}

func mergeMap(dst, src map[string]any) {
	for k, v := range src {
		dst[k] = v
	}
}

func kindModel(kind string) string {
	switch kind {
	case "pc":
		return "PC"
	case "":
		return "Device"
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}

// cut shortens s to at most n bytes on a rune boundary.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// ---- commands ---------------------------------------------------------------------------------------------

// command runs one message from orbit/<tid>/cmd/<action>: only topics of entities this PC published, only the
// payload that entity sends, never a retained (stale) one, and at most haCmdPerMin a minute.
func (b *mqttBridge) command(m mqtt.Message) {
	b.mu.Lock()
	c, ok := b.cmds[m.Topic]
	b.mu.Unlock()
	if !ok || m.Retain {
		return
	}
	if slices.Contains(haPower, c.action) && !b.s.cfg.Get().MQTT.PowerActions { // turned off since the last sync
		return
	}
	p := strings.TrimSpace(string(m.Payload))
	switch {
	case c.action == haFocus && p != "ON" && p != "OFF", c.action != haFocus && p != haPress:
		return
	}
	now := b.s.now()
	if !b.lim.Allow(m.Topic, haTopicPerMin, now) || !b.lim.Allow("all", haCmdPerMin, now) {
		logf("mqtt: %s from Home Assistant dropped (too many commands)", c.action)
		return
	}
	defer poke(b.kick)
	if c.action == haFocus {
		if on, _ := b.s.focusOn(); p == "ON" && !on {
			b.s.startFocus(pomoMinutes, true)
		} else if p == "OFF" && on {
			b.s.endFocus()
		}
		logf("mqtt: focus %s from Home Assistant", strings.ToLower(p))
		return
	}
	if msg, err := b.s.haAction(c.device, c.action); err != nil {
		logf("mqtt: %s from Home Assistant: %v", c.action, err)
	} else {
		logf("mqtt: %s from Home Assistant: %s", c.action, msg)
	}
}

// haAction runs an action as Home Assistant through POST /api/devices/{id}/action's handler: the same routing,
// validation and permission check (haPeer) as any other caller.
func (s *Server) haAction(id, action string) (string, error) {
	if s.paused() { // PROTOCOL 48: no control while Orbit is paused
		return "", errors.New("Orbit is paused")
	}
	body, _ := json.Marshal(model.ActionRequest{Action: action})
	ctx, cancel := context.WithTimeout(auth.WithPeer(context.Background(), haPeer()), haActionWait)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/devices/"+url.PathEscape(id)+"/action", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = "mqtt"
	r.SetPathValue("id", id)
	w := &bufferWriter{h: http.Header{}}
	s.deviceAction(w, r)
	var res struct{ Message, Error string }
	_ = json.Unmarshal(w.body.Bytes(), &res)
	if w.code >= 400 {
		return "", errors.New(nonEmpty(res.Error, http.StatusText(w.code)))
	}
	return res.Message, nil
}

// mqttErrText is a connection error for people.
func mqttErrText(err error) string {
	var ce mqtt.ConnackError
	var ue x509.UnknownAuthorityError
	var he x509.HostnameError
	var ce2 *x509.CertificateInvalidError
	var ne net.Error
	switch {
	case errors.As(err, &ce):
		return "The broker refused the connection: " + ce.Error()
	case errors.As(err, &ue):
		return "The broker's certificate isn't trusted: add its CA certificate"
	case errors.As(err, &he):
		return "The broker's certificate is for another name: " + he.Error()
	case errors.As(err, &ce2):
		return "The broker's certificate isn't valid: " + ce2.Error()
	case errors.Is(err, mqtt.ErrMalformed), errors.Is(err, mqtt.ErrTooLarge):
		return "The broker sent something that isn't MQTT 3.1.1"
	case errors.As(err, &ne) && ne.Timeout():
		return "No answer from the broker"
	}
	return err.Error()
}

// ---- API (local) ------------------------------------------------------------------------------------------

type mqttView struct {
	Enabled      bool   `json:"enabled"`
	URL          string `json:"url"`
	Username     string `json:"username"`
	Set          bool   `json:"set"` // a password is saved (it is never shown)
	CA           string `json:"ca"`
	PowerActions bool   `json:"powerActions"`
}

func viewMQTT(m config.MQTT) mqttView {
	return mqttView{Enabled: m.Enabled, URL: m.URL, Username: m.Username, Set: m.Password != "", CA: m.CA,
		PowerActions: m.PowerActions}
}

// mqttPut is PUT /api/mqtt and POST /api/mqtt/test: absent members stay; password "" clears it.
type mqttPut struct {
	Enabled      *bool   `json:"enabled"`
	URL          *string `json:"url"`
	Username     *string `json:"username"`
	Password     *string `json:"password"`
	CA           *string `json:"ca"`
	PowerActions *bool   `json:"powerActions"`
}

// merge applies in to m (password still in plain text when given) and checks the result.
func (in mqttPut) merge(m config.MQTT) (out config.MQTT, plain *string, msg string) {
	oldURL, oldCA := m.URL, m.CA
	if in.Enabled != nil {
		m.Enabled = *in.Enabled
	}
	if in.URL != nil {
		m.URL = strings.TrimSpace(*in.URL)
	}
	if in.Username != nil {
		m.Username = strings.TrimSpace(*in.Username)
	}
	if in.CA != nil {
		m.CA = strings.TrimSpace(*in.CA)
	}
	if in.PowerActions != nil {
		m.PowerActions = *in.PowerActions
	}
	hasPass := m.Password != ""
	if in.Password != nil {
		plain, hasPass = in.Password, *in.Password != ""
	}
	switch {
	case len(m.URL) > config.MaxMQTTURL:
		return m, nil, "the broker address is too long"
	case len(m.Username) > config.MaxMQTTUser || !utf8.ValidString(m.Username) || strings.ContainsFunc(m.Username, unicode.IsControl):
		return m, nil, "the user name is too long or has control characters"
	case plain != nil && (len(*plain) > config.MaxMQTTPassword || !utf8.ValidString(*plain)):
		return m, nil, "the password is too long"
	case hasPass && m.Username == "":
		return m, nil, "a password needs a user name"
	case len(m.CA) > config.MaxMQTTCA:
		return m, nil, "the CA certificate is too large"
	case m.Enabled && m.URL == "":
		return m, nil, "enter the broker address first"
	}
	var ep mqtt.Endpoint
	if m.URL != "" {
		var err error
		if ep, err = mqtt.ParseURL(m.URL); err != nil {
			return m, nil, err.Error()
		}
	}
	if m.Password != "" && in.Password == nil && m.URL != "" && (brokerKey(m.URL) != brokerKey(oldURL) || ep.TLS && m.CA != oldCA) {
		// the saved password was given for the old broker: a changed scheme, host or port (a typo, or a page that got
		// hold of the dashboard) must not carry it elsewhere unasked, nor a new CA let another server prove it is that broker
		return m, nil, "the broker address changed: enter the password again"
	}
	if m.CA != "" {
		if _, err := mqtt.CertPool([]byte(m.CA)); err != nil {
			return m, nil, err.Error()
		}
		if m.URL != "" && !ep.TLS {
			return m, nil, "a CA certificate is only used with an mqtts:// broker"
		}
	}
	return m, plain, ""
}

// brokerHost is the host a broker URL dials (lower case; "" when it doesn't parse).
func brokerHost(raw string) string {
	ep, err := mqtt.ParseURL(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(ep.Host, "."))
}

// brokerKey is where a broker URL connects: scheme, host (lower case) and port ("" when it doesn't parse).
func brokerKey(raw string) string {
	ep, err := mqtt.ParseURL(raw)
	if err != nil {
		return ""
	}
	_, port, _ := net.SplitHostPort(ep.Addr)
	return strconv.FormatBool(ep.TLS) + "|" + brokerHost(raw) + "|" + port
}

// localMQTT: the dashboard session on this PC only (like the other local-only settings).
func localMQTT(w http.ResponseWriter, r *http.Request) bool {
	if p := peerOf(r); p == nil || !p.Local {
		writeErr(w, http.StatusForbidden, "only available on this PC")
		return false
	}
	return true
}

func (s *Server) getMQTT(w http.ResponseWriter, r *http.Request) {
	if localMQTT(w, r) {
		writeJSON(w, http.StatusOK, viewMQTT(s.cfg.Get().MQTT))
	}
}

func (s *Server) putMQTT(w http.ResponseWriter, r *http.Request) {
	var in mqttPut
	if !localMQTT(w, r) || !decode(w, r, &in) {
		return
	}
	var enc *string
	if in.Password != nil {
		e, err := protectMQTTPassword(*in.Password)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "couldn't store the password: "+err.Error())
			return
		}
		enc = &e
	}
	var msg string
	c, err := s.cfg.Update(func(c *config.Config) error {
		m, _, bad := in.merge(c.MQTT)
		if bad != "" {
			msg = bad
			return errors.New(bad)
		}
		if enc != nil {
			m.Password = *enc
		}
		c.MQTT = m
		return nil
	})
	switch {
	case msg != "":
		writeErr(w, http.StatusBadRequest, msg)
	case err != nil:
		writeErr(w, http.StatusInternalServerError, err.Error())
	default:
		writeJSON(w, http.StatusOK, viewMQTT(c.MQTT))
	}
}

func (s *Server) getMQTTStatus(w http.ResponseWriter, r *http.Request) {
	if localMQTT(w, r) {
		st := s.mqttBridge().status()
		st.Enabled = s.cfg.Get().MQTT.Enabled
		writeJSON(w, http.StatusOK, st)
	}
}

// testMQTT: POST /api/mqtt/test {mqttPut} → {"ok":true} or {"ok":false,"error"}: connects once with the saved
// settings and any given in the body (nothing is saved), then disconnects.
func (s *Server) testMQTT(w http.ResponseWriter, r *http.Request) {
	var in mqttPut
	if !localMQTT(w, r) || !decode(w, r, &in) {
		return
	}
	stored := s.cfg.Get().MQTT
	m, plain, msg := in.merge(stored)
	if msg == "" && m.URL == "" {
		msg = "enter the broker address first"
	}
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	pass := ""
	if plain != nil {
		pass = *plain
	} else {
		var err error
		if pass, err = mqttPassword(stored.Password); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
	}
	o := s.mqttOptions(m, pass, "test")
	o.Will = nil
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	c, err := mqtt.Dial(ctx, o)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": mqttErrText(err)})
		return
	}
	c.Close()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
