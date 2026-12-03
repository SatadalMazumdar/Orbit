// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"sync"
	"time"
)

// Notification is one request to APNs (Apple: "Sending notification requests to APNs").
type Notification struct {
	Token      string // hex device token
	Topic      string // bundle id, + ".voip" or ".push-type.liveactivity"
	PushType   string // alert | voip | liveactivity
	Priority   int    // 10 now, 5 when convenient for the phone
	Expiration int64  // unix seconds; 0 = deliver once or never
	CollapseID string
	Sandbox    bool
	Payload    []byte
}

// Result is APNs' answer.
type Result struct {
	Status    int
	Reason    string // e.g. BadDeviceToken, Unregistered
	ID        string // apns-id
	Timestamp int64  // 410: when the token stopped being valid (ms)
}

// Sender delivers to APNs; the relay's tests use a fake one or the real client against a fake APNs server.
type Sender interface {
	Send(ctx context.Context, n Notification) (Result, error)
}

const (
	apnsProd    = "https://api.push.apple.com"
	apnsSandbox = "https://api.sandbox.push.apple.com"
	jwtRefresh  = 40 * time.Minute // Apple: refresh no more than every 20 and no less than every 60 minutes
)

// APNs is a token-based (.p8, ES256 JWT) HTTP/2 client.
type APNs struct {
	TeamID, KeyID string
	Key           *ecdsa.PrivateKey
	Client        *http.Client
	Prod, Sandbox string // base URLs (tests point both at a fake server)
	Now           func() time.Time

	mu    sync.Mutex
	jwt   string
	jwtAt time.Time
}

// NewAPNs makes a client that speaks HTTP/2 only, as APNs requires.
func NewAPNs(teamID, keyID string, key *ecdsa.PrivateKey) *APNs {
	tr := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, ForceAttemptHTTP2: true,
		IdleConnTimeout: 10 * time.Minute}
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetHTTP2(true)
	return &APNs{TeamID: teamID, KeyID: keyID, Key: key, Client: &http.Client{Transport: tr, Timeout: 20 * time.Second},
		Prod: apnsProd, Sandbox: apnsSandbox}
}

// CheckKeyFile refuses an APNs key that other users can read (on Unix; Windows has no such mode bits).
func CheckKeyFile(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s can be read by other users (mode %v): chmod 600 %s", path, fi.Mode().Perm(), path)
	}
	return nil
}

// LoadP8 reads an APNs auth key (AuthKey_XXXXXXXXXX.p8: PKCS#8, P-256).
func LoadP8(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	b, _ := pem.Decode(pemBytes)
	if b == nil {
		return nil, errors.New("not a PEM file")
	}
	k, err := x509.ParsePKCS8PrivateKey(b.Bytes)
	if err != nil {
		return nil, err
	}
	ek, ok := k.(*ecdsa.PrivateKey)
	if !ok || ek.Curve.Params().Name != "P-256" {
		return nil, errors.New("not a P-256 key")
	}
	return ek, nil
}

func (a *APNs) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// token returns the provider JWT, making a new one when it is old or when it is still rejected (APNs said that
// token expired). Many requests that fail together with the same token make one new token, not one each: APNs
// answers 429 TooManyProviderTokenUpdates to tokens renewed too often.
func (a *APNs) token(rejected string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if a.jwt != "" && (rejected == "" || a.jwt != rejected) && now.Sub(a.jwtAt) < jwtRefresh {
		return a.jwt, nil
	}
	enc := base64.RawURLEncoding
	h, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": a.KeyID})
	c, _ := json.Marshal(map[string]any{"iss": a.TeamID, "iat": now.Unix()})
	signing := enc.EncodeToString(h) + "." + enc.EncodeToString(c)
	sum := sha256.Sum256([]byte(signing))
	der, err := ecdsa.SignASN1(rand.Reader, a.Key, sum[:])
	if err != nil {
		return "", err
	}
	var rs struct{ R, S *big.Int }
	if _, err := asn1.Unmarshal(der, &rs); err != nil {
		return "", err
	}
	sig := make([]byte, 64) // JWS wants R || S, 32 bytes each
	rs.R.FillBytes(sig[:32])
	rs.S.FillBytes(sig[32:])
	a.jwt, a.jwtAt = signing+"."+enc.EncodeToString(sig), now
	return a.jwt, nil
}

// Send posts n; an expired provider token is renewed and the request tried once more.
func (a *APNs) Send(ctx context.Context, n Notification) (Result, error) {
	jwt, err := a.token("")
	if err != nil {
		return Result{}, err
	}
	res, err := a.send(ctx, n, jwt)
	if err == nil && res.Status == http.StatusForbidden && res.Reason == "ExpiredProviderToken" {
		if jwt, err = a.token(jwt); err != nil {
			return Result{}, err
		}
		res, err = a.send(ctx, n, jwt)
	}
	return res, err
}

func (a *APNs) send(ctx context.Context, n Notification, jwt string) (Result, error) {
	base := a.Prod
	if n.Sandbox {
		base = a.Sandbox
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/3/device/"+n.Token, bytes.NewReader(n.Payload))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("authorization", "bearer "+jwt)
	req.Header.Set("apns-topic", n.Topic)
	req.Header.Set("apns-push-type", n.PushType)
	req.Header.Set("apns-priority", strconv.Itoa(n.Priority))
	req.Header.Set("apns-expiration", strconv.FormatInt(n.Expiration, 10))
	if n.CollapseID != "" {
		req.Header.Set("apns-collapse-id", n.CollapseID)
	}
	req.Header.Set("content-type", "application/json")
	resp, err := a.Client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	res := Result{Status: resp.StatusCode, ID: resp.Header.Get("apns-id")}
	if resp.StatusCode != http.StatusOK {
		var body struct {
			Reason    string `json:"reason"`
			Timestamp int64  `json:"timestamp"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		_ = json.Unmarshal(b, &body)
		res.Reason, res.Timestamp = body.Reason, body.Timestamp
	}
	return res, nil
}

// LogSender stands in for APNs while a relay is set up without an Apple key (-dry-run): it logs that a push
// would go out (never its content) and answers 200.
type LogSender struct{}

func (LogSender) Send(_ context.Context, n Notification) (Result, error) {
	log.Printf("dry run: %s push, priority %d, %d bytes, token %s…", n.PushType, n.Priority, len(n.Payload), short(n.Token))
	return Result{Status: http.StatusOK, ID: fmt.Sprintf("dry-%d", time.Now().UnixNano())}, nil
}

func short(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}
