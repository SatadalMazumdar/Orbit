// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Push kinds (PROTOCOL 44.2).
const (
	KindAlert  = "alert"  // a visible notification, decrypted by the Notification Service Extension
	KindCall   = "call"   // a PushKit VoIP push: the app must show it as a CallKit call
	KindUpdate = "update" // a Live Activity update
)

// Registration is what the phone stores on the relay under one pair key (PUT /v1/devices).
type Registration struct {
	Key           string `json:"key"`                     // base64url Ed25519 public key of the pair
	Env           string `json:"env"`                     // "production" | "sandbox" (debug builds)
	Token         string `json:"token"`                   // APNs device token, hex
	VoIPToken     string `json:"voipToken,omitempty"`     // PushKit token, hex
	ActivityToken string `json:"activityToken,omitempty"` // a Live Activity's push token, hex
}

// PushRequest is POST /v1/push.
type PushRequest struct {
	To       string `json:"to"`
	Kind     string `json:"kind"`               // alert | call | update
	Priority string `json:"priority,omitempty"` // high (default) | normal
	Box      string `json:"ciphertext"`         // Seal's output
	Collapse string `json:"collapse,omitempty"` // up to 64 bytes: a later push with the same value replaces the shown one
	TTL      int    `json:"ttl,omitempty"`      // seconds APNs keeps trying (0 = the relay's default for the kind)
}

// PushResult is the relay's answer to a push.
type PushResult struct {
	Sent string `json:"sent"` // the push type APNs got: alert | voip | liveactivity
	ID   string `json:"id,omitempty"`
}

// Error is a relay's refusal.
type Error struct {
	Status     int
	Msg        string
	RetryAfter time.Duration
}

func (e *Error) Error() string { return fmt.Sprintf("relay: %d %s", e.Status, e.Msg) }

// Gone reports whether err means the pair is no longer registered (or APNs dropped the phone's token): stop
// pushing to it until the phone registers again.
func Gone(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Status == http.StatusGone || e.Status == http.StatusNotFound)
}

// Retryable reports whether sending again can't deliver a push twice and may work: the relay answered 429 or 5xx
// (it didn't hand the push to APNs), or the connection to it never opened. A timeout after the request was sent is
// not retryable: the push may have gone out.
func Retryable(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Status >= 500 || e.Status == http.StatusTooManyRequests
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return true
	}
	var dns *net.DNSError
	return errors.As(err, &dns)
}

// CheckRelay accepts an https relay URL; with localHTTP also plain http to this machine (a relay under test or one
// run locally, behind a developer switch).
func CheckRelay(raw string, localHTTP bool) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("relay must be an https:// URL")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if h := u.Hostname(); !localHTTP || h != "127.0.0.1" && h != "localhost" && h != "::1" {
			return "", errors.New("relay must be an https:// URL")
		}
	default:
		return "", errors.New("relay must be an https:// URL")
	}
	return u.String(), nil
}

// Client talks to a relay. The zero value works (a 15 s timeout, time.Now).
type Client struct {
	HTTP *http.Client
	Now  func() time.Time
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

var defaultHTTP = &http.Client{Timeout: 15 * time.Second}

func (c *Client) do(ctx context.Context, method, relay, path string, key ed25519.PrivateKey, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, relay+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	Sign(req, key, body, c.now())
	hc := c.HTTP
	if hc == nil {
		hc = defaultHTTP
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		re := &Error{Status: resp.StatusCode, Msg: e.Error}
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			re.RetryAfter = time.Duration(s) * time.Second
		}
		return re
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// Register stores (or replaces) the phone's tokens under key's address and returns that address. The phone does
// this; the Go version serves tests and self-hosters checking a relay.
func (c *Client) Register(ctx context.Context, relay string, key ed25519.PrivateKey, reg Registration) (string, error) {
	reg.Key = base64.RawURLEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
	var out struct {
		To string `json:"to"`
	}
	if err := c.do(ctx, http.MethodPut, relay, "/v1/devices", key, reg, &out); err != nil {
		return "", err
	}
	return out.To, nil
}

// Unregister removes key's address from the relay.
func (c *Client) Unregister(ctx context.Context, relay string, key ed25519.PrivateKey) error {
	return c.do(ctx, http.MethodDelete, relay, "/v1/devices/"+To(key.Public().(ed25519.PublicKey)), key, nil, nil)
}

// Push sends one push through the relay; p.To is filled in from key.
func (c *Client) Push(ctx context.Context, relay string, key ed25519.PrivateKey, p PushRequest) (PushResult, error) {
	p.To = To(key.Public().(ed25519.PublicKey))
	var out PushResult
	err := c.do(ctx, http.MethodPost, relay, "/v1/push", key, p, &out)
	return out, err
}
