package probe

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cloudops/cloudops/internal/model"
)

func TestHTTPChecks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down" {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, "<html>Welcome to CloudOps</html>")
	}))
	defer srv.Close()
	cases := []struct {
		p    model.Probe
		ok   bool
		want string
	}{
		{model.Probe{Type: "http", Target: srv.URL}, true, ""},
		{model.Probe{Type: "http", Target: srv.URL, Keyword: "CloudOps"}, true, ""},
		{model.Probe{Type: "http", Target: srv.URL, Keyword: "missing"}, false, "关键字"},
		{model.Probe{Type: "http", Target: srv.URL + "/down"}, false, "503"},
		{model.Probe{Type: "http", Target: srv.URL, ExpectCode: 201}, false, "期望 201"},
		{model.Probe{Type: "tcp", Target: strings.TrimPrefix(srv.URL, "http://")}, true, ""},
		{model.Probe{Type: "tcp", Target: "127.0.0.1:1", Timeout: 2}, false, "拒绝"},
	}
	for _, c := range cases {
		r := Check(c.p)
		if r.OK != c.ok || !strings.Contains(r.Error, c.want) {
			t.Fatalf("%+v -> %+v", c.p, r)
		}
	}
}

// selfSigned returns a TLS cert for 127.0.0.1 valid in [from, to].
func selfSigned(t *testing.T, from, to time.Time) tls.Certificate {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"}, Issuer: pkix.Name{CommonName: "test"},
		NotBefore: from, NotAfter: to, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestCertificateCapture(t *testing.T) {
	exp := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{selfSigned(t, exp.Add(-90*24*time.Hour), exp)}}
	srv.StartTLS()
	defer srv.Close()
	r := Check(model.Probe{Type: "http", Target: srv.URL})
	if r.OK || r.CertExpire == nil || !r.CertExpire.Equal(exp) || !strings.Contains(r.Error, "过期") {
		t.Fatalf("expired cert: %+v", r)
	}
	// valid dates but self-signed: untrusted, expiry still captured
	srv2 := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv2.TLS = &tls.Config{Certificates: []tls.Certificate{selfSigned(t, time.Now().Add(-time.Hour), time.Now().Add(10*24*time.Hour))}}
	srv2.StartTLS()
	defer srv2.Close()
	r = Check(model.Probe{Type: "http", Target: srv2.URL})
	if r.OK || r.CertExpire == nil || !strings.Contains(r.Error, "不受信任") {
		t.Fatalf("self-signed: %+v", r)
	}
}

func TestValidate(t *testing.T) {
	p := model.Probe{Name: " 官网 ", Type: "http", Target: "https://example.com", Interval: 5}
	if err := Validate(&p); err != nil || p.Interval != 60 || p.Timeout != 10 || p.CertWarnDays != 15 || p.Name != "官网" {
		t.Fatalf("%+v %v", p, err)
	}
	for _, bad := range []model.Probe{{Name: "x", Type: "http", Target: "example.com"}, {Name: "x", Type: "tcp", Target: "example.com"},
		{Name: "x", Type: "ping", Target: "1.1.1.1"}, {Type: "http", Target: "https://a.b"}} {
		if Validate(&bad) == nil {
			t.Fatalf("%+v accepted", bad)
		}
	}
}
