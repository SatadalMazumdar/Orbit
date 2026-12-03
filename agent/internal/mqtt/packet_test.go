// SPDX-License-Identifier: GPL-3.0-or-later

package mqtt

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"testing"
)

func TestVarint(t *testing.T) {
	for _, n := range []int{0, 1, 127, 128, 16383, 16384, 2097151, 2097152, MaxRemaining} {
		b := appendVarint(nil, n)
		got, err := readVarint(bytes.NewReader(b))
		if err != nil || got != n || len(b) > 4 {
			t.Errorf("%d: %v %d (%d bytes)", n, err, got, len(b))
		}
	}
	if _, err := readVarint(bytes.NewReader([]byte{0xff, 0xff, 0xff, 0xff, 0x01})); !errors.Is(err, ErrMalformed) {
		t.Errorf("five length bytes: %v", err)
	}
	if _, err := readVarint(bytes.NewReader([]byte{0x80})); !errors.Is(err, io.EOF) {
		t.Errorf("cut length: %v", err)
	}
}

func TestReadPacketLimits(t *testing.T) {
	// The largest length the protocol can say, with no body behind it: refused before anything is allocated
	// or read (a ReadFull attempt would have reported EOF instead).
	huge := []byte{typePublish << 4, 0xff, 0xff, 0xff, 0x7f}
	if _, err := readPacket(bufio.NewReader(bytes.NewReader(huge)), DefaultMaxPacket); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("huge: %v", err)
	}
	allocs := testing.AllocsPerRun(100, func() {
		readPacket(bufio.NewReaderSize(bytes.NewReader(huge), 16), DefaultMaxPacket)
	})
	if allocs > 4 { // the reader and its buffer, never the body
		t.Errorf("allocs %v", allocs)
	}
	over := append([]byte{typePublish << 4}, appendVarint(nil, 1025)...)
	if _, err := readPacket(bufio.NewReader(bytes.NewReader(over)), 1024); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over max: %v", err)
	}
	if _, err := readPacket(bufio.NewReader(bytes.NewReader([]byte{0x30, 5, 0, 1})), 1024); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("short body: %v", err)
	}
	if _, err := readPacket(bufio.NewReader(bytes.NewReader([]byte{0x30})), 1024); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("no length: %v", err)
	}
	if _, err := (packet{typ: typePublish, body: make([]byte, MaxRemaining+1)}).encode(); !errors.Is(err, ErrTooLarge) {
		t.Errorf("encode too large: %v", err)
	}
}

func TestPublishRoundTrip(t *testing.T) {
	for _, m := range []Message{
		{Topic: "a/b", Payload: []byte("hi")},
		{Topic: "orbit/x/state", Payload: []byte(`{"online":true}`), QoS: 1, Retain: true},
		{Topic: "é/ü", Payload: nil, QoS: 1},
	} {
		b, err := encodePublish(m, 7).encode()
		if err != nil {
			t.Fatal(err)
		}
		p, err := readPacket(bufio.NewReader(bytes.NewReader(b)), 1024)
		if err != nil {
			t.Fatal(err)
		}
		got, id, err := decodePublish(p)
		if err != nil || got.Topic != m.Topic || !bytes.Equal(got.Payload, m.Payload) || got.QoS != m.QoS || got.Retain != m.Retain {
			t.Errorf("%+v → %+v %v", m, got, err)
		}
		if m.QoS == 1 && id != 7 || m.QoS == 0 && id != 0 {
			t.Errorf("id %d", id)
		}
	}
	bad := []packet{
		{typ: typePublish, flags: 4, body: []byte{0, 1, 'a'}},       // QoS 2
		{typ: typePublish, flags: 6, body: []byte{0, 1, 'a', 0, 1}}, // QoS 3
		{typ: typePublish, body: []byte{0, 5, 'a'}},                 // topic runs past the end
		{typ: typePublish, flags: 2, body: []byte{0, 1, 'a', 0, 0}}, // QoS 1 with id 0
		{typ: typePublish, flags: 2, body: []byte{0, 1, 'a', 0}},    // id cut
		{typ: typePublish, body: []byte{0, 1, '#'}},                 // wildcard in a topic name
		{typ: typePublish, body: []byte{0, 2, 0xff, 0xfe}},          // not UTF-8
		{typ: typePublish, body: []byte{0, 0}},                      // empty topic
		{typ: typePublish, body: []byte{0, 3, 'a', 0, 'b'}},         // NUL
		{typ: typePublish, body: nil},                               // nothing
	}
	for i, p := range bad {
		if _, _, err := decodePublish(p); err == nil {
			t.Errorf("bad %d accepted", i)
		}
	}
}

