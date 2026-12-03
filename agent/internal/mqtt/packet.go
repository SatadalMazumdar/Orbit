// SPDX-License-Identifier: GPL-3.0-or-later

// Package mqtt is a small MQTT 3.1.1 client (OASIS "MQTT Version 3.1.1"): CONNECT with a clean session, user
// name / password and an optional last will; PUBLISH and SUBSCRIBE at QoS 0 and 1 (retain included); keepalive
// pings; plain TCP or TLS; and a Client that reconnects with back-off. Only what Orbit's Home Assistant bridge
// needs (docs/PROTOCOL.md 30): no QoS 2, no persistent sessions, no MQTT 5.
package mqtt

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Control packet types (MQTT 3.1.1, 2.2.1).
const (
	typeConnect     = 1
	typeConnack     = 2
	typePublish     = 3
	typePuback      = 4
	typeSubscribe   = 8
	typeSuback      = 9
	typeUnsubscribe = 10
	typeUnsuback    = 11
	typePingreq     = 12
	typePingresp    = 13
	typeDisconnect  = 14
)

// MaxRemaining is the largest remaining length the protocol can encode (four varint bytes).
const MaxRemaining = 268_435_455

// DefaultMaxPacket caps what this client reads: Orbit only receives short commands and claims.
const DefaultMaxPacket = 256 << 10

var (
	ErrMalformed = errors.New("mqtt: malformed packet")
	ErrTooLarge  = errors.New("mqtt: packet too large")
)

// appendVarint appends the remaining-length encoding of n (0..MaxRemaining).
func appendVarint(b []byte, n int) []byte {
	for {
		d := byte(n % 128)
		n /= 128
		if n > 0 {
			d |= 0x80
		}
		b = append(b, d)
		if n == 0 {
			return b
		}
	}
}

// readVarint reads a remaining length: at most four bytes.
func readVarint(r io.ByteReader) (int, error) {
	n, mul := 0, 1
	for i := 0; i < 4; i++ {
		d, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		n += int(d&0x7f) * mul
		if d&0x80 == 0 {
			return n, nil
		}
		mul *= 128
	}
	return 0, ErrMalformed
}

// appendString appends a UTF-8 string with its two-byte length (callers keep it ≤ 65535 bytes).
func appendString(b []byte, s string) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(len(s)))
	return append(b, s...)
}

func appendBytes(b, s []byte) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(len(s)))
	return append(b, s...)
}

// packet is one control packet: the fixed header's type and flags, and the rest.
type packet struct {
	typ   byte
	flags byte
	body  []byte
}

// encode returns the whole packet: fixed header, remaining length, body.
func (p packet) encode() ([]byte, error) {
	if len(p.body) > MaxRemaining {
		return nil, ErrTooLarge
	}
	b := make([]byte, 0, len(p.body)+5)
	b = append(b, p.typ<<4|p.flags&0x0f)
	b = appendVarint(b, len(p.body))
	return append(b, p.body...), nil
}

// readPacket reads one packet of at most max body bytes.
func readPacket(r *bufio.Reader, max int) (packet, error) {
	h, err := r.ReadByte()
	if err != nil {
		return packet{}, err
	}
	n, err := readVarint(r)
	if err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return packet{}, err
	}
	if n > max {
		return packet{}, ErrTooLarge
	}
	p := packet{typ: h >> 4, flags: h & 0x0f, body: make([]byte, n)}
	if _, err := io.ReadFull(r, p.body); err != nil {
		return packet{}, err
	}
	return p, nil
}

// reader walks a packet body.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) u8() byte {
	if len(r.b) < 1 {
		r.bad = true
		return 0
	}
	v := r.b[0]
	r.b = r.b[1:]
	return v
}

func (r *reader) u16() uint16 {
	if len(r.b) < 2 {
		r.bad = true
		return 0
	}
	v := binary.BigEndian.Uint16(r.b)
	r.b = r.b[2:]
	return v
}

func (r *reader) bytes() []byte {
	n := int(r.u16())
	if r.bad || len(r.b) < n {
		r.bad = true
		return nil
	}
	v := r.b[:n:n]
	r.b = r.b[n:]
	return v
}

func (r *reader) str() string { return string(r.bytes()) }

// Message is one application message.
type Message struct {
	Topic   string
	Payload []byte
	QoS     byte // 0 or 1
	Retain  bool
	Dup     bool // incoming only
}

