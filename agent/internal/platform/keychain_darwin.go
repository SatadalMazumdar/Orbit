// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// Secrets on macOS (pairing tokens for other PCs, the home network TLS key): AES-256-GCM in Go (macsecret.go) with
// a random 32-byte key kept in the user's login Keychain as a generic password (service "dev.orbit.mac", account
// "secret-key", accessible after first unlock, this device only: never synced to iCloud). The Mac counterpart of
// DPAPI: the files alone are useless to another user or on another Mac.
//
// The key is read once per run and then kept in memory. A Keychain that can't be reached (locked, no UI session,
// access denied) is an error: nothing is ever stored in plain. A new key is only made when there is none, never
// because reading the existing one failed. macOS may ask once whether Orbit may use its Keychain item, e.g. after
// an update of an ad-hoc-signed build; the call blocks until the user answers.

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"sync"
	"testing"
	"unsafe"

	"orbit/internal/cocoa"
)

const (
	keychainService = "dev.orbit.mac"
	keychainAccount = "secret-key"

	errSecItemNotFound  = -25300
	errSecDuplicateItem = -25299
	errSecParam         = -50
)

var errNoKeychainKey = errors.New("keychain: Orbit's key for stored secrets is missing")

var keychain struct {
	sync.Mutex
	key []byte // cached after the first successful read or add

	once         sync.Once
	ok           bool
	add          func(attrs ID, result unsafe.Pointer) int32
	copyMatching func(query ID, result *uintptr) int32
	errMessage   func(status int32, reserved uintptr) uintptr
	cfRelease    func(uintptr)
	c            map[string]ID // Security constants (CFStringRef, never nil once ok)
}

func keychainInit() bool {
	keychain.once.Do(func() {
		if cocoa.Load("Security") == 0 || !cocoa.Func(&keychain.add, "Security", "SecItemAdd") ||
			!cocoa.Func(&keychain.copyMatching, "Security", "SecItemCopyMatching") ||
			!cocoa.Func(&keychain.cfRelease, "CoreFoundation", "CFRelease") {
			return
		}
		if !cocoa.Func(&keychain.errMessage, "Security", "SecCopyErrorMessageString") {
			keychain.errMessage = nil
		}
		keychain.c = map[string]ID{}
		for _, n := range []string{"kSecClass", "kSecClassGenericPassword", "kSecAttrService", "kSecAttrAccount",
			"kSecAttrLabel", "kSecAttrAccessible", "kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly",
			"kSecReturnData", "kSecMatchLimit", "kSecMatchLimitOne", "kSecValueData"} {
			v := cocoa.StringConst("Security", n)
			if v == 0 {
				log.Printf("keychain: %s missing", n)
				return
			}
			keychain.c[n] = v
		}
		keychain.ok = true
	})
	return keychain.ok
}

// secStatus turns an OSStatus into an error with macOS's own text.
func secStatus(what string, status int32) error {
	msg := ""
	if keychain.errMessage != nil {
		if s := keychain.errMessage(status, 0); s != 0 { // Copy rule: release
			msg = cocoa.GoString(ID(s))
			keychain.cfRelease(s)
		}
	}
	if msg == "" {
		msg = "error"
	}
	return fmt.Errorf("keychain %s: %s (%d)", what, msg, status)
}

// nsDict is an autoreleased NSDictionary (toll-free bridged to CFDictionaryRef) of key, value pairs; none may be nil.
func nsDict(kv ...ID) ID {
	keys, vals := make([]ID, 0, len(kv)/2), make([]ID, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i] == 0 || kv[i+1] == 0 {
			return 0
		}
		keys, vals = append(keys, kv[i]), append(vals, kv[i+1])
	}
	return cocoa.Send(cocoa.Class("NSDictionary"), "dictionaryWithObjects:forKeys:count:",
		unsafe.Pointer(&vals[0]), unsafe.Pointer(&keys[0]), uint64(len(keys)))
}

