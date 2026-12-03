// SPDX-License-Identifier: GPL-3.0-or-later

package mqtt

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"orbit/internal/mqtt/mqtttest"
)

func TestParseURL(t *testing.T) {
	for in, want := range map[string]Endpoint{
		"mqtt://broker.lan":          {Host: "broker.lan", Addr: "broker.lan:1883"},
		"mqtts://broker.lan":         {TLS: true, Host: "broker.lan", Addr: "broker.lan:8883"},
		"MQTT://10.0.0.5:1884/":      {Host: "10.0.0.5", Addr: "10.0.0.5:1884"},
		" mqtts://[fd00::1]:8884 ":   {TLS: true, Host: "fd00::1", Addr: "[fd00::1]:8884"},
		"mqtt://homeassistant.local": {Host: "homeassistant.local", Addr: "homeassistant.local:1883"},
	} {
		got, err := ParseURL(in)
		if err != nil || got != want {
			t.Errorf("%q → %+v %v", in, got, err)
		}
	}
	for _, in := range []string{"", "broker.lan:1883", "http://broker", "tcp://broker", "mqtt://", "mqtt://u:p@broker",
		"mqtt://broker/x", "mqtt://broker?x=1", "mqtt://broker#f", "mqtt://broker:0", "mqtt://broker:70000",
		"mqtt://broker:abc", "ws://broker", "mqtt:broker", strings.Repeat("a", 600)} {
		if _, err := ParseURL(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
	// no TLS only where the traffic stays private: this PC, private networks, the tailnet
	for _, in := range []string{"mqtt://127.0.0.1", "mqtt://[::1]", "mqtt://192.168.1.10:1883", "mqtt://10.0.0.5", "mqtt://172.20.1.1",
		"mqtt://100.101.102.103", "mqtt://[fd7a:115c:a1e0::5]", "mqtt://[fe80::1]", "mqtts://8.8.8.8", "mqtts://[2001:db8::1]"} {
		if _, err := ParseURL(in); err != nil {
			t.Errorf("%q refused: %v", in, err)
		}
	}
	for _, in := range []string{"mqtt://8.8.8.8", "mqtt://100.128.0.1", "mqtt://172.32.0.1:1883", "mqtt://[2001:db8::1]", "mqtt://[::ffff:8.8.8.8]"} {
		if _, err := ParseURL(in); !errors.Is(err, ErrPlainPublic) {
			t.Errorf("%q: %v", in, err)
		}
	}
	// a name is judged by the address it resolves to, when it is dialled
	for addr, ok := range map[string]bool{"192.168.1.10:1883": true, "127.0.0.1:1883": true, "[fd00::1]:1883": true, "100.64.0.9:1883": true,
		"93.184.216.34:1883": false, "[2606:4700::1]:1883": false, "broker.example:1883": false} {
		if err := plainControl("tcp4", addr, nil); (err == nil) != ok {
			t.Errorf("dial %s: %v", addr, err)
		}
	}
	// the password never shows up in the error
	if _, err := ParseURL("mqtt://user:s3cret@broker"); err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("userinfo: %v", err)
	}
}

func opts(b *mqtttest.Broker) Options {
	return Options{URL: b.URL(), ClientID: "orbit-test"}
}

func TestConnectPublishSubscribe(t *testing.T) {
	b := mqtttest.Start(t)
	b.User, b.Pass = "ha", "pw"
	got := make(chan Message, 4)
	o := opts(b)
	o.Username, o.Password = "ha", "pw"
	o.Will = &Message{Topic: "orbit/t/availability", Payload: []byte("offline"), QoS: 1, Retain: true}
	o.OnMessage = func(m Message) { got <- m }
	c, err := Dial(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	cn := b.Connects()
	if len(cn) != 1 || cn[0].ClientID != "orbit-test" || cn[0].User != "ha" || cn[0].Pass != "pw" || !cn[0].Clean ||
		cn[0].KeepAlive != 30 || cn[0].Will == nil || cn[0].Will.Topic != "orbit/t/availability" || !cn[0].Will.Retain || cn[0].Will.QoS != 1 {
		t.Fatalf("connect %+v", cn)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b.Publish(mqtttest.Msg{Topic: "orbit/t/cmd/lock", Payload: []byte("PRESS"), Retain: true}) // retained before subscribing
	codes, err := c.Subscribe(ctx, Sub{Filter: "orbit/+/cmd/+", QoS: 1}, Sub{Filter: "x/#"})
	if err != nil || len(codes) != 2 || codes[0] != 1 || codes[1] != 0 {
		t.Fatalf("subscribe %v %v", codes, err)
	}
	select {
	case m := <-got:
		if m.Topic != "orbit/t/cmd/lock" || string(m.Payload) != "PRESS" || !m.Retain {
			t.Fatalf("retained delivery %+v", m)
		}
	case <-ctx.Done():
		t.Fatal("no retained delivery")
	}
	b.Publish(mqtttest.Msg{Topic: "orbit/t/cmd/next", Payload: []byte("PRESS")})
	select {
	case m := <-got:
		if m.Topic != "orbit/t/cmd/next" || m.Retain {
			t.Fatalf("live delivery %+v", m)
		}
	case <-ctx.Done():
		t.Fatal("no live delivery")
	}
	if err := c.Publish(ctx, Message{Topic: "orbit/t/state", Payload: []byte(`{"online":true}`), QoS: 1, Retain: true}); err != nil {
		t.Fatal(err)
	}
	if m, ok := b.Retained("orbit/t/state"); !ok || string(m.Payload) != `{"online":true}` {
		t.Fatalf("retained %+v %v", m, ok)
	}
	if err := c.Publish(ctx, Message{Topic: "orbit/t/q0", Payload: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	mqtttest.WaitFor(t, "QoS 0 publish", func() bool { return len(b.Received()) == 2 })
	for _, bad := range []Message{{Topic: "a/+"}, {Topic: ""}, {Topic: "a", QoS: 2}} {
		if c.Publish(ctx, bad) == nil {
			t.Errorf("published %+v", bad)
		}
	}
	if _, err := c.Subscribe(ctx, Sub{Filter: "a/#/b"}); err == nil {
		t.Error("bad filter subscribed")
	}

	// a graceful close: DISCONNECT, so no last will
	c.Close()
	mqtttest.WaitFor(t, "disconnect", func() bool { return b.Clients() == 0 })
	if _, ok := b.Retained("orbit/t/availability"); ok {
		t.Fatal("will published after DISCONNECT")
	}
	if !errors.Is(c.Err(), ErrClosed) || c.Publish(ctx, Message{Topic: "a"}) == nil {
		t.Fatal("closed conn still works")
	}
}

func TestRefusedAndWill(t *testing.T) {
	b := mqtttest.Start(t)
	b.User, b.Pass = "ha", "right"
	o := opts(b)
	o.Username, o.Password = "ha", "wrong-secret"
	_, err := Dial(context.Background(), o)
	var ce ConnackError
	if !errors.As(err, &ce) || ce != 4 || strings.Contains(err.Error(), "wrong-secret") {
		t.Fatalf("bad password: %v", err)
	}
	b.User = ""
	b.Refuse.Store(5)
	if _, err := Dial(context.Background(), opts(b)); !errors.As(err, &ce) || ce != 5 {
		t.Fatalf("not authorized: %v", err)
	}
	b.Refuse.Store(0)

	o = opts(b)
	o.Will = &Message{Topic: "orbit/t/availability", Payload: []byte("offline"), Retain: true}
	c, err := Dial(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	b.Kick() // the connection drops: the broker publishes the will
	<-c.Done()
	mqtttest.WaitFor(t, "will", func() bool {
		m, ok := b.Retained("orbit/t/availability")
		return ok && string(m.Payload) == "offline"
	})
	if c.Err() == nil {
		t.Fatal("no error after drop")
	}
	if _, _, err := (&Options{URL: b.URL(), ClientID: "x", Password: "p"}).check(); err == nil {
		t.Error("password without user accepted")
	}
}

func TestKeepAlive(t *testing.T) {
	defer func(k time.Duration) { minKeepAlive = k }(minKeepAlive)
	minKeepAlive = 40 * time.Millisecond
	b := mqtttest.Start(t)
	o := opts(b)
	o.KeepAlive = 40 * time.Millisecond
	c, err := Dial(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // pings answered: still up
	select {
	case <-c.Done():
		t.Fatalf("dropped while the broker answers: %v", c.Err())
	default:
	}
	b.NoPong.Store(true)
	select {
	case <-c.Done():
		if !errors.Is(c.Err(), errKeepAlive) {
			t.Fatalf("err %v", c.Err())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("unanswered pings didn't end the connection")
	}
}

func TestDialCancel(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() { // accepts and never answers CONNECT
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = Dial(ctx, Options{URL: "mqtt://" + ln.Addr().String(), ClientID: "x"})
	if err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("dial %v after %v", err, time.Since(start))
	}
}

func TestClientReconnects(t *testing.T) {
	b := mqtttest.Start(t)
	var connects, downs atomic.Int32
	var mu sync.Mutex
	var lastErr error
	o := opts(b)
	o.MinBackoff, o.MaxBackoff = 5*time.Millisecond, 20*time.Millisecond
	o.Will = &Message{Topic: "orbit/t/availability", Payload: []byte("offline"), Retain: true}
	o.OnConnect = func(c *Conn) {
		connects.Add(1)
		c.Subscribe(context.Background(), Sub{Filter: "orbit/t/cmd/+"})
		c.Publish(context.Background(), Message{Topic: "orbit/t/availability", Payload: []byte("online"), QoS: 1, Retain: true})
	}
	o.OnState = func(up bool, err error) {
		if !up {
			downs.Add(1)
			mu.Lock()
			lastErr = err
			mu.Unlock()
		}
	}
	cl, err := NewClient(o)
	if err != nil {
		t.Fatal(err)
	}
	if cl.Publish(context.Background(), Message{Topic: "a"}) != ErrNotConnected {
		t.Fatal("publish before connecting")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- cl.Run(ctx) }()
	mqtttest.WaitFor(t, "first connect", func() bool { return connects.Load() == 1 && cl.Conn() != nil })
	b.Kick()
	mqtttest.WaitFor(t, "reconnect", func() bool { return connects.Load() == 2 && cl.Conn() != nil })
	mqtttest.WaitFor(t, "birth after reconnect", func() bool { m, _ := b.Retained("orbit/t/availability"); return string(m.Payload) == "online" })
	if err := cl.Publish(context.Background(), Message{Topic: "orbit/t/state", Payload: []byte("{}"), QoS: 1}); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run: %v", err)
	}
	mqtttest.WaitFor(t, "disconnect", func() bool { return b.Clients() == 0 })
	if m, _ := b.Retained("orbit/t/availability"); string(m.Payload) != "online" {
		t.Fatal("stopping published the will (no DISCONNECT?)")
	}
	mu.Lock()
	if lastErr != nil {
		t.Errorf("stop reported %v", lastErr)
	}
	mu.Unlock()

	// a broker that is down: Run keeps trying with back-off and still stops on cancel
	b.Close()
	cl, _ = NewClient(o)
	ctx, cancel = context.WithCancel(context.Background())
	go func() { done <- cl.Run(ctx) }()
	time.Sleep(60 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run didn't stop")
	}
}

func TestBackoff(t *testing.T) {
	d := time.Second
	for range 10 {
		d = NextBackoff(d, time.Second, 2*time.Minute)
	}
	if d != 2*time.Minute || NextBackoff(0, time.Second, time.Minute) != time.Second {
		t.Fatalf("backoff %v", d)
	}
	for _, r := range []func(int64) int64{func(int64) int64 { return 0 }, func(n int64) int64 { return n - 1 }} {
		j := Jitter(10*time.Second, r)
		if j < 5*time.Second || j > 10*time.Second {
			t.Fatalf("jitter %v", j)
		}
	}
	if Jitter(0, func(int64) int64 { return 0 }) != 0 {
		t.Fatal("jitter of 0")
	}
}

// testCA makes a CA and a server certificate for 127.0.0.1 signed by it.
func testCA(t *testing.T) (caPEM []byte, server tls.Certificate) {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"}, IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "broker"},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		KeyUsage: x509.KeyUsageDigitalSignature, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, leaf, caCert, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestTLS(t *testing.T) {
	caPEM, cert := testCA(t)
	b := mqtttest.StartTLS(t, &tls.Config{Certificates: []tls.Certificate{cert}})
	url := "mqtts://" + b.Addr()
	c, err := Dial(context.Background(), Options{URL: url, ClientID: "x", CAPEM: caPEM})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Publish(ctx, Message{Topic: "a/b", Payload: []byte("1"), QoS: 1}); err != nil {
		t.Fatal(err)
	}
	c.Close()
	// without the CA: the system roots don't know it, and verification is never skipped
	if _, err := Dial(context.Background(), Options{URL: url, ClientID: "x"}); err == nil {
		t.Fatal("self-signed broker accepted without its CA")
	}
	otherCA, _ := testCA(t)
	if _, err := Dial(context.Background(), Options{URL: url, ClientID: "x", CAPEM: otherCA}); err == nil {
		t.Fatal("accepted with the wrong CA")
	}
	if _, err := Dial(context.Background(), Options{URL: url, ClientID: "x", CAPEM: []byte("not pem")}); err == nil {
		t.Fatal("bad CA accepted")
	}
	if _, err := NewClient(Options{URL: "mqtt://" + b.Addr(), ClientID: "x", CAPEM: caPEM}); err == nil {
		t.Fatal("CA on plain mqtt:// accepted")
	}
	// a plain client against the TLS broker fails instead of hanging
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Second)
	defer cancel2()
	if _, err := Dial(ctx2, Options{URL: "mqtt://" + b.Addr(), ClientID: "x"}); err == nil {
		t.Fatal("plain dial to TLS broker succeeded")
	}
}
