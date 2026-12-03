// SPDX-License-Identifier: GPL-3.0-or-later

// Package mqtttest is an in-process MQTT 3.1.1 broker for tests: CONNECT (optional user name / password check,
// last will), SUBSCRIBE / PUBLISH at QoS 0 and 1 with retained messages, PINGREQ, DISCONNECT. It has its own
// small codec on purpose, so the client's codec isn't only checked against itself.
package mqtttest

import (
	"bufio"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Msg is a message the broker saw or holds.
type Msg struct {
	Topic   string
	Payload []byte
	QoS     byte
	Retain  bool
}

// Connect is what a client sent in CONNECT.
type Connect struct {
	ClientID, User, Pass string
	KeepAlive            uint16
	Clean                bool
	Will                 *Msg
}

// Broker listens on 127.0.0.1.
type Broker struct {
	User, Pass string       // when User != "", CONNECT must carry exactly these (else CONNACK 4)
	NoPong     atomic.Bool  // stop answering PINGREQ (keepalive tests)
	Refuse     atomic.Int32 // CONNACK return code to answer with (0 = accept)

	ln       net.Listener
	mu       sync.Mutex
	clients  map[*client]struct{}
	retained map[string]Msg
	got      []Msg
	connects []Connect
}

type client struct {
	nc   net.Conn
	wmu  sync.Mutex
	subs []string
	will *Msg
}

// Start runs a plain TCP broker until the test ends.
func Start(t testing.TB) *Broker { return start(t, nil) }

// StartTLS runs a TLS broker with cfg (its certificate) until the test ends.
func StartTLS(t testing.TB, cfg *tls.Config) *Broker { return start(t, cfg) }

func start(t testing.TB, cfg *tls.Config) *Broker {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if cfg != nil {
		ln = tls.NewListener(ln, cfg)
	}
	b := &Broker{ln: ln, clients: map[*client]struct{}{}, retained: map[string]Msg{}}
	go b.accept()
	t.Cleanup(b.Close)
	return b
}

// Addr is host:port.
func (b *Broker) Addr() string { return b.ln.Addr().String() }

// URL is mqtt://host:port (mqtts for StartTLS callers: replace the scheme).
func (b *Broker) URL() string { return "mqtt://" + b.Addr() }

// Close stops the broker and drops every client.
func (b *Broker) Close() {
	b.ln.Close()
	b.Kick()
}

// Kick drops every client abruptly (their last wills are published).
func (b *Broker) Kick() {
	b.mu.Lock()
	cs := make([]*client, 0, len(b.clients))
	for c := range b.clients {
		cs = append(cs, c)
	}
	b.mu.Unlock()
	for _, c := range cs {
		c.nc.Close()
	}
}

// Clients is the number of connected clients.
func (b *Broker) Clients() int { b.mu.Lock(); defer b.mu.Unlock(); return len(b.clients) }

// Connects lists every accepted CONNECT so far.
func (b *Broker) Connects() []Connect {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Connect(nil), b.connects...)
}

// Received lists every PUBLISH clients sent, in order.
func (b *Broker) Received() []Msg {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Msg(nil), b.got...)
}

// Retained is the retained message on topic.
func (b *Broker) Retained(topic string) (Msg, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	m, ok := b.retained[topic]
	return m, ok
}

// RetainedTopics lists the topics holding a retained message under prefix.
func (b *Broker) RetainedTopics(prefix string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for t := range b.retained {
		if strings.HasPrefix(t, prefix) {
			out = append(out, t)
		}
	}
	return out
}

// Publish sends a message to subscribed clients (as another client of the broker would).
func (b *Broker) Publish(m Msg) { b.route(m) }

// SetRetained stores a retained message without sending it to anyone (left there while nobody listened).
func (b *Broker) SetRetained(m Msg) {
	b.mu.Lock()
	m.Retain = true
	b.retained[m.Topic] = m
	b.mu.Unlock()
}

