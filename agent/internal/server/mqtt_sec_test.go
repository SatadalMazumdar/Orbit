// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"orbit/internal/mqtt/mqtttest"
)

// A changed broker host doesn't get the saved password: it has to be entered again (Save and Test alike).
func TestMQTTHostChangeNeedsPassword(t *testing.T) {
	e := newEnv(t, nil)
	if w := e.req("PUT", "/api/mqtt", local, "session", `{"url":"mqtt://ha.local","username":"orbit","password":"hunter22"}`); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"/api/mqtt", "/api/mqtt/test"} {
		method := "PUT"
		if strings.HasSuffix(path, "/test") {
			method = "POST"
		}
		if w := e.req(method, path, local, "session", `{"url":"mqtt://evil.example"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "password again") {
			t.Errorf("%s new host, saved password: %d %s", path, w.Code, w.Body)
		}
	}
	if got := e.cfg.Get().MQTT.URL; got != "mqtt://ha.local" {
		t.Fatalf("url changed to %q", got)
	}
	// the same broker written differently (case, default port): fine; another port or scheme: the password again
	if w := e.req("PUT", "/api/mqtt", local, "session", `{"url":"mqtt://HA.local:1883"}`); w.Code != 200 {
		t.Errorf("same broker: %d %s", w.Code, w.Body)
	}
	for _, u := range []string{"mqtt://ha.local:1884", "mqtts://ha.local"} {
		if w := e.req("PUT", "/api/mqtt", local, "session", `{"url":"`+u+`"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "password again") {
			t.Errorf("%s, saved password: %d %s", u, w.Code, w.Body)
		}
	}
	if w := e.req("PUT", "/api/mqtt", local, "session", `{"url":"mqtt://broker.lan","password":"other"}`); w.Code != 200 {
		t.Errorf("new host with password: %d %s", w.Code, w.Body)
	}
	if w := e.req("PUT", "/api/mqtt", local, "session", `{"username":"","password":""}`); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := e.req("PUT", "/api/mqtt", local, "session", `{"url":"mqtt://anything.lan"}`); w.Code != 200 {
		t.Errorf("no saved password: %d %s", w.Code, w.Body)
	}
}

// A saved password given over TLS isn't sent in clear text to the same host: mqtts → mqtt needs it again.
// mqtt:// has no encryption: the settings refuse it for a public address (password and commands would cross the
// internet in the clear) and keep it for this PC, private networks and the tailnet. mqtts:// goes anywhere.
func TestMQTTPlainOnlyOnPrivateNetworks(t *testing.T) {
	e := newEnv(t, nil)
	for _, u := range []string{"mqtt://8.8.8.8", "mqtt://[2001:db8::1]:1883"} {
		w := e.req("PUT", "/api/mqtt", local, "session", `{"url":"`+u+`","username":"orbit","password":"hunter22"}`)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "mqtts://") {
			t.Errorf("%s: %d %s", u, w.Code, w.Body)
		}
	}
	if got := e.cfg.Get().MQTT.URL; got != "" {
		t.Fatalf("a refused address was saved: %q", got)
	}
	for _, u := range []string{"mqtt://192.168.1.10", "mqtt://100.100.1.2:1883", "mqtt://127.0.0.1", "mqtts://8.8.8.8"} {
		if w := e.req("PUT", "/api/mqtt", local, "session", `{"url":"`+u+`","username":"orbit","password":"hunter22"}`); w.Code != 200 {
			t.Errorf("%s: %d %s", u, w.Code, w.Body)
		}
	}
}

func TestMQTTTLSDowngradeNeedsPassword(t *testing.T) {
	e := newEnv(t, nil)
	if w := e.req("PUT", "/api/mqtt", local, "session", `{"url":"mqtts://ha.local","username":"orbit","password":"hunter22"}`); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"/api/mqtt", "/api/mqtt/test"} {
		method := "PUT"
		if strings.HasSuffix(path, "/test") {
			method = "POST"
		}
		if w := e.req(method, path, local, "session", `{"url":"mqtt://ha.local"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "password again") {
			t.Errorf("%s TLS dropped, saved password: %d %s", path, w.Code, w.Body)
		}
	}
	if w := e.req("PUT", "/api/mqtt", local, "session", `{"url":"mqtts://ha.local:8884"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "password again") {
		t.Errorf("another port over TLS: %d %s", w.Code, w.Body)
	}
	// a new CA for an mqtts:// broker could vouch for another server: the password again, unless given with it
	ca, _ := json.Marshal(map[string]string{"ca": testCAPEM(t)})
	for _, path := range []string{"/api/mqtt", "/api/mqtt/test"} {
		method := "PUT"
		if strings.HasSuffix(path, "/test") {
			method = "POST"
		}
		if w := e.req(method, path, local, "session", string(ca)); w.Code != 400 || !strings.Contains(w.Body.String(), "password again") {
			t.Errorf("%s new CA, saved password: %d %s", path, w.Code, w.Body)
		}
	}
	if e.cfg.Get().MQTT.CA != "" {
		t.Fatal("CA saved without the password")
	}
	withPass, _ := json.Marshal(map[string]string{"ca": testCAPEM(t), "password": "hunter22"})
	if w := e.req("PUT", "/api/mqtt", local, "session", string(withPass)); w.Code != 200 {
		t.Errorf("new CA with the password: %d %s", w.Code, w.Body)
	}
	if w := e.req("PUT", "/api/mqtt", local, "session", `{"url":"mqtt://ha.local","password":"hunter22","ca":""}`); w.Code != 200 {
		t.Errorf("TLS dropped with the password given: %d %s", w.Code, w.Body)
	}
}

// Sticky entities go once their device is no longer known.
func TestMQTTStickyPruned(t *testing.T) {
	g := goos
	t.Cleanup(func() { goos = g })
	goos = "windows"
	e := newEnv(t, nil)
	startBridge(t, e, false)
	br := e.srv.mqttBridge()
	br.mu.Lock()
	br.sticky["gone1/battery"] = true
	br.mu.Unlock()
	select {
	case br.kick <- struct{}{}:
	default:
	}
	mqtttest.WaitFor(t, "pruned", func() bool {
		br.mu.Lock()
		defer br.mu.Unlock()
		return !br.sticky["gone1/battery"] && br.sticky["self1/online"]
	})
}

// testCAPEM is a fresh self-signed CA certificate (PEM).
func testCAPEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}
