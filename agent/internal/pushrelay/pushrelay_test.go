// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hpke"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestBoxRoundTrip(t *testing.T) {
	phone, err := NewBoxKey()
	if err != nil {
		t.Fatal(err)
	}
	pt := []byte(`{"v":1,"k":"question","t":"Deploy now?"}`)
	const to, other = "addrOfPairA", "addrOfPairB"
	box, err := Seal(phone.PublicKey().Bytes(), KindAlert, to, pt)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Open(phone, KindAlert, to, box)
	if err != nil || !bytes.Equal(got, pt) {
		t.Fatalf("open: %v %q", err, got)
	}
	// every box has a fresh ephemeral key
	if again, _ := Seal(phone.PublicKey().Bytes(), KindAlert, to, pt); again == box {
		t.Fatal("two boxes of the same text are equal")
	}
	// relabelled (an alert passed off as a call), moved to another pair, tampered, for another key, or truncated:
	// refused
	if _, err := Open(phone, KindCall, to, box); err != ErrBox {
		t.Fatalf("relabelled: %v", err)
	}
	if _, err := Open(phone, KindAlert, other, box); err != ErrBox {
		t.Fatalf("other pair: %v", err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(box)
	raw[len(raw)-1] ^= 1
	if _, err := Open(phone, KindAlert, to, base64.RawURLEncoding.EncodeToString(raw)); err != ErrBox {
		t.Fatalf("tampered: %v", err)
	}
	otherKey, _ := NewBoxKey()
	if _, err := Open(otherKey, KindAlert, to, box); err != ErrBox {
		t.Fatalf("other key: %v", err)
	}
	for _, bad := range []string{"", "AQ", box[:20], "!!!"} {
		if _, err := Open(phone, KindAlert, to, bad); err != ErrBox {
			t.Fatalf("garbage %q: %v", bad, err)
		}
	}
	if _, err := Seal(phone.PublicKey().Bytes(), KindAlert, to, make([]byte, MaxPlain+1)); err != ErrTooLarge {
		t.Fatalf("too large: %v", err)
	}
	if _, err := Seal([]byte("short"), KindAlert, to, pt); err == nil {
		t.Fatal("a bad phone key was accepted")
	}
	big, _ := Seal(phone.PublicKey().Bytes(), KindAlert, to, make([]byte, MaxPlain))
	if len(big) != MaxBox() {
		t.Fatalf("MaxBox %d, a full box %d", MaxBox(), len(big))
	}
}

// TestBoxIsStandardHPKE opens a box with the library's single-shot HPKE API, the way CryptoKit's
// HPKE.Recipient(privateKey:ciphersuite:info:encapsulatedKey:) does on the phone: the format is plain RFC 9180.
func TestBoxIsStandardHPKE(t *testing.T) {
	phone, _ := NewBoxKey()
	box, _ := Seal(phone.PublicKey().Bytes(), KindUpdate, "pairAddr", []byte("hi"))
	raw, _ := base64.RawURLEncoding.DecodeString(box)
	k, _ := hpke.NewDHKEMPrivateKey(phone)
	r, err := hpke.NewRecipient(raw[1:33], k, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), []byte("orbit-push v1"))
	if err != nil {
		t.Fatal(err)
	}
	if pt, err := r.Open([]byte("update\npairAddr"), raw[33:]); err != nil || string(pt) != "hi" {
		t.Fatalf("%v %q", err, pt)
	}
	// RFC 9180 suite ids the Swift side must match: KEM 0x0020, KDF 0x0001, AEAD 0x0003
	if hpke.DHKEM(ecdh.X25519()).ID() != 0x0020 || hpke.HKDFSHA256().ID() != 0x0001 || hpke.ChaCha20Poly1305().ID() != 0x0003 {
		t.Fatal("suite ids changed")
	}
}

