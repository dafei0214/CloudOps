package api

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/gorilla/websocket"
)

// Native RDP through the Windows client (cloudops-client.exe):
//
//  1. console: POST /api/connect/rdp-native → cloudops://rdp?s=<platform>&t=<ticket> (60 s, one use)
//  2. client:  GET  /api/native/rdp?ticket=… → credential + a relay token (≤ 12 h)
//  3. mstsc connects to a loopback port; the client pipes each TCP connection
//     over WS /ws/rdp-raw?token=… to the server's RDP port (agent tunnel or direct)
//  4. client:  DELETE /api/native/rdp?token=… when mstsc exits
const nativeTTL = 12 * time.Hour

type nativeGrant struct {
	claims  auth.Claims
	server  uint
	expires time.Time
	conns   int
}

type nativeTokens struct {
	mu sync.Mutex
	m  map[string]*nativeGrant
}

func (n *nativeTokens) get(tok string) *nativeGrant {
	n.mu.Lock()
	defer n.mu.Unlock()
	g := n.m[tok]
	if g != nil && time.Now().After(g.expires) {
		delete(n.m, tok)
		return nil
	}
	return g
}

func (n *nativeTokens) revoke(tok string) {
	n.mu.Lock()
	delete(n.m, tok)
	n.mu.Unlock()
}

// connectRDPNative: POST /api/connect/rdp-native {server_id, credential_id}
func (a *API) connectRDPNative(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	rec := httptestRecorder{header: http.Header{}}
	a.issueConnectTicket(&rec, r, c, "rdpnative", model.CredRDP)
	if rec.code >= 400 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rec.code)
		w.Write(rec.body)
		return
	}
	var t struct {
		Ticket string `json:"ticket"`
	}
	_ = jsonUnmarshal(rec.body, &t)
	base := strings.TrimRight(a.cfg.PublicURL, "/")
	ok(w, map[string]string{"url": "cloudops://rdp?s=" + url.QueryEscape(base) + "&t=" + url.QueryEscape(t.Ticket),
		"download": "/api/agent/download/cloudops-client-windows-amd64.exe"})
}

// nativeExchange: GET /api/native/rdp?ticket=… (the client, no browser session)
func (a *API) nativeExchange(w http.ResponseWriter, r *http.Request) {
	t, s, cr, okk := a.loadTicket(w, r, "rdpnative")
	if !okk {
		return
	}
	if cr == nil {
		fail(w, 400, "没有可用的 RDP 账号")
		return
	}
	sec, _, err := a.secretOf(cr)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	tok := auth.RandomString(32)
	a.native.mu.Lock()
	a.native.m[tok] = &nativeGrant{claims: t.Claims, server: s.ID, expires: time.Now().Add(nativeTTL)}
	a.native.mu.Unlock()
	user, domain := cr.Username, ""
	if i := strings.Index(user, `\`); i > 0 {
		domain, user = user[:i], user[i+1:]
	}
	a.db.Create(&model.AuditLog{TS: time.Now(), UserID: t.Claims.UID, Username: t.Claims.User, Action: "credential_native_rdp",
		Target: s.Name, IP: clientIP(r), Detail: fmt.Sprintf(`{"credential":"%s"}`, cr.Name)})
	ok(w, map[string]any{"server": s.Name, "username": user, "domain": domain, "password": sec,
		"relay": "/ws/rdp-raw?token=" + tok, "token": tok, "expires_at": time.Now().Add(nativeTTL)})
}

// nativeRevoke: DELETE /api/native/rdp?token=… (client exit)
func (a *API) nativeRevoke(w http.ResponseWriter, r *http.Request) {
	a.native.revoke(r.URL.Query().Get("token"))
	ok(w, map[string]bool{"ok": true})
}

// rdpConn opens a raw TCP connection to the server's RDP port.
func (a *API) rdpConn(s *model.Server) (net.Conn, error) {
	if a.useAgent(s) {
		c, err := a.openTunnel(s.ID, s.RDPPort)
		if err == nil || s.ConnectVia == "agent" {
			return c, err
		}
		log.Printf("server %d: %v; falling back to direct", s.ID, err)
	}
	return net.DialTimeout("tcp", net.JoinHostPort(a.serverHost(s), strconv.Itoa(s.RDPPort)), 15*time.Second)
}

// wsRDPRaw relays one mstsc TCP connection. Each connection is a session row
// and appears under 在线会话, where an admin can end it (which also revokes the token).
func (a *API) wsRDPRaw(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	g := a.native.get(tok)
	if g == nil {
		http.Error(w, "token expired or revoked", 401)
		return
	}
	var s model.Server
	if a.db.First(&s, g.server).Error != nil {
		http.Error(w, "server not found", 404)
		return
	}
	a.native.mu.Lock()
	if g.conns >= 8 {
		a.native.mu.Unlock()
		http.Error(w, "too many connections", 429)
		return
	}
	g.conns++
	a.native.mu.Unlock()
	defer func() { a.native.mu.Lock(); g.conns--; a.native.mu.Unlock() }()

	tc, err := a.rdpConn(&s)
	if err != nil {
		http.Error(w, "连接服务器失败: "+err.Error(), 502)
		return
	}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		tc.Close()
		return
	}
	ss := a.openSession(&auth.Ticket{Claims: g.claims}, &s, "rdp-native", clientIP(r), "")
	defer a.closeSession(ss)
	defer a.live.remove(a.live.add(ss.ID, func(reason string) {
		a.native.revoke(tok) // no silent reconnect after a kill
		a.killWS(ws, reason)
		tc.Close()
	}))
	pipe(newWSConn(ws), tc)
}

// httptestRecorder captures a handler's response so it can be wrapped.
type httptestRecorder struct {
	header http.Header
	code   int
	body   []byte
}

func (h *httptestRecorder) Header() http.Header { return h.header }
func (h *httptestRecorder) Write(b []byte) (int, error) {
	if h.code == 0 {
		h.code = 200
	}
	h.body = append(h.body, b...)
	return len(b), nil
}
func (h *httptestRecorder) WriteHeader(c int) { h.code = c }

var _ = websocket.BinaryMessage
