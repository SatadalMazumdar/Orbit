// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"time"
)

// Request signatures (PROTOCOL 44.3). Every pair (one PC, one iPhone) has its own Ed25519 key. The phone makes it,
// registers its public half on the relay and gives the seed to that PC over the paired Tailscale link. The relay
// address of the pair is derived from the public key, so only the key's holder can register, change or remove it:
//
//	to  = base64url-nopad( SHA-256(public key)[:16] )
//	msg = "orbit-relay v1\n" METHOD "\n" PATH "\n" UNIX-SECONDS "\n" NONCE "\n" hex(SHA-256(body))
//	X-Orbit-Time: UNIX-SECONDS   X-Orbit-Nonce: NONCE (16 random bytes, base64url-nopad)
//	X-Orbit-Signature: base64url-nopad( Ed25519(seed, msg) )
//
// The relay remembers signatures for twice SignSkew and refuses one it has seen (a replay).
const (
	HeaderTime  = "X-Orbit-Time"
	HeaderSig   = "X-Orbit-Signature"
	HeaderNonce = "X-Orbit-Nonce"
	SignSkew    = 5 * time.Minute // the relay accepts a request this far from its own clock
	sigPrefix   = "orbit-relay v1\n"
)

var ErrSignature = errors.New("pushrelay: bad signature")

// NewPairKey makes a pair's signing key (the 32-byte seed is what the PC stores).
func NewPairKey() (ed25519.PrivateKey, error) {
	_, priv, err := ed25519.GenerateKey(nil)
	return priv, err
}

// To is the relay address of a pair's public key.
func To(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return base64.RawURLEncoding.EncodeToString(h[:16])
}

// ToOfSeed is the relay address of the key a seed makes ("" for a seed that isn't 32 bytes).
func ToOfSeed(seed []byte) string {
	if len(seed) != ed25519.SeedSize {
		return ""
	}
	return To(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey))
}

func signedMessage(method, path string, ts int64, nonce string, body []byte) []byte {
	h := sha256.Sum256(body)
	return []byte(sigPrefix + method + "\n" + path + "\n" + strconv.FormatInt(ts, 10) + "\n" + nonce + "\n" +
		hex.EncodeToString(h[:]))
}

// Sign adds the time and signature headers to r (whose body is body).
func Sign(r *http.Request, key ed25519.PrivateKey, body []byte, now time.Time) {
	ts := now.Unix()
	n := make([]byte, 16)
	rand.Read(n)
	nonce := base64.RawURLEncoding.EncodeToString(n)
	sig := ed25519.Sign(key, signedMessage(r.Method, r.URL.EscapedPath(), ts, nonce, body))
	r.Header.Set(HeaderTime, strconv.FormatInt(ts, 10))
	r.Header.Set(HeaderNonce, nonce)
	r.Header.Set(HeaderSig, base64.RawURLEncoding.EncodeToString(sig))
}

// SignedAt is the time a request says it was signed (zero when it has none).
func SignedAt(r *http.Request) time.Time {
	ts, err := strconv.ParseInt(r.Header.Get(HeaderTime), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(ts, 0)
}

// Verify checks r's signature against pub and that its time is within SignSkew of now. It returns the raw
// signature (the relay remembers it to refuse a replay).
func Verify(r *http.Request, pub ed25519.PublicKey, body []byte, now time.Time) ([]byte, error) {
	if len(pub) != ed25519.PublicKeySize {
		return nil, ErrSignature
	}
	ts, err := strconv.ParseInt(r.Header.Get(HeaderTime), 10, 64)
	if err != nil {
		return nil, ErrSignature
	}
	if d := now.Sub(time.Unix(ts, 0)); d > SignSkew || d < -SignSkew {
		return nil, errors.New("pushrelay: request time is off by more than 5 minutes")
	}
	nonce := r.Header.Get(HeaderNonce)
	sig, err := base64.RawURLEncoding.DecodeString(r.Header.Get(HeaderSig))
	if err != nil || len(sig) != ed25519.SignatureSize || len(nonce) < 16 || len(nonce) > 64 {
		return nil, ErrSignature
	}
	if !ed25519.Verify(pub, signedMessage(r.Method, r.URL.EscapedPath(), ts, nonce, body), sig) {
		return nil, ErrSignature
	}
	return sig, nil
}
