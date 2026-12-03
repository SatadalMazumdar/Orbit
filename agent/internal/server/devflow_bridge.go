// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// Port bridge (PROTOCOL 28.2): open another PC's localhost web app here. The other PC lists the ports it shares
// (config bridge.ports, Settings → Share local ports; none by default). This PC listens on 127.0.0.1 and carries
// each connection to that PC as one HTTP Upgrade (`Upgrade: orbit-tcp`), which it turns into a raw TCP pipe to
// 127.0.0.1:<port> there. PC ↔ PC over Tailscale only, as every other agent request.

const (
	bridgeProto   = "orbit-tcp"
	bridgeGrant   = 10 * time.Minute // one "Allow" covers the connections a page opens for this long (since the last)
	maxBridges    = 16
	bridgeDialTTL = 3 * time.Second
	maxPeerPipes  = 32       // open pipes one paired PC may hold to this PC's shared ports at once
	maxBridgeHead = 16 << 10 // the HTTP request head the local listener reads to check Host
)

// bridgeIdle ends a pipe (either side) when no byte has crossed it for this long (a var for tests).
var bridgeIdle = 15 * time.Minute

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/bridge", s.dev("", s.getSharedPorts))
		s.mux.Handle("GET /api/bridge/{port}", s.devSoft(auth.PermBridge, s.bridgeTarget))
		s.mux.Handle("GET /api/bridges", s.localOnly(s.getBridges))
		s.mux.Handle("GET /api/devices/{id}/bridge", s.localOnly(s.getDeviceBridge))
		s.mux.Handle("POST /api/devices/{id}/bridge", s.localOnly(s.postDeviceBridge))
		s.mux.Handle("DELETE /api/devices/{id}/bridge/{port}", s.localOnly(s.deleteDeviceBridge))
		s.mux.Handle("GET /api/devflow", s.localOnly(s.getDevFlow))
		s.mux.Handle("PUT /api/devflow", s.localOnly(s.putDevFlow))
		s.cfg.Watch(s.bridgeConfig)
	})
}

// ---- the PC that shares its ports ----

// ownPort: one of Orbit's own ports, never shared (a bridged connection comes from 127.0.0.1 on this PC).
func (s *Server) ownPort(p int) bool {
	cfg := s.cfg.Get()
	return p == s.opt.Port || p == cfg.Port || p == cfg.LAN.Port
}

func (s *Server) sharedPorts() []int {
	return slices.DeleteFunc(slices.Clone(s.cfg.Get().Bridge.Ports), s.ownPort)
}

// getSharedPorts: GET /api/bridge → {"ports":[…]} for a paired PC that isn't denied the bridge.
func (s *Server) getSharedPorts(w http.ResponseWriter, r *http.Request) {
	p := peerOf(r)
	if !p.Local && (!auth.IsPC(p.Kind) || p.Can(auth.PermBridge) == auth.Deny) {
		writeErr(w, http.StatusForbidden, permMessage(p, auth.PermBridge))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ports": s.sharedPorts()})
}

type bridgeGrants struct {
	mu sync.Mutex
	m  map[string]time.Time // device id + port → until
}

var bridgeGrantsOf sync.Map // *Server → *bridgeGrants

func (s *Server) bridgeGrants() *bridgeGrants {
	v, _ := bridgeGrantsOf.LoadOrStore(s, &bridgeGrants{m: map[string]time.Time{}})
	return v.(*bridgeGrants)
}

// bridgeAllowed checks the bridge permission once per device and port for bridgeGrant (a page opens many connections).
func (s *Server) bridgeAllowed(p *auth.Peer, port int) bool {
	if p.Can(auth.PermBridge) == auth.Allow {
		return true
	}
	g, key, now := s.bridgeGrants(), p.DeviceID+"\x00"+strconv.Itoa(port), s.opt.Now()
	g.mu.Lock()
	until, ok := g.m[key]
	if ok && now.Before(until) {
		g.m[key] = now.Add(bridgeGrant)
		g.mu.Unlock()
		return true
	}
	g.mu.Unlock()
	if !s.allowed(p, auth.PermBridge, fmt.Sprintf("Open localhost:%d of this PC on %s", port, cleanLabel(p.Name, 48))) {
		return false
	}
	g.mu.Lock()
	g.m[key] = s.opt.Now().Add(bridgeGrant)
	g.mu.Unlock()
	return true
}

func headerHas(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, t := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(t), token) {
				return true
			}
		}
	}
	return false
}

