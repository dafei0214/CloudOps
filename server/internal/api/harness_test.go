package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/config"
	"github.com/cloudops/cloudops/internal/hub"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/settings"
	"github.com/cloudops/cloudops/internal/vault"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// testEnv is a full API over a throw-away SQLite database.
type testEnv struct {
	t      *testing.T
	api    *API
	srv    http.Handler
	db     *gorm.DB
	signer *auth.Signer
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "t.db")+"?_pragma=busy_timeout(5000)"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(model.All()...); err != nil {
		t.Fatal(err)
	}
	v, err := vault.Open(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := settings.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{DataDir: dir, DBDriver: "sqlite", TokenTTL: time.Hour, TrustedProxies: "127.0.0.0/8"}
	signer := auth.NewSigner("test-secret")
	a := New(cfg, db, v, signer, hub.New(db), nil, Services{Settings: st})
	return &testEnv{t: t, api: a, srv: a.Handler(), db: db, signer: signer}
}

func (e *testEnv) user(name, role string) (*model.User, string) {
	e.t.Helper()
	h, _ := auth.HashPassword("Passw0rd!x")
	u := &model.User{Username: name, Role: role, PasswordHash: h}
	if err := e.db.Create(u).Error; err != nil {
		e.t.Fatal(err)
	}
	tok := e.signer.Issue(auth.Claims{UID: u.ID, User: u.Username, Role: role, Exp: time.Now().Add(time.Hour).Unix(), StepUp: time.Now().Add(10 * time.Minute).Unix()})
	return u, tok
}

// do sends a request; body may be nil, a []byte, or a value encoded as JSON.
func (e *testEnv) do(tok, method, path string, body any, out any) int {
	e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	r := httptest.NewRequest(method, path, rd)
	r.RemoteAddr = "127.0.0.1:4000"
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, r)
	if out != nil {
		json.Unmarshal(w.Body.Bytes(), out)
	}
	return w.Code
}

func TestMetricHistoryBuckets(t *testing.T) {
	e := newEnv(t)
	_, admin := e.user("root", model.RoleAdmin)
	s := model.Server{Name: "m1", OSType: "linux"}
	e.db.Create(&s)
	start := time.Now().Add(-59 * time.Minute)
	for i := 0; i < 118; i++ { // one point per 30 s
		cpu := 10.0
		if i == 50 {
			cpu = 97 // short spike
		}
		e.db.Create(&model.MetricPoint{ServerID: s.ID, TS: start.Add(time.Duration(i) * 30 * time.Second), CPU: cpu, Mem: 40, NetIn: 1000})
	}
	var res struct {
		Points []histPoint `json:"points"`
	}
	if c := e.do(admin, "GET", fmt.Sprintf("/api/servers/%d/metrics?range=1h", s.ID), nil, &res); c != 200 {
		t.Fatalf("status %d", c)
	}
	if len(res.Points) == 0 || len(res.Points) > 361 {
		t.Fatalf("points %d", len(res.Points))
	}
	peak, maxAvg := 0.0, 0.0
	for _, p := range res.Points {
		if p.CPUMax > peak {
			peak = p.CPUMax
		}
		if p.CPU > maxAvg {
			maxAvg = p.CPU
		}
		if p.Mem != 40 || p.NetIn != 1000 {
			t.Fatalf("bad average %+v", p)
		}
	}
	if peak != 97 {
		t.Fatalf("spike lost: peak %v", peak)
	}
	// 30-day view of the same data: one bucket per 2 h, spike still in cpu_max
	e.do(admin, "GET", fmt.Sprintf("/api/servers/%d/metrics?range=30d", s.ID), nil, &res)
	if len(res.Points) > 2 || res.Points[0].CPUMax != 97 || res.Points[len(res.Points)-1].CPU >= 97 {
		t.Fatalf("30d buckets %+v", res.Points)
	}
}

