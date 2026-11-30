// Package api wires HTTP routes, authentication, permission checks and
// handlers for the CloudOps web console and agents.
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/config"
	"github.com/cloudops/cloudops/internal/hub"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/vault"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

type API struct {
	cfg     *config.Config
	db      *gorm.DB
	vault   *vault.Vault
	signer  *auth.Signer
	tickets *auth.TicketStore
	hub     *hub.Hub
	mux     *http.ServeMux
	web     fs.FS
	logins  *auth.FailLimiter
	tunnels *tunnelRegistry
}

// trustedNets: X-Forwarded-For / X-Real-IP are honoured only from these peers
// (the reverse proxy); otherwise any client could forge its audit IP.
var trustedNets []*net.IPNet

func parseCIDRs(s string) []*net.IPNet {
	out := []*net.IPNet{}
	for _, p := range strings.Split(s, ",") {
		if _, n, err := net.ParseCIDR(strings.TrimSpace(p)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func trusted(ip net.IP) bool {
	for _, n := range trustedNets {
		if ip != nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

var upgrader = websocket.Upgrader{
	ReadBufferSize: 32 * 1024, WriteBufferSize: 64 * 1024,
	// Tickets/agent secrets authenticate the socket; same-origin is enforced
	// for browser sockets in checkOrigin below.
	CheckOrigin:  func(r *http.Request) bool { return true },
	Subprotocols: []string{"guacamole"},
}

func New(cfg *config.Config, db *gorm.DB, v *vault.Vault, signer *auth.Signer, h *hub.Hub, web fs.FS) *API {
	trustedNets = parseCIDRs(cfg.TrustedProxies)
	a := &API{cfg: cfg, db: db, vault: v, signer: signer, tickets: auth.NewTicketStore(), hub: h, mux: http.NewServeMux(), web: web,
		logins: auth.NewFailLimiter(10, 10*time.Minute), tunnels: newTunnelRegistry()}
	a.routes()
	return a
}

func (a *API) Handler() http.Handler { return logRequests(a.mux) }

// ---- helpers ----

type handler func(w http.ResponseWriter, r *http.Request, u *auth.Claims)

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter, v any) { writeJSON(w, 200, v) }

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 2<<20)).Decode(v)
}

func pathID(r *http.Request) uint {
	n, _ := strconv.Atoi(r.PathValue("id"))
	return uint(n)
}

// clientIP returns the real client address. Forwarding headers are used only
// when the direct peer is a trusted proxy, and X-Forwarded-For is walked from
// the right so a client-supplied prefix cannot spoof it.
func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = r.RemoteAddr
	}
	if !trusted(net.ParseIP(h)) {
		return h
	}
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
		parts := strings.Split(xf, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			ip := strings.TrimSpace(parts[i])
			if ip == "" {
				continue
			}
			if !trusted(net.ParseIP(ip)) || i == 0 {
				return ip
			}
		}
	}
	if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); xr != "" {
		return xr
	}
	return h
}

func (a *API) audit(r *http.Request, u *auth.Claims, action, target string, detail any) {
	d := ""
	if detail != nil {
		if s, ok := detail.(string); ok {
			d = s
		} else {
			b, _ := json.Marshal(detail)
			d = string(b)
		}
	}
	l := model.AuditLog{TS: time.Now(), Action: action, Target: target, Detail: d, IP: clientIP(r)}
	if u != nil {
		l.UserID, l.Username = u.UID, u.User
	}
	a.db.Create(&l)
}

func (a *API) claims(r *http.Request) (*auth.Claims, error) {
	h := r.Header.Get("Authorization")
	tok := strings.TrimPrefix(h, "Bearer ")
	if tok == "" || tok == h {
		return nil, errors.New("missing token")
	}
	c, err := a.signer.Verify(tok)
	if err != nil {
		return nil, err
	}
	var u model.User
	if a.db.First(&u, c.UID).Error != nil || u.Disabled {
		return nil, errors.New("user disabled")
	}
	if c.Gen != u.TokenGen {
		return nil, errors.New("token revoked")
	}
	c.Role = u.Role // role changes apply immediately
	return c, nil
}

// authed wraps a handler requiring a valid session and one of roles (empty = any).
func (a *API) authed(h handler, roles ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := a.claims(r)
		if err != nil {
			fail(w, 401, "未登录或会话已过期")
			return
		}
		if len(roles) > 0 {
			allowed := c.Role == model.RoleAdmin
			for _, rl := range roles {
				if rl == c.Role {
					allowed = true
				}
			}
			if !allowed {
				fail(w, 403, "权限不足")
				return
			}
		}
		h(w, r, c)
	}
}

// stepUpOK reports whether the token carries a fresh (10 min) MFA/password re-verification.
func stepUpOK(c *auth.Claims) bool { return c.StepUp > time.Now().Unix() }

// canUseServer: admin, AllServers operator, or explicit grant.
func (a *API) canUseServer(c *auth.Claims, serverID uint) bool {
	if c.Role == model.RoleAdmin {
		return true
	}
	if c.Role != model.RoleOperator {
		return false
	}
	var u model.User
	if a.db.First(&u, c.UID).Error != nil {
		return false
	}
	if u.AllServers {
		return true
	}
	var g model.Grant
	now := time.Now()
	err := a.db.Where("user_id = ? AND server_id = ?", c.UID, serverID).
		Where("(valid_from IS NULL OR valid_from <= ?) AND (valid_to IS NULL OR valid_to >= ?)", now, now).
		First(&g).Error
	return err == nil
}

// visibleServerIDs returns nil for "all".
func (a *API) visibleServerIDs(c *auth.Claims) []uint {
	if c.Role != model.RoleOperator {
		return nil
	}
	var u model.User
	a.db.First(&u, c.UID)
	if u.AllServers {
		return nil
	}
	ids := []uint{}
	a.db.Model(&model.Grant{}).Where("user_id = ?", c.UID).Pluck("server_id", &ids)
	if len(ids) == 0 {
		ids = []uint{0}
	}
	return ids
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(c int) { s.code = c; s.ResponseWriter.WriteHeader(c) }

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		if strings.HasPrefix(r.URL.Path, "/ws/") || strings.HasPrefix(r.URL.Path, "/api/agent/") {
			h.ServeHTTP(w, r) // websockets: don't wrap (needs Hijacker)
			return
		}
		sw := &statusWriter{ResponseWriter: w, code: 200}
		h.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/dashboard" {
			log.Printf("%s %s %d %s", r.Method, r.URL.Path, sw.code, time.Since(start).Round(time.Millisecond))
		}
	})
}

func readBody(r *http.Request) ([]byte, error) {
	defer r.Body.Close()
	return io.ReadAll(io.LimitReader(r.Body, 2<<20))
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func newBody(b []byte) io.ReadCloser { return io.NopCloser(bytes.NewReader(b)) }