// bridgeTarget: GET /api/bridge/{port} with Connection: Upgrade, Upgrade: orbit-tcp → 101 and a raw TCP pipe to
// 127.0.0.1:{port} — only for a port listed in bridge.ports, only for paired PCs (permission bridge).
func (s *Server) bridgeTarget(w http.ResponseWriter, r *http.Request) {
	p := peerOf(r)
	port, err := strconv.Atoi(r.PathValue("port"))
	switch {
	case p.Local || !auth.IsPC(p.Kind):
		writeErr(w, http.StatusForbidden, "only paired PCs can open shared ports")
		return
	case err != nil || !config.ValidBridgePort(port) || s.ownPort(port) || !s.cfg.Get().BridgeAllowed(port):
		writeErr(w, http.StatusForbidden, fmt.Sprintf("%s doesn't share port %s", s.cfg.Name(), r.PathValue("port")))
		return
	case !headerHas(r.Header, "Connection", "upgrade") || !strings.EqualFold(r.Header.Get("Upgrade"), bridgeProto):
		w.Header().Set("Upgrade", bridgeProto)
		writeErr(w, http.StatusUpgradeRequired, "Upgrade: "+bridgeProto+" required")
		return
	case !s.bridgeAllowed(p, port):
		writeErr(w, http.StatusForbidden, permMessage(p, auth.PermBridge))
		return
	}
	sp := s.sharedPipes()
	pipe := sp.add(p.DeviceID, port)
	if pipe == nil {
		writeErr(w, http.StatusTooManyRequests, fmt.Sprintf("at most %d open connections per PC", maxPeerPipes))
		return
	}
	defer sp.remove(pipe)
	target, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), bridgeDialTTL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("nothing answers on localhost:%d on %s", port, s.cfg.Name()))
		return
	}
	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		target.Close()
		writeErr(w, http.StatusInternalServerError, "can't open a pipe here")
		return
	}
	if !sp.attach(pipe, closers{conn, target}) { // the port was unshared or the PC revoked meanwhile
		conn.Close()
		target.Close()
		return
	}
	conn.SetDeadline(time.Time{}) // the server's read/write timeouts don't apply to the pipe
	brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + bridgeProto + "\r\n\r\n")
	if err := brw.Flush(); err != nil {
		conn.Close()
		target.Close()
		return
	}
	var in io.Reader = conn
	if n := brw.Reader.Buffered(); n > 0 { // bytes the client sent right after its request
		head, _ := brw.Reader.Peek(n)
		in = io.MultiReader(strings.NewReader(string(head)), conn)
	}
	logf("bridge: port %d opened for %s", port, p.DeviceID)
	pipeConns(target, rw{in, conn}, conn)
}

type closers []io.Closer

func (cs closers) Close() error {
	for _, c := range cs {
		c.Close()
	}
	return nil
}

// sharedPipe is one open pipe from a paired PC to a shared port here.
type sharedPipe struct {
	device string
	port   int
	c      io.Closer // nil until the connection is hijacked
	cut    bool
}

type sharedPipes struct {
	mu sync.Mutex
	m  map[*sharedPipe]bool
}

var sharedPipesOf sync.Map // *Server → *sharedPipes

func (s *Server) sharedPipes() *sharedPipes {
	v, _ := sharedPipesOf.LoadOrStore(s, &sharedPipes{m: map[*sharedPipe]bool{}})
	return v.(*sharedPipes)
}