// encodePublish builds a PUBLISH (id is ignored for QoS 0).
func encodePublish(m Message, id uint16) packet {
	flags := m.QoS << 1
	if m.Retain {
		flags |= 1
	}
	if m.Dup {
		flags |= 8
	}
	body := appendString(make([]byte, 0, 2+len(m.Topic)+2+len(m.Payload)), m.Topic)
	if m.QoS > 0 {
		body = binary.BigEndian.AppendUint16(body, id)
	}
	return packet{typ: typePublish, flags: flags, body: append(body, m.Payload...)}
}

// decodePublish parses a PUBLISH; id is 0 for QoS 0.
func decodePublish(p packet) (m Message, id uint16, err error) {
	m.QoS, m.Retain, m.Dup = p.flags>>1&3, p.flags&1 == 1, p.flags&8 != 0
	if m.QoS > 1 { // never asked for (subscriptions are QoS ≤ 1), and QoS 3 is invalid
		return m, 0, fmt.Errorf("mqtt: unsupported QoS %d", m.QoS)
	}
	r := &reader{b: p.body}
	m.Topic = r.str()
	if m.QoS > 0 {
		id = r.u16()
	}
	if r.bad || !ValidTopic(m.Topic) || m.QoS > 0 && id == 0 {
		return m, 0, ErrMalformed
	}
	m.Payload = r.b
	return m, id, nil
}

// connectPacket builds CONNECT (protocol level 4, clean session).
func connectPacket(clientID, user, pass string, keepAliveSec uint16, will *Message) packet {
	flags := byte(0x02) // clean session
	body := appendString(nil, "MQTT")
	body = append(body, 4)
	if will != nil {
		flags |= 0x04 | will.QoS<<3
		if will.Retain {
			flags |= 0x20
		}
	}
	if user != "" {
		flags |= 0x80
		if pass != "" {
			flags |= 0x40
		}
	}
	body = append(body, flags)
	body = binary.BigEndian.AppendUint16(body, keepAliveSec)
	body = appendString(body, clientID)
	if will != nil {
		body = appendString(body, will.Topic)
		body = appendBytes(body, will.Payload)
	}
	if user != "" {
		body = appendString(body, user)
		if pass != "" {
			body = appendString(body, pass)
		}
	}
	return packet{typ: typeConnect, body: body}
}

// Sub is one SUBSCRIBE entry.
type Sub struct {
	Filter string
	QoS    byte
}

func subscribePacket(id uint16, subs []Sub) packet {
	body := binary.BigEndian.AppendUint16(nil, id)
	for _, s := range subs {
		body = appendString(body, s.Filter)
		body = append(body, s.QoS)
	}
	return packet{typ: typeSubscribe, flags: 0x02, body: body}
}

func idPacket(typ, flags byte, id uint16) packet {
	return packet{typ: typ, flags: flags, body: binary.BigEndian.AppendUint16(nil, id)}
}

// ConnackError is a refused connection (CONNACK return code 1–5).
type ConnackError byte

func (e ConnackError) Error() string {
	switch e {
	case 1:
		return "the broker doesn't speak MQTT 3.1.1"
	case 2:
		return "the broker rejected the client id"
	case 3:
		return "the MQTT service is unavailable"
	case 4:
		return "bad user name or password"
	case 5:
		return "not authorized"
	}
	return fmt.Sprintf("connection refused (code %d)", byte(e))
}

// ValidTopic: a topic name to publish to: 1–65535 bytes of UTF-8, no wildcards, no NUL.
func ValidTopic(t string) bool {
	return t != "" && len(t) <= 65535 && utf8.ValidString(t) && !strings.ContainsAny(t, "+#\x00")
}

// ValidFilter: a subscription filter: '+' fills a whole level, '#' only as the whole last level.
func ValidFilter(f string) bool {
	if f == "" || len(f) > 65535 || !utf8.ValidString(f) || strings.ContainsRune(f, 0) {
		return false
	}
	levels := strings.Split(f, "/")
	for i, l := range levels {
		switch {
		case l == "#" && i == len(levels)-1, l == "+":
		case strings.ContainsAny(l, "+#"):
			return false
		}
	}
	return true
}

// Match reports whether topic matches filter (MQTT 3.1.1, 4.7). Topics starting with '$' only match filters that
// name it.
func Match(filter, topic string) bool {
	if strings.HasPrefix(topic, "$") && !strings.HasPrefix(filter, "$") && (strings.HasPrefix(filter, "+") || strings.HasPrefix(filter, "#")) {
		return false
	}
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
