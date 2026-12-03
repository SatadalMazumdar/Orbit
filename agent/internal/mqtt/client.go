// SPDX-License-Identifier: GPL-3.0-or-later

package mqtt

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"
)

// Defaults of Options.
const (
	DefaultKeepAlive  = 30 * time.Second
	DefaultMinBackoff = time.Second
	DefaultMaxBackoff = 2 * time.Minute
	connectTimeout    = 10 * time.Second // TCP + TLS + CONNACK
	writeTimeout      = 10 * time.Second
	queueLen          = 64 // incoming messages waiting for OnMessage; more are dropped
	stableAfter       = time.Minute
)

var (
	ErrClosed       = errors.New("mqtt: connection closed")
	ErrNotConnected = errors.New("mqtt: not connected")
	errKeepAlive    = errors.New("mqtt: the broker stopped answering (keepalive)")
)

// Endpoint is a parsed broker URL.
type Endpoint struct {
	TLS  bool
	Host string // name or address, for TLS verification
	Addr string // host:port to dial
}

// ErrPlainPublic: mqtt:// has no encryption, so the password and every command would cross the internet in the
// clear. It is for a broker on this PC, the home network or the tailnet; anywhere else takes mqtts://.
var ErrPlainPublic = errors.New("mqtt:// (no encryption) only works for a broker on this PC, your home network or your tailnet: use mqtts:// for this one")

// privateAddr: loopback, a private or link-local network, or Tailscale's range (100.64.0.0/10; its IPv6 range is
// inside the private fc00::/7).
func privateAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}

// plainControl is the dialer hook of an mqtt:// connection: it sees the address a broker name resolved to and
// refuses a public one before a byte is sent (ParseURL can only judge an address typed as numbers).
func plainControl(_, address string, _ syscall.RawConn) error {
	if ap, err := netip.ParseAddrPort(address); err != nil || !privateAddr(ap.Addr()) {
		return ErrPlainPublic
	}
	return nil
}

// ParseURL accepts mqtt://host[:port] (default 1883) and mqtts://host[:port] (TLS, default 8883). User info, paths,
// queries and fragments are refused: credentials belong in Options, where they are never logged. mqtt:// to a
// public address is refused (ErrPlainPublic); a name is checked when it is dialled.
func ParseURL(raw string) (Endpoint, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 512 {
		return Endpoint{}, errors.New("enter the broker as mqtt://host:1883 or mqtts://host:8883")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Endpoint{}, errors.New("not a broker address: use mqtt://host:1883 or mqtts://host:8883")
	}
	var ep Endpoint
	def := "1883"
	switch strings.ToLower(u.Scheme) {
	case "mqtt":
	case "mqtts":
		ep.TLS, def = true, "8883"
	default:
		return Endpoint{}, errors.New("the broker address must start with mqtt:// or mqtts://")
	}
	switch {
	case u.User != nil:
		return Endpoint{}, errors.New("put the user name and password in their own fields, not in the address")
	case u.Opaque != "" || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery:
		return Endpoint{}, errors.New("the broker address takes only a host and a port")
	case u.Hostname() == "":
		return Endpoint{}, errors.New("the broker address has no host")
	}
	port := u.Port()
	if port == "" {
		port = def
	} else if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return Endpoint{}, errors.New("the broker port must be 1–65535")
	}
	ep.Host = u.Hostname()
	ep.Addr = net.JoinHostPort(ep.Host, port)
	if ip, err := netip.ParseAddr(ep.Host); err == nil && !ep.TLS && !privateAddr(ip) {
		return Endpoint{}, ErrPlainPublic
	}
	return ep, nil
}

// CertPool parses a PEM bundle of CA certificates; an empty bundle is nil (the system roots).
func CertPool(pem []byte) (*x509.CertPool, error) {
	if len(strings.TrimSpace(string(pem))) == 0 {
		return nil, nil
	}
	p := x509.NewCertPool()
	if !p.AppendCertsFromPEM(pem) {
		return nil, errors.New("the CA certificate isn't a PEM certificate (-----BEGIN CERTIFICATE-----)")
	}
	return p, nil
}

// Options configure a connection and a Client.
type Options struct {
	URL       string // mqtt://host[:1883] or mqtts://host[:8883]
	ClientID  string
	Username  string
	Password  string
	Will      *Message      // published by the broker when the connection drops without DISCONNECT
	KeepAlive time.Duration // default DefaultKeepAlive; at least 5 s
	CAPEM     []byte        // mqtts: trust only these CAs instead of the system roots. Verification is never skipped.
	MaxPacket int           // largest packet read; default DefaultMaxPacket

	OnConnect func(c *Conn)                   // Client: after every CONNACK (subscribe, birth message), on Run's goroutine
	OnMessage func(Message)                   // incoming PUBLISH, one at a time, in order
	OnState   func(connected bool, err error) // Client: connected, dropped (err) and stopped (nil)

	MinBackoff, MaxBackoff time.Duration                                                     // Client: default 1 s, 2 min
	Dial                   func(ctx context.Context, network, addr string) (net.Conn, error) // tests; default net.Dialer
}