// add reserves a pipe for device, or nil when it already holds maxPeerPipes.
func (sp *sharedPipes) add(device string, port int) *sharedPipe {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	n := 0
	for p := range sp.m {
		if p.device == device {
			n++
		}
	}
	if n >= maxPeerPipes {
		return nil
	}
	p := &sharedPipe{device: device, port: port}
	sp.m[p] = true
	return p
}

// attach records what closes p; false when p was cut before it got there.
func (sp *sharedPipes) attach(p *sharedPipe, c io.Closer) bool {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if p.cut {
		return false
	}
	p.c = c
	return true
}

func (sp *sharedPipes) remove(p *sharedPipe) {
	sp.mu.Lock()
	delete(sp.m, p)
	sp.mu.Unlock()
}

// cutWhere closes every pipe drop picks and reports how many.
func (sp *sharedPipes) cutWhere(drop func(device string, port int) bool) int {
	var cs []io.Closer
	sp.mu.Lock()
	for p := range sp.m {
		if !p.cut && drop(p.device, p.port) {
			p.cut = true
			if p.c != nil {
				cs = append(cs, p.c)
			}
			delete(sp.m, p)
		}
	}
	sp.mu.Unlock()
	for _, c := range cs {
		c.Close()
	}
	return len(cs)
}

// bridgeConfig ends the pipes to a port this PC no longer shares, and those of a PC that was unpaired or whose
// bridge permission was narrowed (its grants go too): a pipe was authorised once, when it opened.
func (s *Server) bridgeConfig(old, new config.Config) {
	revoked := map[string]bool{}
	for _, od := range old.Devices {
		nd, ok := new.Device(od.ID)
		if !ok || od.Perms[auth.PermBridge] != nd.Perms[auth.PermBridge] && nd.Perms[auth.PermBridge] != auth.Allow {
			revoked[od.ID] = true
		}
	}
	if len(revoked) > 0 {
		g := s.bridgeGrants()
		g.mu.Lock()
		for k := range g.m {
			if dev, _, _ := strings.Cut(k, "\x00"); revoked[dev] {
				delete(g.m, k)
			}
		}
		g.mu.Unlock()
	}
	n := s.sharedPipes().cutWhere(func(dev string, port int) bool {
		return revoked[dev] || !new.BridgeAllowed(port) || s.ownPort(port)
	})
	if n > 0 {
		logf("bridge: %d connection(s) ended (port unshared, or the PC unpaired or its permission changed)", n)
	}
}

// rw reads from r and writes and closes through c (the hijacked connection with its buffered head).
type rw struct {
	io.Reader
	c net.Conn
}

func (x rw) Write(p []byte) (int, error) { return x.c.Write(p) }
func (x rw) Close() error                { return x.c.Close() }
func (x rw) CloseWrite() error {
	if cw, ok := x.c.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return x.c.Close()
}

// pipeConns copies both ways until both ends are done; a side that can't half-close ends the whole pipe when the
// other stops sending, and nothing crossing it for bridgeIdle ends it too. extra are closed at the end too.
func pipeConns(a, b io.ReadWriteCloser, extra ...io.Closer) {
	var once sync.Once
	var last atomic.Int64 // unix nanos of the last byte either way
	last.Store(time.Now().UnixNano())
	closeAll := func() {
		once.Do(func() {
			a.Close()
			b.Close()
			for _, c := range extra {
				c.Close()
			}
		})
	}
	stop := make(chan struct{})
	defer close(stop)
	go func(idle time.Duration) {
		t := time.NewTimer(idle)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if left := idle - time.Since(time.Unix(0, last.Load())); left > 0 {
					t.Reset(left)
					continue
				}
				closeAll()
				return
			}
		}
	}(bridgeIdle)
	var wg sync.WaitGroup
	cp := func(dst io.WriteCloser, src io.Reader) {
		defer wg.Done()
		_, err := io.Copy(dst, activity{src, &last})
		if cw, ok := dst.(interface{ CloseWrite() error }); ok && err == nil {
			if cw.CloseWrite() == nil {
				return
			}
		}
		closeAll()
	}
	wg.Add(2)
	go cp(a, b)
	go cp(b, a)
	wg.Wait()
	closeAll()
}

