// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// The format of secrets the Mac app protects (keychain_darwin.go), kept free of macOS calls so it is tested on
// every OS:
//
//	"OMK1" | 12-byte nonce | AES-256-GCM ciphertext and tag ("OMK1" is the additional data)
//
// The 32-byte key lives in the user's login Keychain. Bytes without the prefix are what Mac builds before it
// stored in plain; they are returned as they are so existing installs keep their pairings and home network key.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

const secretMagic = "OMK1"

// isSealedSecret reports whether data is in the "OMK1" format (else it is a plain secret from an older build).
func isSealedSecret(data []byte) bool {
	return len(data) >= len(secretMagic) && string(data[:len(secretMagic)]) == secretMagic
}

func secretAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("secret key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// sealSecret encrypts plain with key into the "OMK1" format (a fresh random nonce each time).
func sealSecret(key, plain []byte) ([]byte, error) {
	aead, err := secretAEAD(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(secretMagic)+aead.NonceSize(), len(secretMagic)+aead.NonceSize()+len(plain)+aead.Overhead())
	copy(out, secretMagic)
	if _, err := rand.Read(out[len(secretMagic):]); err != nil {
		return nil, err
	}
	return aead.Seal(out, out[len(secretMagic):], plain, []byte(secretMagic)), nil
}

// openSecret decrypts what sealSecret returned; an error when data was changed or key is another one.
func openSecret(key, data []byte) ([]byte, error) {
	if !isSealedSecret(data) {
		return nil, errors.New("not a protected secret")
	}
	aead, err := secretAEAD(key)
	if err != nil {
		return nil, err
	}
	body := data[len(secretMagic):]
	if len(body) < aead.NonceSize()+aead.Overhead() {
		return nil, errors.New("protected secret is truncated")
	}
	plain, err := aead.Open(nil, body[:aead.NonceSize()], body[aead.NonceSize():], []byte(secretMagic))
	if err != nil {
		return nil, errors.New("protected secret can't be decrypted (changed, or another Keychain key)")
	}
	return plain, nil
}