// WaitFor polls cond for up to 5 s.
func WaitFor(t testing.TB, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func (b *Broker) accept() {
	for {
		nc, err := b.ln.Accept()
		if err != nil {
			return
		}
		go b.serve(nc)
	}
}

func (b *Broker) route(m Msg) {
	b.mu.Lock()
	if m.Retain {
		if len(m.Payload) == 0 {
			delete(b.retained, m.Topic)
		} else {
			b.retained[m.Topic] = m
		}
	}
	var to []*client
	for c := range b.clients {
		for _, f := range c.subs {
			if match(f, m.Topic) {
				to = append(to, c)
				break
			}
		}
	}
	b.mu.Unlock()
	for _, c := range to {
		c.send(publish(m.Topic, m.Payload, false))
	}
}

func (b *Broker) serve(nc net.Conn) {
	defer nc.Close()
	br := bufio.NewReader(nc)
	c := &client{nc: nc}
	typ, flags, body, err := read(br)
	if err != nil || typ != 1 {
		return
	}
	cn, ok := parseConnect(body)
	if !ok {
		return
	}
	_ = flags
	rc := byte(b.Refuse.Load())
	if rc == 0 && b.User != "" && (cn.User != b.User || cn.Pass != b.Pass) {
		rc = 4
	}
	if rc != 0 {
		c.send(frame(2, 0, []byte{0, rc}))
		return
	}
	c.will = cn.Will
	// Recorded before CONNACK goes out, so a test that checks Connects right after Dial sees this one. Under the
	// lock, so a Publish arriving meanwhile reaches the client after its CONNACK.
	b.mu.Lock()
	b.connects = append(b.connects, cn)
	b.clients[c] = struct{}{}
	c.send(frame(2, 0, []byte{0, 0}))
	b.mu.Unlock()
	graceful := false
	defer func() {
		b.mu.Lock()
		delete(b.clients, c)
		b.mu.Unlock()
		if !graceful && c.will != nil {
			b.route(*c.will)
		}
	}()
	for {
		typ, flags, body, err := read(br)
		if err != nil {
			return
		}
		switch typ {
		case 3: // PUBLISH
			qos, retain := flags>>1&3, flags&1 == 1
			if len(body) < 2 {
				return
			}
			n := int(binary.BigEndian.Uint16(body))
			if len(body) < 2+n {
				return
			}
			topic, rest := string(body[2:2+n]), body[2+n:]
			var id []byte
			if qos == 1 {
				if len(rest) < 2 {
					return
				}
				id, rest = rest[:2], rest[2:]
			}
			m := Msg{Topic: topic, Payload: append([]byte(nil), rest...), QoS: qos, Retain: retain}
			b.mu.Lock()
			b.got = append(b.got, m)
			b.mu.Unlock()
			if qos == 1 {
				c.send(frame(4, 0, id))
			}
			b.route(m)
		case 8: // SUBSCRIBE
			if flags != 2 || len(body) < 2 {
				return
			}
			id, rest := body[:2], body[2:]
			var codes, filters []string
			for len(rest) > 0 {
				if len(rest) < 2 {
					return
				}
				n := int(binary.BigEndian.Uint16(rest))
				if len(rest) < 3+n {
					return
				}
				filters = append(filters, string(rest[2:2+n]))
				codes = append(codes, string([]byte{min(rest[2+n], 1)}))
				rest = rest[3+n:]
			}
			b.mu.Lock()
			c.subs = append(c.subs, filters...)
			var ret []Msg
			for _, m := range b.retained {
				for _, f := range filters {
					if match(f, m.Topic) {
						ret = append(ret, m)
						break
					}
				}
			}
			b.mu.Unlock()
			c.send(frame(9, 0, append(append([]byte(nil), id...), strings.Join(codes, "")...)))
			for _, m := range ret {
				c.send(publish(m.Topic, m.Payload, true))
			}
		case 12: // PINGREQ
			if !b.NoPong.Load() {
				c.send(frame(13, 0, nil))
			}
		case 14: // DISCONNECT
			graceful = true
			return
		default:
			return
		}
	}
}

func (c *client) send(b []byte) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.nc.SetWriteDeadline(time.Now().Add(5 * time.Second))
	c.nc.Write(b)
}

func frame(typ, flags byte, body []byte) []byte {
	out := []byte{typ<<4 | flags}
	n := len(body)
	for {
		d := byte(n % 128)
		n /= 128
		if n > 0 {
			d |= 0x80
		}
		out = append(out, d)
		if n == 0 {
			break
		}
	}
	return append(out, body...)
}

// publish is a QoS 0 PUBLISH to a subscriber.
func publish(topic string, payload []byte, retain bool) []byte {
	body := binary.BigEndian.AppendUint16(nil, uint16(len(topic)))
	body = append(append(body, topic...), payload...)
	var f byte
	if retain {
		f = 1
	}
	return frame(3, f, body)
}

func read(br *bufio.Reader) (typ, flags byte, body []byte, err error) {
	h, err := br.ReadByte()
	if err != nil {
		return 0, 0, nil, err
	}
	n, mul := 0, 1
	for i := 0; ; i++ {
		if i == 4 {
			return 0, 0, nil, errors.New("bad length")
		}
		d, err := br.ReadByte()
		if err != nil {
			return 0, 0, nil, err
		}
		n += int(d&0x7f) * mul
		mul *= 128
		if d&0x80 == 0 {
			break
		}
	}
	if n > 1<<20 {
		return 0, 0, nil, errors.New("too large")
	}
	body = make([]byte, n)
	_, err = io.ReadFull(br, body)
	return h >> 4, h & 15, body, err
}

func parseConnect(b []byte) (Connect, bool) {
	var c Connect
	str := func() (string, bool) {
		if len(b) < 2 {
			return "", false
		}
		n := int(binary.BigEndian.Uint16(b))
		if len(b) < 2+n {
			return "", false
		}
		s := string(b[2 : 2+n])
		b = b[2+n:]
		return s, true
	}
	proto, ok := str()
	if !ok || proto != "MQTT" || len(b) < 4 || b[0] != 4 {
		return c, false
	}
	flags := b[1]
	c.KeepAlive = binary.BigEndian.Uint16(b[2:])
	c.Clean = flags&2 != 0
	b = b[4:]
	if c.ClientID, ok = str(); !ok {
		return c, false
	}
	if flags&4 != 0 {
		t, ok1 := str()
		p, ok2 := str()
		if !ok1 || !ok2 {
			return c, false
		}
		c.Will = &Msg{Topic: t, Payload: []byte(p), QoS: flags >> 3 & 3, Retain: flags&0x20 != 0}
	}
	if flags&0x80 != 0 {
		if c.User, ok = str(); !ok {
			return c, false
		}
	}
	if flags&0x40 != 0 {
		if c.Pass, ok = str(); !ok {
			return c, false
		}
	}
	return c, len(b) == 0
}

func match(filter, topic string) bool {
	fs, ts := strings.Split(filter, "/"), strings.Split(topic, "/")
	for i, f := range fs {
		if f == "#" {
			return true
		}
		if i >= len(ts) || f != "+" && f != ts[i] {
			return false
		}
	}
	return len(fs) == len(ts)
}