// activity notes the time of every read that returns bytes.
type activity struct {
	r    io.Reader
	last *atomic.Int64
}

func (x activity) Read(p []byte) (int, error) {
	n, err := x.r.Read(p)
	if n > 0 {
		x.last.Store(time.Now().UnixNano())
	}
	return n, err
}

// ---- this PC: bridges to other PCs ----

// bridgeInfo is an open bridge as the dashboard sees it.
type bridgeInfo struct {
	Device string `json:"device"`
	Name   string `json:"name"`
	Port   int    `json:"port"`
	Local  int    `json:"local"`
	URL    string `json:"url"`
	Error  string `json:"error,omitempty"` // the last connection the other PC refused, and why
}

type bridge struct {
	mu     sync.Mutex // guards info.Error, conns, closed
	info   bridgeInfo
	ln     net.Listener
	conns  map[io.Closer]bool
	closed bool
}

type bridges struct {
	mu   sync.Mutex
	list []*bridge
}

var bridgesOf sync.Map // *Server → *bridges

func (s *Server) bridges() *bridges {
	v, _ := bridgesOf.LoadOrStore(s, &bridges{})
	return v.(*bridges)
}

func (b *bridge) view() bridgeInfo {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.info
}

func (s *Server) openBridges(dev string) []bridgeInfo {
	bs := s.bridges()
	bs.mu.Lock()
	defer bs.mu.Unlock()
	out := []bridgeInfo{}
	for _, b := range bs.list {
		if dev == "" || b.info.Device == dev {
			out = append(out, b.view())
		}
	}
	return out
}

func (s *Server) getBridges(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"open": s.openBridges("")})
}

// agentPC is a paired agent this PC can reach (not itself).
func (s *Server) agentPC(w http.ResponseWriter, id string) (model.Device, bool) {
	dev, found := s.reg.Device(id)
	switch {
	case !found:
		writeErr(w, http.StatusNotFound, "unknown device")
	case dev.Source == "self":
		writeErr(w, http.StatusBadRequest, "that's this PC: open localhost here")
	case !dev.Agent:
		writeErr(w, http.StatusBadRequest, "only another PC with Orbit can share its ports")
	case dev.Host == "":
		writeErr(w, http.StatusBadGateway, dev.Name+" has no address")
	default:
		return dev, true
	}
	return dev, false
}

// remotePorts asks dev which ports it shares.
func (s *Server) remotePorts(ctx context.Context, dev model.Device) ([]int, *apiError) {
	ctx, cancel := context.WithTimeout(ctx, proxyRequest)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, agentURL(dev, "/api/bridge", nil), nil)
	if err != nil {
		return nil, &apiError{http.StatusBadGateway, err.Error()}
	}
	resp, err := s.opt.Client.Do(req)
	if err != nil {
		return nil, &apiError{http.StatusBadGateway, "Couldn't reach " + dev.Name}
	}
	defer resp.Body.Close()
	var body struct {
		Ports []int  `json:"ports"`
		Error string `json:"error"`
	}
	json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
	switch resp.StatusCode {
	case http.StatusOK:
		return slices.DeleteFunc(body.Ports, func(p int) bool { return !config.ValidBridgePort(p) }), nil
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return nil, &apiError{http.StatusNotImplemented, dev.Name + " needs a newer Orbit to share ports"}
	case http.StatusUnauthorized:
		return nil, &apiError{http.StatusBadGateway, "this PC isn't paired with " + dev.Name + " — pair them first"}
	}
	return nil, &apiError{resp.StatusCode, cmp.Or(cleanLabel(body.Error, 200), dev.Name+" refused")}
}