func (o *Options) check() (Endpoint, *tls.Config, error) {
	ep, err := ParseURL(o.URL)
	if err != nil {
		return ep, nil, err
	}
	switch {
	case o.ClientID == "" || len(o.ClientID) > 65535 || !utf8.ValidString(o.ClientID):
		return ep, nil, errors.New("mqtt: bad client id")
	case len(o.Username) > 65535 || !utf8.ValidString(o.Username) || len(o.Password) > 65535:
		return ep, nil, errors.New("mqtt: user name or password too long")
	case o.Password != "" && o.Username == "":
		return ep, nil, errors.New("a password needs a user name")
	case o.Will != nil && (!ValidTopic(o.Will.Topic) || o.Will.QoS > 1 || len(o.Will.Payload) > 65535):
		return ep, nil, errors.New("mqtt: bad last will")
	}
	if !ep.TLS {
		if len(o.CAPEM) > 0 {
			return ep, nil, errors.New("a CA certificate needs an mqtts:// broker")
		}
		return ep, nil, nil
	}
	pool, err := CertPool(o.CAPEM)
	if err != nil {
		return ep, nil, err
	}
	return ep, &tls.Config{ServerName: ep.Host, RootCAs: pool, MinVersion: tls.VersionTLS12}, nil
}

func (o *Options) keepAlive() time.Duration {
	k := o.KeepAlive
	if k == 0 {
		k = DefaultKeepAlive
	}
	return max(k, minKeepAlive)
}

// minKeepAlive is a variable so tests can ping fast.
var minKeepAlive = 5 * time.Second

// Conn is one MQTT session over one network connection. It ends on the first error (Done, Err); a Client makes a
// new one.
type Conn struct {
	nc        net.Conn
	br        *bufio.Reader
	maxPacket int
	keep      time.Duration
	onMsg     func(Message)

	wmu sync.Mutex // one packet at a time on the wire

	mu     sync.Mutex
	nextID uint16
	waits  map[uint16]chan packet
	err    error

	done    chan struct{}
	msgs    chan Message
	pingOut atomic.Bool
}

// Dial connects, sends CONNECT and waits for a successful CONNACK (ConnackError when refused), within ctx and
// connectTimeout.
func Dial(ctx context.Context, o Options) (*Conn, error) {
	ep, tc, err := o.check()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	dial := o.Dial
	if dial == nil {
		d := &net.Dialer{KeepAlive: 30 * time.Second}
		if !ep.TLS {
			d.Control = plainControl
		}
		dial = d.DialContext
	}
	nc, err := dial(ctx, "tcp", ep.Addr)
	if err != nil {
		if errors.Is(err, ErrPlainPublic) {
			return nil, ErrPlainPublic // without the "dial tcp …" wrapping: this is shown to the user
		}
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { nc.SetDeadline(time.Unix(1, 0)) }) // cancel = fail the blocked I/O
	defer stop()
	if dl, ok := ctx.Deadline(); ok {
		nc.SetDeadline(dl)
	}
	if tc != nil {
		t := tls.Client(nc, tc)
		if err := t.HandshakeContext(ctx); err != nil {
			nc.Close()
			return nil, err
		}
		nc = t
	}
	keep := o.keepAlive()
	b, err := connectPacket(o.ClientID, o.Username, o.Password, uint16(keep/time.Second), o.Will).encode()
	if err == nil {
		_, err = nc.Write(b)
	}
	maxP := o.MaxPacket
	if maxP <= 0 {
		maxP = DefaultMaxPacket
	}
	br := bufio.NewReader(nc)
	var p packet
	if err == nil {
		p, err = readPacket(br, maxP)
	}
	if err == nil {
		err = connack(p)
	}
	if err != nil {
		nc.Close()
		if ctx.Err() != nil && !errors.As(err, new(ConnackError)) {
			return nil, fmt.Errorf("no answer from the broker: %w", ctx.Err())
		}
		return nil, err
	}
	if !stop() {
		nc.Close()
		return nil, ctx.Err()
	}
	nc.SetDeadline(time.Time{})
	c := &Conn{nc: nc, br: br, maxPacket: maxP, keep: keep, onMsg: o.OnMessage, waits: map[uint16]chan packet{},
		done: make(chan struct{}), msgs: make(chan Message, queueLen)}
	go c.readLoop()
	go c.pinger()
	go c.dispatch()
	return c, nil
}