func TestConnectPacket(t *testing.T) {
	p := connectPacket("orbit-1", "u", "p", 30, &Message{Topic: "orbit/1/availability", Payload: []byte("offline"), QoS: 1, Retain: true})
	r := &reader{b: p.body}
	if r.str() != "MQTT" || r.u8() != 4 {
		t.Fatal("protocol")
	}
	if f := r.u8(); f != 0x02|0x04|0x08|0x20|0x80|0x40 {
		t.Fatalf("flags %08b", f)
	}
	if r.u16() != 30 || r.str() != "orbit-1" || r.str() != "orbit/1/availability" || string(r.bytes()) != "offline" ||
		r.str() != "u" || r.str() != "p" || r.bad || len(r.b) != 0 {
		t.Fatal("payload")
	}
	p = connectPacket("c", "", "", 10, nil)
	if p.body[7] != 0x02 {
		t.Fatalf("plain flags %08b", p.body[7])
	}
}

func TestTopics(t *testing.T) {
	for f, want := range map[string]bool{"a/b": true, "a/+/c": true, "#": true, "a/#": true, "+": true, "a/#/b": false,
		"a+/b": false, "a/b#": false, "": false, "a\x00": false} {
		if ValidFilter(f) != want {
			t.Errorf("ValidFilter(%q) != %v", f, want)
		}
	}
	for _, c := range []struct {
		f, t string
		want bool
	}{{"orbit/+/cmd/+", "orbit/x/cmd/lock", true}, {"orbit/+/cmd/+", "orbit/x/cmd/lock/y", false},
		{"orbit/#", "orbit", true}, {"orbit/#", "orbit/a/b", true}, {"+/x", "$SYS/x", false}, {"#", "$SYS/x", false},
		{"$SYS/#", "$SYS/x", true}, {"a/b", "a/b", true}, {"a/b", "a/c", false}, {"a/+", "a", false}} {
		if Match(c.f, c.t) != c.want {
			t.Errorf("Match(%q, %q) != %v", c.f, c.t, c.want)
		}
	}
	if !ValidTopic("homeassistant/sensor/orbit_x/battery/config") || ValidTopic("a/+") || ValidTopic("") {
		t.Error("ValidTopic")
	}
}

// decodeAny runs every decoder this client has on data; none may panic, and a packet's body is never larger
// than the limit it was read with.
func decodeAny(t *testing.T, data []byte) {
	const limit = 1024
	br := bufio.NewReader(bytes.NewReader(data))
	for range 8 {
		p, err := readPacket(br, limit)
		if err != nil {
			return
		}
		if len(p.body) > limit {
			t.Fatalf("body %d > %d", len(p.body), limit)
		}
		decodePublish(p)
		connack(p)
		r := &reader{b: p.body}
		r.str()
		r.u16()
		r.bytes()
	}
}

func FuzzReadPacket(f *testing.F) {
	for _, s := range [][]byte{
		{0x20, 2, 0, 0}, {0x30, 0xff, 0xff, 0xff, 0x7f}, {0x32, 7, 0, 3, 'a', '/', 'b', 0, 1}, {0x90, 3, 0, 1, 0},
		{0xd0, 0}, {0x30, 0x80, 0x80, 0x80, 0x80, 0x01}, {0x30, 2, 0xff, 0xff}, {0x3f, 0},
	} {
		f.Add(s)
	}
	f.Fuzz(decodeAny)
}

// TestRandomPackets is the fuzz target over random input, so plain `go test` covers more than the seeds.
func TestRandomPackets(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		b := make([]byte, r.IntN(40))
		for i := range b {
			b[i] = byte(r.UintN(256))
		}
		if len(b) > 0 && r.IntN(2) == 0 {
			b[0] = byte(r.IntN(16)) << 4 // a real packet type more often
		}
		decodeAny(t, b)
	}
}