// getDeviceBridge: GET /api/devices/{id}/bridge → {"ports":[what it shares],"open":[bridges open to it here]}.
func (s *Server) getDeviceBridge(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.agentPC(w, r.PathValue("id"))
	if !ok {
		return
	}
	ports, aerr := s.remotePorts(r.Context(), dev)
	if aerr != nil {
		writeErr(w, aerr.code, aerr.msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ports": ports, "open": s.openBridges(dev.ID)})
}

// postDeviceBridge: POST /api/devices/{id}/bridge {"port","local"} → {"port","local","url"}: listens on
// 127.0.0.1:<local, else the same port when free, else any> and tunnels every connection to the other PC.
func (s *Server) postDeviceBridge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Port  int `json:"port"`
		Local int `json:"local"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !config.ValidBridgePort(in.Port) || in.Local != 0 && !config.ValidBridgePort(in.Local) {
		writeErr(w, http.StatusBadRequest, "port must be between 1 and 65535")
		return
	}
	dev, ok := s.agentPC(w, r.PathValue("id"))
	if !ok {
		return
	}
	for _, b := range s.openBridges(dev.ID) {
		if b.Port == in.Port {
			writeJSON(w, http.StatusOK, b)
			return
		}
	}
	ports, aerr := s.remotePorts(r.Context(), dev)
	if aerr != nil {
		writeErr(w, aerr.code, aerr.msg)
		return
	}
	if !slices.Contains(ports, in.Port) {
		writeErr(w, http.StatusForbidden, fmt.Sprintf("%s doesn't share port %d (Settings → Share local ports there)", dev.Name, in.Port))
		return
	}
	bs := s.bridges()
	bs.mu.Lock()
	n := len(bs.list)
	bs.mu.Unlock()
	if n >= maxBridges {
		writeErr(w, http.StatusTooManyRequests, fmt.Sprintf("at most %d ports are open at once", maxBridges))
		return
	}
	ln, err := listenBridge(in.Local, in.Port)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	local := ln.Addr().(*net.TCPAddr).Port
	b := &bridge{info: bridgeInfo{Device: dev.ID, Name: dev.Name, Port: in.Port, Local: local,
		URL: fmt.Sprintf("http://127.0.0.1:%d", local)}, ln: ln, conns: map[io.Closer]bool{}}
	bs.mu.Lock()
	bs.list = append(bs.list, b)
	bs.mu.Unlock()
	go s.serveBridge(b)
	logf("bridge: localhost:%d → %s port %d", local, dev.ID, in.Port)
	writeJSON(w, http.StatusOK, b.view())
}

// listenBridge listens on 127.0.0.1: the asked local port, else the remote port when it is free here, else any.
func listenBridge(local, port int) (net.Listener, error) {
	if local != 0 {
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(local)))
		if err != nil {
			return nil, fmt.Errorf("port %d is taken on this PC", local)
		}
		return ln, nil
	}
	if ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))); err == nil {
		return ln, nil
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

func (s *Server) deleteDeviceBridge(w http.ResponseWriter, r *http.Request) {
	port, _ := strconv.Atoi(r.PathValue("port"))
	if !s.closeBridge(r.PathValue("id"), port) {
		writeErr(w, http.StatusNotFound, "no such open port")
		return
	}
	ok(w)
}

// closeBridge stops the listener and every connection through it.
func (s *Server) closeBridge(dev string, port int) bool {
	bs := s.bridges()
	bs.mu.Lock()
	i := slices.IndexFunc(bs.list, func(b *bridge) bool { return b.info.Device == dev && b.info.Port == port })
	if i < 0 {
		bs.mu.Unlock()
		return false
	}
	b := bs.list[i]
	bs.list = slices.Delete(bs.list, i, i+1)
	bs.mu.Unlock()
	b.mu.Lock()
	b.closed = true
	conns := b.conns
	b.conns = map[io.Closer]bool{}
	b.mu.Unlock()
	b.ln.Close()
	for c := range conns {
		c.Close()
	}
	logf("bridge: closed localhost:%d", b.info.Local)
	return true
}

func (b *bridge) track(c io.Closer, on bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if on && b.closed {
		return false
	}
	if on {
		b.conns[c] = true
	} else {
		delete(b.conns, c)
	}
	return true
}

// serveBridge accepts until the bridge is closed; any other Accept error (out of file handles, a reset) is retried
// with back-off, as net/http does, instead of silently ending the bridge.
func (s *Server) serveBridge(b *bridge) {
	var delay time.Duration
	for {
		c, err := b.ln.Accept()
		if err != nil {
			b.mu.Lock()
			closed := b.closed
			b.mu.Unlock()
			if closed || errors.Is(err, net.ErrClosed) {
				return
			}
			delay = min(max(2*delay, 5*time.Millisecond), time.Second)
			logf("bridge: accept on localhost:%d: %v; retrying in %v", b.info.Local, err, delay)
			time.Sleep(delay)
			continue
		}
		delay = 0
		go s.bridgeConn(b, c)
	}
}

// bridgeConn carries one local connection to the other PC.
func (s *Server) bridgeConn(b *bridge, c net.Conn) {
	// Only this user's processes may use the bridge: another Windows user on this PC is refused, and so is a
	// connection the check can't place (opening another user's process fails, which must not let it through).
	// Platforms without the check (ErrUnsupported) accept, as the dashboard session does.
	ca, err1 := netip.ParseAddrPort(c.RemoteAddr().String())
	sa, err2 := netip.ParseAddrPort(c.LocalAddr().String())
	if err1 != nil || err2 != nil {
		c.Close()
		return
	}
	if same, err := s.opt.SameUser(ca, sa); err != platform.ErrUnsupported && (err != nil || !same) {
		c.Close()
		return
	}
	if !b.track(c, true) {
		c.Close()
		return
	}
	defer b.track(c, false)
	// A web page on this PC can reach 127.0.0.1:<local> like any localhost server; a DNS-rebound name can't: the
	// first HTTP request must name localhost. Bytes the client sends first are checked before the tunnel opens;
	// a client that waits (a server-first protocol, a browser's preconnect) is checked when it does send.
	br := bufio.NewReaderSize(c, maxBridgeHead)
	c.SetReadDeadline(time.Now().Add(time.Second))
	_, perr := br.Peek(1)
	c.SetReadDeadline(time.Time{})
	checked := perr == nil
	if checked && !bridgeHostOK(br) {
		io.WriteString(c, "HTTP/1.1 421 Misdirected Request\r\nContent-Type: text/plain\r\nConnection: close\r\nContent-Length: 47\r\n\r\nOpen this page as localhost, not another name.\n")
		c.Close()
		return
	}
	if perr != nil && !isTimeout(perr) {
		c.Close()
		return
	}
	var local io.ReadWriteCloser = rw{br, c}
	if !checked {
		local = rw{&hostGate{br: br, c: c}, c}
	}
	dev, found := s.reg.Device(b.info.Device)
	if !found || dev.Host == "" {
		b.fail(b.info.Name + " isn't reachable")
		c.Close()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(consentWait+5*time.Second, cancel) // it may be asking first
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, agentURL(dev, "/api/bridge/"+strconv.Itoa(b.info.Port), nil), nil)
	if err != nil {
		c.Close()
		return
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", bridgeProto)
	resp, err := s.opt.Client.Do(req)
	if err != nil || !timer.Stop() {
		if err == nil {
			resp.Body.Close()
		}
		b.fail("Couldn't reach " + dev.Name)
		c.Close()
		return
	}
	tunnel, isRW := resp.Body.(io.ReadWriteCloser)
	if resp.StatusCode != http.StatusSwitchingProtocols || !isRW {
		var e struct {
			Error string `json:"error"`
		}
		json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
		resp.Body.Close()
		b.fail(cmp.Or(cleanLabel(e.Error, 200), fmt.Sprintf("%s refused (%d)", dev.Name, resp.StatusCode)))
		c.Close()
		return
	}
	b.fail("")
	if !b.track(tunnel, true) {
		tunnel.Close()
		c.Close()
		return
	}
	defer b.track(tunnel, false)
	pipeConns(local, tunnel)
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// hostGate checks the Host of the first request when it arrives, then passes every byte through.
type hostGate struct {
	br   *bufio.Reader
	c    io.Closer
	done bool
}

func (g *hostGate) Read(p []byte) (int, error) {
	if !g.done {
		if _, err := g.br.Peek(1); err != nil {
			return 0, err
		}
		if !bridgeHostOK(g.br) {
			g.c.Close()
			return 0, errors.New("bridge: request for another host")
		}
		g.done = true
	}
	return g.br.Read(p)
}

// bridgeHostOK peeks at what the client sent first. Not HTTP/1 (no "METHOD " start): fine, it's some other
// protocol a browser can't speak. HTTP: its head must arrive whole (≤ maxBridgeHead) and its Host must be
// localhost, *.localhost, 127.0.0.1 or [::1] — a rebound name (evil.example → 127.0.0.1) is refused.
func bridgeHostOK(br *bufio.Reader) bool {
	for i := 0; ; i++ {
		b, err := br.Peek(i + 1)
		if err != nil {
			return false
		}
		if c := b[i]; c < 'A' || c > 'Z' {
			if i == 0 || c != ' ' {
				return true // not an HTTP request line
			}
			break
		}
		if i == 16 {
			return true
		}
	}
	for {
		head, _ := br.Peek(br.Buffered())
		if end := bytes.Index(head, []byte("\r\n\r\n")); end >= 0 {
			return localHost(hostHeader(head[:end]))
		}
		if len(head) >= maxBridgeHead {
			return false
		}
		if _, err := br.Peek(len(head) + 1); err != nil {
			return false
		}
	}
}

// hostHeader is the Host of a request head ("" when missing or repeated).
func hostHeader(head []byte) string {
	host, n := "", 0
	for _, line := range strings.Split(string(head), "\r\n")[1:] {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Host") {
			host, n = strings.TrimSpace(v), n+1
		}
	}
	if n != 1 {
		return ""
	}
	return host
}

func localHost(host string) bool {
	h := host
	if hh, _, err := net.SplitHostPort(host); err == nil {
		h = hh
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		h = host[1 : len(host)-1]
	}
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || h == "127.0.0.1" || h == "::1"
}

func (b *bridge) fail(msg string) {
	b.mu.Lock()
	b.info.Error = msg
	b.mu.Unlock()
}

// ---- settings: shared ports, Downloads watch (local dashboard) ----

type devFlowSettings struct {
	BridgePorts    []int `json:"bridgePorts"`
	WatchDownloads bool  `json:"watchDownloads"`
}

func (s *Server) devFlowSettings() devFlowSettings {
	cfg := s.cfg.Get()
	ports := slices.Clone(cfg.Bridge.Ports)
	if ports == nil {
		ports = []int{}
	}
	return devFlowSettings{BridgePorts: ports, WatchDownloads: cfg.WatchDownloads}
}

// getDevFlow: GET /api/devflow → {"bridgePorts":[…],"watchDownloads":bool}.
func (s *Server) getDevFlow(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.devFlowSettings())
}

// putDevFlow: PUT /api/devflow {"bridgePorts"?,"watchDownloads"?} → the settings as GET.
func (s *Server) putDevFlow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BridgePorts    *[]int `json:"bridgePorts"`
		WatchDownloads *bool  `json:"watchDownloads"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.BridgePorts != nil {
		if len(*in.BridgePorts) > config.MaxBridgePorts {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("at most %d ports", config.MaxBridgePorts))
			return
		}
		for _, p := range *in.BridgePorts {
			switch {
			case !config.ValidBridgePort(p):
				writeErr(w, http.StatusBadRequest, "a port is a number from 1 to 65535")
				return
			case s.ownPort(p):
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("port %d is Orbit's own", p))
				return
			}
		}
	}
	_, err := s.cfg.Update(func(c *config.Config) error {
		if in.BridgePorts != nil {
			c.Bridge.Ports = slices.Clone(*in.BridgePorts)
			c.Bridge.Fix()
		}
		if in.WatchDownloads != nil {
			c.WatchDownloads = *in.WatchDownloads
		}
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.devFlowSettings())
}
