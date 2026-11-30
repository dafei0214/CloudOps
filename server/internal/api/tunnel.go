package api

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/proto"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// ---- agent reverse tunnel ----
//
// SSH and RDP can reach a managed host through its agent instead of the
// platform dialling the host's public IP: the platform asks the agent to
// connect 127.0.0.1:<port> and the agent bridges that socket back over an
// outbound WebSocket. Managed hosts then need no inbound 22/3389 at all.

type relayWait struct {
	server uint // only this server's agent may attach
	ch     chan *websocket.Conn
}

type tunnelRegistry struct {
	mu      sync.Mutex
	waiting map[string]relayWait
}

func newTunnelRegistry() *tunnelRegistry {
	return &tunnelRegistry{waiting: map[string]relayWait{}}
}

// relaySlot reserves a one-shot relay the given server's agent attaches to at
// /api/agent/tunnel?id=<id>. Call done() when finished waiting.
func (a *API) relaySlot(serverID uint) (id, url string, ch chan *websocket.Conn, done func()) {
	id = uuid.NewString()
	ch = make(chan *websocket.Conn, 1)
	a.tunnels.mu.Lock()
	a.tunnels.waiting[id] = relayWait{server: serverID, ch: ch}
	a.tunnels.mu.Unlock()
	done = func() {
		a.tunnels.mu.Lock()
		delete(a.tunnels.waiting, id)
		a.tunnels.mu.Unlock()
	}
	return id, strings.TrimSuffix(a.relayBase(), "/desktop") + "/tunnel?id=" + id, ch, done
}

// useAgent decides the transport for a server.
func (a *API) useAgent(s *model.Server) bool {
	switch s.ConnectVia {
	case "agent":
		return true
	case "direct":
		return false
	}
	return a.hub.Online(s.ID)
}

// openTunnel returns a net.Conn to 127.0.0.1:port on the server, via its agent.
func (a *API) openTunnel(serverID uint, port int) (net.Conn, error) {
	id, relay, ch, done := a.relaySlot(serverID)
	defer done()
	res, err := a.hub.Call(serverID, proto.TypeTunnelOpen, proto.TunnelOpen{ID: id, Port: port, RelayURL: relay}, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("agent tunnel: %w", err)
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("agent tunnel: %s", res.Error)
	}
	select {
	case c := <-ch:
		return newWSConn(c), nil
	case <-time.After(10 * time.Second):
		return nil, errors.New("agent tunnel: relay connection timed out")
	}
}

// agentTunnelWS is where the agent attaches the tunnel's WebSocket.
func (a *API) agentTunnelWS(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.Header.Get("X-Server-ID"))
	if _, good := a.authAgent(uint(id), r.Header.Get("X-Agent-Secret")); !good {
		http.Error(w, "unauthorized", 401)
		return
	}
	a.tunnels.mu.Lock()
	wait, found := a.tunnels.waiting[r.URL.Query().Get("id")]
	a.tunnels.mu.Unlock()
	if !found || wait.server != uint(id) {
		http.Error(w, "no such tunnel", 404)
		return
	}
	ch := wait.ch
	c, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	select {
	case ch <- c:
	default:
		c.Close()
	}
}

// sshTransport returns a tunnel conn when the agent route applies (nil = dial directly).
// In auto mode a failed tunnel falls back to a direct connection.
func (a *API) sshTransport(s *model.Server) (net.Conn, error) {
	if !a.useAgent(s) {
		return nil, nil
	}
	c, err := a.openTunnel(s.ID, s.SSHPort)
	if err != nil && s.ConnectVia != "agent" {
		log.Printf("server %d: %v; falling back to direct", s.ID, err)
		return nil, nil
	}
	return c, err
}

// rdpEndpoint returns the host:port guacd should dial. Through the agent this
// is a one-shot local listener that accepts guacd's connection only.
func (a *API) rdpEndpoint(s *model.Server) (string, int, func(), error) {
	noop := func() {}
	if !a.useAgent(s) {
		return a.serverHost(s), s.RDPPort, noop, nil
	}
	tc, err := a.openTunnel(s.ID, s.RDPPort)
	if err != nil {
		if s.ConnectVia != "agent" {
			log.Printf("server %d: %v; falling back to direct", s.ID, err)
			return a.serverHost(s), s.RDPPort, noop, nil
		}
		return "", 0, noop, err
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(a.cfg.TunnelBind, "0"))
	if err != nil {
		tc.Close()
		return "", 0, noop, err
	}
	allowed := guacdIPs(a.cfg.GuacdAddr)
	go func() {
		defer ln.Close()
		_ = ln.(*net.TCPListener).SetDeadline(time.Now().Add(30 * time.Second))
		for {
			c, err := ln.Accept()
			if err != nil {
				tc.Close()
				return
			}
			host, _, _ := net.SplitHostPort(c.RemoteAddr().String())
			if len(allowed) > 0 && !allowed[host] {
				log.Printf("rdp tunnel: rejected connection from %s", host)
				c.Close()
				continue
			}
			pipe(c, tc)
			return
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	return a.cfg.TunnelHost, port, func() { ln.Close() }, nil
}

func guacdIPs(addr string) map[string]bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil
	}
	ips, err := net.LookupHost(host)
	if err != nil {
		return nil
	}
	m := map[string]bool{}
	for _, ip := range ips {
		m[ip] = true
	}
	if m["127.0.0.1"] || m["::1"] {
		m["127.0.0.1"], m["::1"] = true, true
	}
	return m
}

func pipe(x, y net.Conn) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(x, y); done <- struct{}{} }()
	go func() { _, _ = io.Copy(y, x); done <- struct{}{} }()
	<-done
	x.Close()
	y.Close()
}

// wsConn adapts a binary-message WebSocket to net.Conn.
type wsConn struct {
	ws  *websocket.Conn
	rmu sync.Mutex
	wmu sync.Mutex
	r   io.Reader
}

func newWSConn(ws *websocket.Conn) *wsConn { return &wsConn{ws: ws} }

func (c *wsConn) Read(p []byte) (int, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	for {
		if c.r == nil {
			_, r, err := c.ws.NextReader()
			if err != nil {
				return 0, io.EOF
			}
			c.r = r
		}
		n, err := c.r.Read(p)
		if err == io.EOF {
			c.r = nil
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

func (c *wsConn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if err := c.ws.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *wsConn) Close() error         { return c.ws.Close() }
func (c *wsConn) LocalAddr() net.Addr  { return c.ws.LocalAddr() }
func (c *wsConn) RemoteAddr() net.Addr { return c.ws.RemoteAddr() }
func (c *wsConn) SetDeadline(t time.Time) error {
	_ = c.ws.SetReadDeadline(t)
	return c.ws.SetWriteDeadline(t)
}
func (c *wsConn) SetReadDeadline(t time.Time) error  { return c.ws.SetReadDeadline(t) }
func (c *wsConn) SetWriteDeadline(t time.Time) error { return c.ws.SetWriteDeadline(t) }
