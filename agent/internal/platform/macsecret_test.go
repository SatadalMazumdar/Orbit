// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bytes"
	"testing"
)

func TestSealSecretRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	plain := []byte("a pairing token")
	a, err := sealSecret(key, plain)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := sealSecret(key, plain)
	if !isSealedSecret(a) || string(a[:4]) != "OMK1" {
		t.Fatalf("no OMK1 prefix: %q", a[:4])
	}
	if len(a) != 4+12+len(plain)+16 {
		t.Fatalf("len %d", len(a))
	}
	if bytes.Equal(a, b) {
		t.Fatal("same nonce twice")
	}
	if bytes.Contains(a, plain) {
		t.Fatal("plaintext visible")
	}
	got, err := openSecret(key, a)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("open: %q %v", got, err)
	}
}

func TestOpenSecretRejects(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	sealed, _ := sealSecret(key, []byte("secret"))
	other := bytes.Repeat([]byte{2}, 32)
	if _, err := openSecret(other, sealed); err == nil {
		t.Error("opened with another key")
	}
	bad := append([]byte(nil), sealed...)
	bad[len(bad)-1] ^= 1
	if _, err := openSecret(key, bad); err == nil {
		t.Error("opened tampered data")
	}
	if _, err := openSecret(key, sealed[:20]); err == nil {
		t.Error("opened truncated data")
	}
	if _, err := openSecret(key[:16], sealed); err == nil {
		t.Error("accepted a short key")
	}
	// The prefix is authenticated: a different version tag doesn't open.
	v2 := append([]byte("OMK2"), sealed[4:]...)
	if _, err := openSecret(key, v2); err == nil {
		t.Error("opened with another prefix")
	}
}

func TestSealedSecretDetection(t *testing.T) {
	for _, legacy := range [][]byte{nil, []byte("OMK"), []byte("x7Hk-token"), {0x30, 0x81, 0x87}} {
		if isSealedSecret(legacy) {
			t.Errorf("%q taken for a sealed secret", legacy)
		}
	}
}
