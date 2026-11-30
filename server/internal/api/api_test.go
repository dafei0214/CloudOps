package api

import (
	"net/http/httptest"
	"testing"
)

func TestClientIPTrustedProxyOnly(t *testing.T) {
	trustedNets = parseCIDRs("127.0.0.0/8,10.0.0.0/8")
	cases := []struct{ remote, xff, want string }{
		{"203.0.113.9:5000", "1.1.1.1", "203.0.113.9"},              // untrusted peer: header ignored
		{"127.0.0.1:5000", "198.51.100.7", "198.51.100.7"},          // via local proxy
		{"127.0.0.1:5000", "6.6.6.6, 198.51.100.7", "198.51.100.7"}, // client-forged prefix ignored
		{"10.0.0.5:5000", "198.51.100.7, 10.0.0.2", "198.51.100.7"}, // chain of trusted proxies
		{"127.0.0.1:5000", "", "127.0.0.1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("remote=%s xff=%q: got %s want %s", c.remote, c.xff, got, c.want)
		}
	}
}