// connack checks a CONNACK: two bytes, return code 0.
func connack(p packet) error {
	if p.typ != typeConnack || p.flags != 0 || len(p.body) != 2 || p.body[0]&^1 != 0 {
		return ErrMalformed
	}
	if p.body[1] != 0 {
		return ConnackError(p.body[1])
	}
	return nil
}

// Done is closed when the connection has ended.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is why the connection ended (ErrClosed after Close); nil while it is up.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// fail ends the connection with err (the first error wins).
func (c *Conn) fail(err error) {
	if c.setErr(err) {
		c.shut()
	}
}

// setErr records why the connection ended; false if a reason was already recorded.
func (c *Conn) setErr(err error) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return false
	}
	c.err = err
	return true
}

func (c *Conn) shut() {
	close(c.done)
	c.nc.Close()
}

// Close sends DISCONNECT (so the broker drops the last will) and closes the connection. ErrClosed is recorded
// before DISCONNECT goes out: the broker hangs up on it, and the reader's EOF must not become the reason.
func (c *Conn) Close() error {
	if !c.setErr(ErrClosed) {
		return nil
	}
	c.write(packet{typ: typeDisconnect})
	c.shut()
	return nil
}

func (c *Conn) write(p packet) error {
	b, err := p.encode()
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	select {
	case <-c.done:
		return c.Err()
	default:
	}
	c.nc.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := c.nc.Write(b); err != nil {
		c.fail(err)
		return err
	}
	return nil
}

// register reserves a packet id and the channel its acknowledgement arrives on.
func (c *Conn) register() (uint16, chan packet, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return 0, nil, c.err
	}
	if len(c.waits) >= 1024 {
		return 0, nil, errors.New("mqtt: too many requests in flight")
	}
	for {
		c.nextID++
		if _, busy := c.waits[c.nextID]; c.nextID != 0 && !busy {
			break
		}
	}
	ch := make(chan packet, 1)
	c.waits[c.nextID] = ch
	return c.nextID, ch, nil
}

func (c *Conn) unregister(id uint16) {
	c.mu.Lock()
	delete(c.waits, id)
	c.mu.Unlock()
}

func (c *Conn) await(ctx context.Context, id uint16, ch chan packet) (packet, error) {
	defer c.unregister(id)
	select {
	case p := <-ch:
		return p, nil
	case <-c.done:
		return packet{}, c.Err()
	case <-ctx.Done():
		return packet{}, ctx.Err()
	}
}

// Publish sends m; QoS 1 waits for PUBACK (no retransmission: the session is clean, the caller republishes
// after a reconnect).
func (c *Conn) Publish(ctx context.Context, m Message) error {
	if !ValidTopic(m.Topic) || m.QoS > 1 || len(m.Topic)+len(m.Payload)+4 > MaxRemaining {
		return errors.New("mqtt: bad message")
	}
	m.Dup = false
	if m.QoS == 0 {
		return c.write(encodePublish(m, 0))
	}
	id, ch, err := c.register()
	if err != nil {
		return err
	}
	if err := c.write(encodePublish(m, id)); err != nil {
		c.unregister(id)
		return err
	}
	_, err = c.await(ctx, id, ch)
	return err
}

// Subscribe subscribes to subs and returns the granted QoS of each; a refused filter is an error.
func (c *Conn) Subscribe(ctx context.Context, subs ...Sub) ([]byte, error) {
	if len(subs) == 0 {
		return nil, errors.New("mqtt: nothing to subscribe to")
	}
	for _, s := range subs {
		if !ValidFilter(s.Filter) || s.QoS > 1 {
			return nil, fmt.Errorf("mqtt: bad filter %q", s.Filter)
		}
	}
	id, ch, err := c.register()
	if err != nil {
		return nil, err
	}
	if err := c.write(subscribePacket(id, subs)); err != nil {
		c.unregister(id)
		return nil, err
	}
	p, err := c.await(ctx, id, ch)
	if err != nil {
		return nil, err
	}
	codes := p.body[2:]
	if len(codes) != len(subs) {
		c.fail(ErrMalformed)
		return nil, ErrMalformed
	}
	for i, rc := range codes {
		if rc == 0x80 {
			return codes, fmt.Errorf("the broker refused the subscription to %s", subs[i].Filter)
		}
	}
	return codes, nil
}