func TestAccessRequestFlow(t *testing.T) {
	e := newEnv(t)
	_, admin := e.user("root", model.RoleAdmin)
	_, admin2 := e.user("boss", model.RoleAdmin)
	_, ops := e.user("ops", model.RoleOperator)
	s := model.Server{Name: "db-1", OSType: "linux"}
	e.db.Create(&s)
	visible := func() int {
		var list []map[string]any
		e.do(ops, "GET", "/api/servers", nil, &list)
		return len(list)
	}
	if visible() != 0 {
		t.Fatal("operator sees server before approval")
	}
	var ar model.AccessRequest
	if c := e.do(ops, "POST", "/api/access-requests", map[string]any{"server_ids": []uint{s.ID}, "hours": 2, "reason": "工单 OPS-1 排查"}, &ar); c != 200 || ar.Status != "pending" {
		t.Fatalf("create %d %+v", c, ar)
	}
	var mine model.AccessRequest
	e.do(admin, "POST", "/api/access-requests", map[string]any{"server_ids": []uint{s.ID}, "hours": 1, "reason": "self request"}, &mine)
	if c := e.do(admin, "POST", fmt.Sprintf("/api/access-requests/%d/approve", mine.ID), map[string]any{}, nil); c != 403 {
		t.Fatalf("self approval allowed: %d", c)
	}
	if c := e.do(admin2, "POST", fmt.Sprintf("/api/access-requests/%d/approve", ar.ID), map[string]any{"hours": 1}, nil); c != 200 {
		t.Fatalf("approve %d", c)
	}
	if c := e.do(admin2, "POST", fmt.Sprintf("/api/access-requests/%d/approve", ar.ID), map[string]any{}, nil); c != 409 {
		t.Fatalf("double approve %d", c)
	}
	if visible() != 1 {
		t.Fatal("operator does not see server after approval")
	}
	// permanent grants edited by an admin must not wipe the temporary one
	e.do(admin, "PUT", fmt.Sprintf("/api/users/%d/grants", ar.UserID), map[string]any{"server_ids": []uint{}}, nil)
	if visible() != 1 {
		t.Fatal("temporary grant removed by setGrants")
	}
	if c := e.do(admin, "POST", fmt.Sprintf("/api/access-requests/%d/revoke", ar.ID), nil, nil); c != 200 {
		t.Fatalf("revoke %d", c)
	}
	if visible() != 0 {
		t.Fatal("operator still sees server after revoke")
	}
}

func TestAPITokenAuth(t *testing.T) {
	e := newEnv(t)
	_, admin := e.user("root", model.RoleAdmin)
	var created struct {
		Token string         `json:"token"`
		Item  model.APIToken `json:"item"`
	}
	if c := e.do(admin, "POST", "/api/me/tokens", map[string]any{"name": "ci", "read_only": true, "days": 1}, &created); c != 200 || created.Token == "" {
		t.Fatalf("create %d", c)
	}
	var stored model.APIToken
	e.db.First(&stored, created.Item.ID)
	if stored.Hash == created.Token || stored.Hash != auth.SHA256Hex(created.Token) {
		t.Fatal("token not stored as hash")
	}
	ro := created.Token
	if c := e.do(ro, "GET", "/api/servers", nil, nil); c != 200 {
		t.Fatalf("read-only GET %d", c)
	}
	if c := e.do(ro, "POST", "/api/scripts", map[string]any{"name": "x", "content": "y"}, nil); c != 403 {
		t.Fatalf("read-only POST %d", c)
	}
	if c := e.do(ro, "GET", "/api/me/tokens", nil, nil); c != 403 {
		t.Fatalf("token managing tokens %d", c)
	}
	e.do(admin, "POST", "/api/me/tokens", map[string]any{"name": "rw", "days": 0, "allow_ips": "10.0.0.0/8"}, &created)
	if c := e.do(created.Token, "GET", "/api/servers", nil, nil); c != 401 {
		t.Fatalf("IP-restricted token from 127.0.0.1: %d", c)
	}
	e.db.Model(&model.APIToken{}).Where("id = ?", stored.ID).Update("expires_at", time.Now().Add(-time.Minute))
	if c := e.do(ro, "GET", "/api/servers", nil, nil); c != 401 {
		t.Fatalf("expired token %d", c)
	}
}