func TestSignVerify(t *testing.T) {
	key, _ := NewPairKey()
	pub := key.Public().(ed25519.PublicKey)
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"to":"x"}`)
	r := httptest.NewRequest("POST", "https://relay.example/v1/push", nil)
	Sign(r, key, body, now)
	if _, err := Verify(r, pub, body, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(r, pub, []byte(`{"to":"y"}`), now); err != ErrSignature {
		t.Fatalf("other body: %v", err)
	}
	if _, err := Verify(r, pub, body, now.Add(6*time.Minute)); err == nil {
		t.Fatal("stale request accepted")
	}
	other, _ := NewPairKey()
	if _, err := Verify(r, other.Public().(ed25519.PublicKey), body, now); err != ErrSignature {
		t.Fatalf("other key: %v", err)
	}
	r2 := httptest.NewRequest("DELETE", "https://relay.example/v1/push", nil) // same headers, other method
	r2.Header = r.Header.Clone()
	if _, err := Verify(r2, pub, body, now); err != ErrSignature {
		t.Fatalf("other method: %v", err)
	}
	// the address is a hash of the public key; a seed gives the same one
	if to := To(pub); len(to) != 22 || to != ToOfSeed(key.Seed()) || ToOfSeed([]byte("short")) != "" {
		t.Fatalf("to %q", to)
	}
}

// A fixed vector: the PC and the phone must derive the same address from the same key.
func TestToVector(t *testing.T) {
	seed, _ := hex.DecodeString("9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60") // RFC 8032 test 1 (public key d75a9801…511a)
	if got := ToOfSeed(seed); got != "If4x36FUomFia_hUBG_SJw" {
		t.Fatalf("to of the RFC 8032 key: %s", got)
	}
}

func TestMessageFits(t *testing.T) {
	m := Message{V: 1, Kind: "question", ID: "abc", PC: "pc1", Title: "Ship it?", Body: strings.Repeat("é<b>", 2000),
		Options: []string{"Yes", "No"}, Sent: 1}
	b, err := m.Marshal()
	if err != nil || len(b) != MaxPlain {
		t.Fatalf("%v %d", err, len(b))
	}
	var back Message
	if err := json.Unmarshal(b, &back); err != nil || !back.Cut || back.Title != "Ship it?" || !utf8.ValidString(back.Body) || len(back.Body) < 400 ||
		len(back.Options) != 2 {
		t.Fatalf("%v %+v", err, back)
	}
	short := Message{V: 1, Kind: "call", ID: "x", PC: "p", Title: "Hi"}
	if b, _ := short.Marshal(); strings.Contains(string(b), "cut") || len(b) != 512 {
		t.Fatalf("a short message was cut or not padded: %q", b)
	}
	long := Message{V: 1, Title: strings.Repeat("t", 4000)}
	if b, err := long.Marshal(); err != nil || len(b) > MaxPlain {
		t.Fatalf("long title: %v %d", err, len(b))
	}
}

func TestCheckRelay(t *testing.T) {
	if _, err := CheckRelay("http://127.0.0.1:9000", false); err == nil {
		t.Fatal("plain http to this machine without the developer switch")
	}
	for in, want := range map[string]string{
		"https://relay.orbit.dev/":  "https://relay.orbit.dev",
		" https://r.example:8443 ":  "https://r.example:8443",
		"http://127.0.0.1:9000":     "http://127.0.0.1:9000",
		"http://relay.example":      "",
		"ftp://relay.example":       "",
		"https://u:p@relay.example": "",
		"https://relay.example/?x":  "",
		"relay.example":             "",
	} {
		got, err := CheckRelay(in, true)
		if (want == "") != (err != nil) || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
}

func TestPadAndCollapse(t *testing.T) {
	for in, want := range map[int]int{0: 512, 512: 512, 513: 1024, 1024: 1024, 1025: MaxPlain, MaxPlain: MaxPlain, MaxPlain + 5: MaxPlain + 5} {
		b := Pad(bytes.Repeat([]byte("x"), in))
		if len(b) != want || (in < want && b[len(b)-1] != ' ') {
			t.Errorf("pad %d: %d", in, len(b))
		}
	}
	var m Message
	if b, _ := (Message{V: 1, Title: "hi"}).Marshal(); json.Unmarshal(b, &m) != nil || m.Title != "hi" {
		t.Fatal("padded JSON doesn't parse")
	}
	seed := bytes.Repeat([]byte{7}, 32)
	c := CollapseID(seed, "msg1")
	if len(c) != 16 || c != CollapseID(seed, "msg1") || c == CollapseID(seed, "msg2") ||
		c == CollapseID(bytes.Repeat([]byte{8}, 32), "msg1") || strings.Contains(c, "msg1") {
		t.Fatalf("collapse %q", c)
	}
}

func TestRetryable(t *testing.T) {
	for err, want := range map[error]bool{
		&Error{Status: 503}:                   true,
		&Error{Status: 429}:                   true,
		&Error{Status: 410}:                   false,
		&Error{Status: 422}:                   false,
		&net.OpError{Op: "dial", Err: io.EOF}: true,
		&net.OpError{Op: "read", Err: io.EOF}: false,
		&net.DNSError{Err: "no such host"}:    true,
		context.DeadlineExceeded:              false,
		nil:                                   false,
	} {
		if Retryable(err) != want {
			t.Errorf("%v: %v", err, !want)
		}
	}
}
