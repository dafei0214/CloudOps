package api

import (
	"net/http/httptest"
	"testing"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
)

func TestRenderScript(t *testing.T) {
	sc := &model.Script{Content: "du -sh {{dir}} {{ dir }} {{other}}", Params: "dir"}
	out, err := renderScript(sc, map[string]string{"dir": "/var/log"})
	if err != nil || out != "du -sh /var/log /var/log {{other}}" {
		t.Fatalf("got %q %v", out, err)
	}
	if _, err := renderScript(sc, map[string]string{}); err == nil {
		t.Fatal("missing param accepted")
	}
	if _, err := renderScript(sc, map[string]string{"dir": "/tmp\nreboot"}); err == nil {
		t.Fatal("newline accepted")
	}
}

func TestAPITokenBlocked(t *testing.T) {
	ro := &auth.Claims{TokenID: 1, ReadOnly: true}
	rw := &auth.Claims{TokenID: 2}
	cases := []struct {
		method, path string
		c            *auth.Claims
		blocked      bool
	}{
		{"GET", "/api/servers", ro, false},
		{"POST", "/api/scripts", ro, true},
		{"POST", "/api/scripts", rw, false},
		{"GET", "/api/me/tokens", rw, true},
		{"POST", "/api/me/stepup", rw, true},
		{"DELETE", "/api/api-tokens/3", rw, true},
		{"GET", "/api/me", ro, false},
	}
	for _, c := range cases {
		r := httptest.NewRequest(c.method, c.path, nil)
		if got := apiTokenBlocked(r, c.c) != ""; got != c.blocked {
			t.Errorf("%s %s blocked=%v", c.method, c.path, got)
		}
	}
}

func TestValidateRule(t *testing.T) {
	r := &model.AlertRule{Metric: "port", Target: " 80, 443 ,"}
	if m := validateRule(r); m != "" || r.Target != "80,443" {
		t.Fatalf("%q %q", m, r.Target)
	}
	if validateRule(&model.AlertRule{Metric: "port", Target: "70000"}) == "" {
		t.Fatal("bad port accepted")
	}
	if validateRule(&model.AlertRule{Metric: "nope"}) == "" {
		t.Fatal("unknown metric accepted")
	}
}
