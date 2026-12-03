// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/platform"
	"orbit/internal/registry"
)

// A bridged port must not let in a local connection whose owner the same-user check can't establish (on Windows,
// opening another user's process fails): only "unsupported" platforms fall back to accepting.
func TestBridgeRefusesUnplacedLocalPeer(t *testing.T) {
	var hits atomic.Int32
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, "secret")
	}))
	t.Cleanup(app.Close)
	_, aps, _ := net.SplitHostPort(app.Listener.Addr().String())
	appPort, _ := strconv.Atoi(aps)

	var mode atomic.Int32 // 0 = same user, 1 = check failed, 2 = unsupported
	a, b, id := twoPCs(t, func(o *Options, _ *registry.Options) {
		o.SameUser = func(_, _ netip.AddrPort) (bool, error) {
			switch mode.Load() {
			case 1:
				return false, errors.New("open process 1234: Access is denied.")
			case 2:
				return false, platform.ErrUnsupported
			}
			return true, nil
		}
	})
	if w := b.req("PUT", "/api/devflow", local, "session", fmt.Sprintf(`{"bridgePorts":[%d]}`, appPort)); w.Code != 200 {
		t.Fatalf("share: %d %s", w.Code, w.Body)
	}
	b.setPerm("peer1", auth.PermBridge, auth.Allow)
	w := a.req("POST", "/api/devices/"+id+"/bridge", local, "session", fmt.Sprintf(`{"port":%d}`, appPort))
	if w.Code != 200 {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	br := a.srv.openBridges(id)[0]
	cl := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 10 * time.Second}
	get := func() (string, error) {
		resp, err := cl.Get(br.URL + "/")
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		return string(data), err
	}

	mode.Store(1)
	if body, err := get(); err == nil {
		t.Errorf("unplaced local peer got through: %q", body)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("the shared app was reached %d times", n)
	}
	mode.Store(2)
	if body, err := get(); err != nil || body != "secret" {
		t.Errorf("unsupported check: %q %v", body, err)
	}
	mode.Store(0)
	if body, err := get(); err != nil || body != "secret" {
		t.Errorf("same user: %q %v", body, err)
	}
	a.srv.closeBridge(id, appPort)
}

// Commands with output are PC ↔ PC (PROTOCOL 28): a paired phone can't run them, even holding the permission.
func TestRunCommandPCsOnly(t *testing.T) {
	e := newEnv(t, nil)
	phone := e.pair(t, "ph1", "phone", "100.64.1.9")
	if w := e.req("POST", "/api/commands/steam/run?stream=1", "100.64.1.9:5000", phone, ""); w.Code != 403 {
		t.Errorf("phone ran a command: %d %s", w.Code, w.Body)
	}
	if got := e.exec.got(); len(got) != 0 {
		t.Errorf("exec: %v", got)
	}
	if w := e.req("POST", "/api/commands/steam/run?stream=1", tsPeer, testKey, ""); w.Code != 200 {
		t.Errorf("paired PC: %d %s", w.Code, w.Body)
	}
}
