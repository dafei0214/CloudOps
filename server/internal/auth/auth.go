// Package auth provides password hashing, HMAC-signed session tokens,
// one-time tickets for WebSocket connections, and TOTP MFA.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
)

func HashPassword(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b), err
}

func CheckPassword(hash, p string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p)) == nil
}

func RandomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:n]
}

func SHA256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// Claims carried by a session token.
type Claims struct {
	UID  uint   `json:"uid"`
	User string `json:"usr"`
	Role string `json:"rol"`
	Exp  int64  `json:"exp"`
	Gen  int    `json:"gen"` // must equal User.TokenGen
	// StepUpUntil marks a recent MFA re-verification for high-risk actions.
	StepUp int64 `json:"stp,omitempty"`
	// Set when the request is authenticated by an API token (never signed).
	TokenID  uint `json:"-"`
	ReadOnly bool `json:"-"`
}

type Signer struct{ secret []byte }

func NewSigner(secret string) *Signer { return &Signer{secret: []byte(secret)} }

func (s *Signer) sign(payload string) string {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (s *Signer) Issue(c Claims) string {
	b, _ := json.Marshal(c)
	p := base64.RawURLEncoding.EncodeToString(b)
	return p + "." + s.sign(p)
}

func (s *Signer) Verify(tok string) (*Claims, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 2 {
		return nil, errors.New("malformed token")
	}
	if !hmac.Equal([]byte(s.sign(parts[0])), []byte(parts[1])) {
		return nil, errors.New("bad signature")
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, err
	}
	var c Claims
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if time.Now().Unix() > c.Exp {
		return nil, errors.New("token expired")
	}
	return &c, nil
}

// Ticket is a short-lived, single-use grant to open one connection
// (SSH / RDP / desktop WebSocket, BT panel jump).
type Ticket struct {
	Claims   Claims
	Kind     string
	ServerID uint
	Extra    map[string]string
	Expires  time.Time
}

type TicketStore struct {
	mu sync.Mutex
	m  map[string]*Ticket
}

func NewTicketStore() *TicketStore {
	ts := &TicketStore{m: map[string]*Ticket{}}
	go func() {
		for range time.Tick(time.Minute) {
			ts.mu.Lock()
			for k, v := range ts.m {
				if time.Now().After(v.Expires) {
					delete(ts.m, k)
				}
			}
			ts.mu.Unlock()
		}
	}()
	return ts
}

func (ts *TicketStore) Issue(t *Ticket, ttl time.Duration) string {
	id := RandomString(40)
	t.Expires = time.Now().Add(ttl)
	ts.mu.Lock()
	ts.m[id] = t
	ts.mu.Unlock()
	return id
}

// Take consumes a ticket; it can be used exactly once.
func (ts *TicketStore) Take(id, kind string) (*Ticket, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	t, ok := ts.m[id]
	if !ok {
		return nil, errors.New("ticket not found or already used")
	}
	delete(ts.m, id)
	if time.Now().After(t.Expires) {
		return nil, errors.New("ticket expired")
	}
	if t.Kind != kind {
		return nil, errors.New("ticket kind mismatch")
	}
	return t, nil
}

func NewTOTP(username string) (secret, url string, err error) {
	k, err := totp.Generate(totp.GenerateOpts{Issuer: "CloudOps", AccountName: username})
	if err != nil {
		return "", "", err
	}
	return k.Secret(), k.URL(), nil
}

func CheckTOTP(secret, code string) bool { return totp.Validate(strings.TrimSpace(code), secret) }