func TestSilenceAndRuleValidation(t *testing.T) {
	e := newEnv(t)
	_, admin := e.user("root", model.RoleAdmin)
	now := time.Now()
	cases := []struct {
		body map[string]any
		want int
	}{
		{map[string]any{"reason": "", "ends_at": now.Add(time.Hour)}, 400},
		{map[string]any{"reason": "发版", "ends_at": now.Add(-time.Hour)}, 400},
		{map[string]any{"reason": "发版", "ends_at": now.Add(40 * 24 * time.Hour)}, 400},
		{map[string]any{"reason": "发版", "ends_at": now.Add(time.Hour)}, 200},
	}
	for i, c := range cases {
		if got := e.do(admin, "POST", "/api/alert-silences", c.body, nil); got != c.want {
			t.Errorf("silence case %d: %d want %d", i, got, c.want)
		}
	}
	if c := e.do(admin, "POST", "/api/alert-rules", map[string]any{"name": "p", "metric": "port", "target": "80,x"}, nil); c != 400 {
		t.Errorf("bad port rule accepted: %d", c)
	}
	var r model.AlertRule
	if c := e.do(admin, "POST", "/api/alert-rules", map[string]any{"name": "p", "metric": "process", "target": " nginx , mysqld ", "enabled": true}, &r); c != 200 || r.Target != "nginx,mysqld" {
		t.Errorf("process rule %d %q", c, r.Target)
	}
}

func TestRetention(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	old, recent := now.AddDate(0, 0, -400), now.AddDate(0, 0, -10)
	e.db.Create(&model.AuditLog{TS: old, Action: "login"})
	e.db.Create(&model.AuditLog{TS: recent, Action: "login"})
	dir := e.api.recDir()
	oldRec, newRec := filepath.Join(dir, "old.cast"), filepath.Join(dir, "new.cast")
	os.WriteFile(oldRec, []byte("x"), 0o600)
	os.WriteFile(newRec, []byte("y"), 0o600)
	outside := filepath.Join(e.api.cfg.DataDir, "master.key") // never touched even if a row points at it
	s1 := model.Session{StartedAt: now.AddDate(0, 0, -200), RecordingPath: oldRec}
	s2 := model.Session{StartedAt: recent, RecordingPath: newRec}
	s3 := model.Session{StartedAt: now.AddDate(0, 0, -300), RecordingPath: outside}
	e.db.Create(&s1)
	e.db.Create(&s2)
	e.db.Create(&s3)
	e.db.Create(&model.CommandLog{SessionID: s1.ID, TS: old, Input: "ls"})
	r := e.api.applyRetention(now)
	if r.Audit != 1 || r.Commands != 1 || r.Recordings != 2 {
		t.Fatalf("result %+v", r)
	}
	if _, err := os.Stat(oldRec); !os.IsNotExist(err) {
		t.Fatal("old recording kept")
	}
	if _, err := os.Stat(newRec); err != nil {
		t.Fatal("recent recording deleted")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("file outside recordings dir deleted")
	}
	var n int64
	e.db.Model(&model.Session{}).Count(&n)
	if n != 3 {
		t.Fatal("session rows must stay")
	}
	// 0 = keep forever
	e.api.set.Set(map[string]string{settings.AuditKeepDays: "0"})
	e.db.Create(&model.AuditLog{TS: old, Action: "login"})
	if r := e.api.applyRetention(now); r.Audit != 0 {
		t.Fatal("keep-forever deleted audit logs")
	}
}