func keychainItem() []ID {
	c := keychain.c
	return []ID{c["kSecClass"], c["kSecClassGenericPassword"],
		c["kSecAttrService"], cocoa.String(keychainService),
		c["kSecAttrAccount"], cocoa.String(keychainAccount)}
}

// keychainRead returns the stored key, errNoKeychainKey when there is none. Call inside cocoa.Pool.
func keychainRead() ([]byte, error) {
	c := keychain.c
	q := nsDict(append(keychainItem(),
		c["kSecReturnData"], cocoa.Send(cocoa.Class("NSNumber"), "numberWithBool:", true),
		c["kSecMatchLimit"], c["kSecMatchLimitOne"])...)
	if q == 0 {
		return nil, errors.New("keychain: can't build the query")
	}
	var data uintptr
	status := keychain.copyMatching(q, &data)
	if status == errSecItemNotFound {
		return nil, errNoKeychainKey
	}
	if status != 0 {
		return nil, secStatus("read", status)
	}
	if data == 0 {
		return nil, errors.New("keychain read: no data")
	}
	key := cocoa.Bytes(ID(data)) // CFDataRef ≡ NSData
	keychain.cfRelease(data)     // Copy rule
	if len(key) != 32 {
		return nil, fmt.Errorf("keychain: the stored key has %d bytes, not 32", len(key))
	}
	return key, nil
}

// keychainAdd stores a new random key (or returns the one another Orbit just stored). Call inside cocoa.Pool.
func keychainAdd() ([]byte, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	c := keychain.c
	attrs := append(keychainItem(),
		c["kSecAttrLabel"], cocoa.String("Orbit"),
		c["kSecValueData"], cocoa.Data(key))
	status := keychain.add(nsDict(append(attrs,
		c["kSecAttrAccessible"], c["kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly"])...), nil)
	if status == errSecParam {
		// The login (file-based) keychain doesn't sync to iCloud anyway; retry without the accessibility class
		// in case this macOS refuses it there.
		log.Printf("keychain: accessibility class refused, adding without it")
		status = keychain.add(nsDict(attrs...), nil)
	}
	switch status {
	case 0:
		return key, nil
	case errSecDuplicateItem:
		return keychainRead()
	}
	return nil, secStatus("add", status)
}

// keychainKey is the secret key, read once per run; create makes one when the Keychain has none.
func keychainKey(create bool) ([]byte, error) {
	keychain.Lock()
	defer keychain.Unlock()
	if keychain.key != nil {
		return keychain.key, nil
	}
	if testing.Testing() { // a test binary never touches the login Keychain: macOS would prompt and the test would hang
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		keychain.key = key
		return key, nil
	}
	if !keychainInit() {
		return nil, errors.New("keychain: Security framework unavailable")
	}
	var key []byte
	var err error
	cocoa.Pool(func() {
		key, err = keychainRead()
		if errors.Is(err, errNoKeychainKey) && create {
			key, err = keychainAdd()
		}
	})
	if err != nil {
		return nil, err
	}
	keychain.key = key
	return key, nil
}

// ProtectSecret encrypts data with Orbit's Keychain key ("OMK1" format). An error when the Keychain can't be used:
// callers then don't store the secret at all (pairing fails with the message, the home network stays off).
func ProtectSecret(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("nothing to protect")
	}
	key, err := keychainKey(true)
	if err != nil {
		return nil, err
	}
	return sealSecret(key, data)
}

// UnprotectSecret decrypts what ProtectSecret returned. Data without the "OMK1" prefix was stored in plain by an
// older Mac build and is returned as it is (without touching the Keychain).
func UnprotectSecret(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("nothing to unprotect")
	}
	if !isSealedSecret(data) {
		return append([]byte(nil), data...), nil
	}
	key, err := keychainKey(false)
	if err != nil {
		return nil, err
	}
	return openSecret(key, data)
}
