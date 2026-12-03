// SPDX-License-Identifier: GPL-3.0-or-later

package tailscale

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"orbit/internal/platform"
)

// Pong is one answer of `tailscale ping` (docs/ONBOARDING.md 2, connection test).
type Pong struct {
	Node   string        // the peer's MagicDNS short name
	IP     string        // its Tailscale address
	Direct bool          // false: through a relay (DERP or a peer relay)
	Via    string        // "1.2.3.4:41641", "DERP(fra)", "peer-relay(…)"
	Time   time.Duration // round trip, as printed (rounded to 1 ms)
}

// pongLine matches "pong from desk (100.101.102.103) via DERP(fra) in 84ms" and the direct form
// "pong from desk (100.101.102.103) via 192.168.1.5:41641 in 12ms" (an optional ", <port>" after the address).
var pongLine = regexp.MustCompile(`pong from (\S+) \(([^,)\s]+)[^)]*\) via (\S+) in (\S+)`)

// ParsePing reads the output of `tailscale ping --c 1` (stdout and stderr together). The CLI exits non-zero when
// the pong came through DERP ("direct connection not established"), so the text decides, not the exit code.
func ParsePing(out []byte) (Pong, error) {
	text := string(out)
	if m := pongLine.FindStringSubmatch(text); m != nil {
		d, err := time.ParseDuration(m[4])
		if err != nil {
			return Pong{}, fmt.Errorf("tailscale ping: bad time %q", m[4])
		}
		via := m[3]
		relay := strings.HasPrefix(via, "DERP(") || strings.HasPrefix(via, "peer-relay")
		return Pong{Node: m[1], IP: m[2], Direct: !relay, Via: via, Time: d}, nil
	}
	msg := ""
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			msg = l // the last line says why ("ping "100.x" timed out", "no matching peer", …)
		}
	}
	if msg == "" {
		msg = "no answer"
	}
	return Pong{}, errors.New("tailscale ping: " + msg)
}

// Ping runs `<cli> ping --c 1 --timeout 3s <ip>` without a console window (5 s cap).
func Ping(ctx context.Context, cli string, ip netip.Addr) (Pong, error) {
	if cli == "" {
		return Pong{}, ErrNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := platform.HiddenCommandContext(ctx, cli, "ping", "--c", "1", "--timeout", "3s", ip.Unmap().WithZone("").String())
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	p, perr := ParsePing(out.Bytes())
	if perr != nil && ctx.Err() != nil {
		return Pong{}, fmt.Errorf("tailscale ping: %w", ctx.Err())
	}
	if perr != nil && err != nil && out.Len() == 0 {
		return Pong{}, fmt.Errorf("tailscale ping: %w", err)
	}
	return p, perr
}

// loginURL finds the sign-in link `tailscale login` prints ("To authenticate, visit:\n\n\thttps://login.tailscale.com/a/…").
var loginURL = regexp.MustCompile(`https://\S+`)

// Login runs `<cli> login` without a console window and hands the sign-in link it prints to open (the browser).
// The CLI keeps waiting for the sign-in, so it is left running (killed after 10 minutes). Returns nil when the
// link was opened, or when the CLI finished without one (already signed in / the GUI took over).
func Login(cli string, open func(url string) error) error {
	if cli == "" {
		return ErrNotFound
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	cmd := platform.HiddenCommandContext(ctx, cli, "login")
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	exited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		pw.Close()
		cancel()
		exited <- err
	}()
	found := make(chan string, 1)
	var tail bytes.Buffer
	go func() {
		sc := bufio.NewScanner(pr)
		sent := false
		for sc.Scan() {
			if !sent {
				if u := loginURL.FindString(sc.Text()); u != "" {
					found <- u
					sent = true
					continue
				}
				if tail.Len() < 4096 {
					tail.WriteString(sc.Text() + " ")
				}
			}
		}
		io.Copy(io.Discard, pr)
		close(found)
	}()
	select {
	case u, ok := <-found:
		if ok {
			return open(u)
		}
		if err := <-exited; err != nil {
			return fmt.Errorf("tailscale login: %s", cmp.Or(strings.TrimSpace(tail.String()), err.Error()))
		}
		return nil
	case <-time.After(15 * time.Second):
		return errors.New("tailscale login: no sign-in link — open Tailscale and sign in there")
	}
}