func (c *Conn) readLoop() {
	for {
		p, err := readPacket(c.br, c.maxPacket)
		if err != nil {
			c.fail(err)
			return
		}
		c.pingOut.Store(false) // anything from the broker shows it is alive
		switch p.typ {
		case typePublish:
			m, id, err := decodePublish(p)
			if err != nil {
				c.fail(err)
				return
			}
			if m.QoS == 1 {
				if c.write(idPacket(typePuback, 0, id)) != nil {
					return
				}
			}
			select {
			case c.msgs <- m:
			default: // OnMessage is behind: drop rather than stall the keepalive
			}
		case typePuback, typeSuback, typeUnsuback:
			want := 2
			if p.typ == typeSuback {
				want = 3
			}
			if p.flags != 0 || len(p.body) < want || p.typ != typeSuback && len(p.body) != 2 {
				c.fail(ErrMalformed)
				return
			}
			id := binary.BigEndian.Uint16(p.body)
			c.mu.Lock()
			ch := c.waits[id]
			c.mu.Unlock()
			if ch != nil {
				select {
				case ch <- p:
				default:
				}
			}
		case typePingresp:
			if p.flags != 0 || len(p.body) != 0 {
				c.fail(ErrMalformed)
				return
			}
		default: // a second CONNACK, or something only a broker receives
			c.fail(ErrMalformed)
			return
		}
	}
}

// pinger sends PINGREQ every half keepalive; one left unanswered until the next fails the connection.
func (c *Conn) pinger() {
	t := time.NewTicker(c.keep / 2)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
			if c.pingOut.Swap(true) {
				c.fail(errKeepAlive)
				return
			}
			if c.write(packet{typ: typePingreq}) != nil {
				return
			}
		}
	}
}

func (c *Conn) dispatch() {
	for {
		select {
		case <-c.done:
			return
		case m := <-c.msgs:
			if c.onMsg != nil {
				c.onMsg(m)
			}
		}
	}
}

// Client keeps one connection up: it dials, calls OnConnect, and after a drop dials again with exponential
// back-off and jitter until Run's context ends.
type Client struct {
	opt Options

	mu   sync.Mutex
	conn *Conn
}

// NewClient checks o (URL, CA, credentials) without connecting.
func NewClient(o Options) (*Client, error) {
	if _, _, err := o.check(); err != nil {
		return nil, err
	}
	if o.MinBackoff <= 0 {
		o.MinBackoff = DefaultMinBackoff
	}
	if o.MaxBackoff < o.MinBackoff {
		o.MaxBackoff = max(DefaultMaxBackoff, o.MinBackoff)
	}
	return &Client{opt: o}, nil
}

// Conn is the current connection, or nil.
func (c *Client) Conn() *Conn {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn
}

// Publish publishes on the current connection.
func (c *Client) Publish(ctx context.Context, m Message) error {
	if cn := c.Conn(); cn != nil {
		return cn.Publish(ctx, m)
	}
	return ErrNotConnected
}

// Run connects and reconnects until ctx ends, then disconnects cleanly (no last will) and returns ctx.Err().
func (c *Client) Run(ctx context.Context) error {
	o := c.opt
	state := func(up bool, err error) {
		if o.OnState != nil {
			o.OnState(up, err)
		}
	}
	wait := o.MinBackoff
	for {
		cn, err := Dial(ctx, o)
		if ctx.Err() != nil {
			if cn != nil {
				cn.Close()
			}
			state(false, nil)
			return ctx.Err()
		}
		var up time.Time
		if err == nil {
			up = time.Now()
			c.mu.Lock()
			c.conn = cn
			c.mu.Unlock()
			state(true, nil)
			if o.OnConnect != nil {
				o.OnConnect(cn)
			}
			select {
			case <-ctx.Done():
			case <-cn.Done():
			}
			c.mu.Lock()
			c.conn = nil
			c.mu.Unlock()
			if ctx.Err() != nil {
				cn.Close()
				state(false, nil)
				return ctx.Err()
			}
			err = cn.Err()
			if time.Since(up) >= stableAfter {
				wait = o.MinBackoff
			}
		}
		var refused ConnackError
		if errors.As(err, &refused) && (refused == 4 || refused == 5) {
			wait = o.MaxBackoff // wrong credentials won't get better by hammering
		}
		state(false, err)
		select {
		case <-ctx.Done():
			state(false, nil)
			return ctx.Err()
		case <-time.After(Jitter(wait, rand.Int64N)):
		}
		wait = NextBackoff(wait, o.MinBackoff, o.MaxBackoff)
	}
}

// NextBackoff doubles d within [min, max].
func NextBackoff(d, lo, hi time.Duration) time.Duration {
	return clamp(2*d, lo, hi)
}

func clamp(d, lo, hi time.Duration) time.Duration { return min(max(d, lo), hi) }

// Jitter picks a wait in [d/2, d] ("equal jitter"), so many clients dropped at once don't return in step. rnd
// is rand.Int64N (n > 0).
func Jitter(d time.Duration, rnd func(n int64) int64) time.Duration {
	if d <= 1 {
		return d
	}
	half := d / 2
	return half + time.Duration(rnd(int64(d-half)+1))
}
