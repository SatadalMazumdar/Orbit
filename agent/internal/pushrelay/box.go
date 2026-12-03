// SPDX-License-Identifier: GPL-3.0-or-later

// Package pushrelay is the shared part of Orbit's iPhone push (docs/PROTOCOL.md 44, docs/spikes/IOS-PUSH.md): the
// end-to-end encryption of a push payload (box.go), the per-pair request signatures the relay checks (sign.go) and
// the client a PC (or a test standing in for the phone) uses to talk to an orbit-relay (client.go).
//
// The relay only ever sees an opaque "to" address, the APNs device token and ciphertext. The PC never sees the
// device token. Only the phone holds the key that opens the payload.
package pushrelay

import (
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

// Box format v1 (PROTOCOL 44.4): HPKE (RFC 9180) base mode, DHKEM(X25519, HKDF-SHA256), HKDF-SHA256,
// ChaCha20-Poly1305: the suite CryptoKit calls HPKE.Ciphersuite.Curve25519_SHA256_ChachaPoly.
//
//	box = base64url-nopad( 0x01 || enc (32 bytes) || ciphertext )
//
// info is BoxInfo. The AEAD's associated data is AAD(kind, to): the push kind ("alert", "call", "update") and the
// pair address it was sent from. The relay puts that address next to the ciphertext ("t"), so a push relabelled
// (an alert passed off as a call) or moved to another pair fails to open, and the phone knows which PC's pair sent
// it (it then checks the plaintext's "pc" matches that pair).
//
// The plaintext is padded with spaces to 512, 1024 or MaxPlain bytes (Pad) so the length shows only a size class;
// JSON parsers skip the trailing spaces, and the phone may strip them first.
const (
	BoxVersion = 0x01
	BoxInfo    = "orbit-push v1"
	encLen     = 32 // X25519 public key
	tagLen     = 16
	// MaxPlain is the largest plaintext a box carries: an alert's whole APNs payload must fit 4096 bytes, and the
	// box grows by 49 bytes plus a third (base64) on the way.
	MaxPlain = 2600
)

var (
	ErrBox      = errors.New("pushrelay: can't open the box")
	ErrTooLarge = fmt.Errorf("pushrelay: plaintext over %d bytes", MaxPlain)
)

func suite() (hpke.KEM, hpke.KDF, hpke.AEAD) {
	return hpke.DHKEM(ecdh.X25519()), hpke.HKDFSHA256(), hpke.ChaCha20Poly1305()
}

// AAD is the associated data of a box: kind "\n" to.
func AAD(kind, to string) []byte { return []byte(kind + "\n" + to) }

var padSizes = []int{512, 1024, MaxPlain}

// Pad appends spaces up to the next size class (512, 1024 or MaxPlain bytes); longer input is returned as it is.
func Pad(b []byte) []byte {
	for _, n := range padSizes {
		if len(b) <= n {
			out := make([]byte, n)
			copy(out, b)
			for i := len(b); i < n; i++ {
				out[i] = ' '
			}
			return out
		}
	}
	return b
}

// NewBoxKey makes the phone's key pair (in the app: CryptoKit's Curve25519.KeyAgreement.PrivateKey, kept in the
// keychain group the Notification Service Extension shares).
func NewBoxKey() (*ecdh.PrivateKey, error) { return ecdh.X25519().GenerateKey(rand.Reader) }

// Seal encrypts plaintext (pad it first) to the phone's X25519 public key (32 raw bytes) for a push of this kind
// from the pair address to.
func Seal(phonePub []byte, kind, to string, plaintext []byte) (string, error) {
	if len(plaintext) > MaxPlain {
		return "", ErrTooLarge
	}
	pub, err := ecdh.X25519().NewPublicKey(phonePub)
	if err != nil {
		return "", fmt.Errorf("pushrelay: bad phone key: %w", err)
	}
	_, kdf, aead := suite()
	pk, err := hpke.NewDHKEMPublicKey(pub)
	if err != nil {
		return "", err
	}
	enc, s, err := hpke.NewSender(pk, kdf, aead, []byte(BoxInfo))
	if err != nil {
		return "", err
	}
	ct, err := s.Seal(AAD(kind, to), plaintext)
	if err != nil {
		return "", err
	}
	out := make([]byte, 0, 1+len(enc)+len(ct))
	out = append(append(append(out, BoxVersion), enc...), ct...)
	return base64.RawURLEncoding.EncodeToString(out), nil
}

// Open decrypts a box with the phone's private key. It is what the Notification Service Extension does in Swift;
// in Go it serves the tests and documents the format.
func Open(priv *ecdh.PrivateKey, kind, to, box string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(box)
	if err != nil || len(raw) < 1+encLen+tagLen || raw[0] != BoxVersion {
		return nil, ErrBox
	}
	_, kdf, aead := suite()
	k, err := hpke.NewDHKEMPrivateKey(priv)
	if err != nil {
		return nil, err
	}
	r, err := hpke.NewRecipient(raw[1:1+encLen], k, kdf, aead, []byte(BoxInfo))
	if err != nil {
		return nil, ErrBox
	}
	pt, err := r.Open(AAD(kind, to), raw[1+encLen:])
	if err != nil {
		return nil, ErrBox
	}
	return pt, nil
}

// MaxBox is the longest box string Seal makes (the relay refuses longer ones).
func MaxBox() int { return base64.RawURLEncoding.EncodedLen(1 + encLen + MaxPlain + tagLen) }
