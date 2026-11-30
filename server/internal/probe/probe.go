// Package probe implements site monitoring: periodic HTTP(S) / TCP checks
// and SSL certificate expiry, feeding the platform's alert events.
package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/alert"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/proto"
	"gorm.io/gorm"
)

const (
	failThreshold = 2 // consecutive failures before alerting
	keepDays      = 7
	ruleDown      = "站点监控"
	ruleCert      = "证书到期"
)

type Result struct {
	OK         bool       `json:"ok"`
	LatencyMs  int        `json:"latency_ms"`
	Code       int        `json:"code"`
	Error      string     `json:"error,omitempty"`
	CertExpire *time.Time `json:"cert_expire_at,omitempty"`
	CertIssuer string     `json:"cert_issuer,omitempty"`
	CertError  string     `json:"cert_error,omitempty"`
}

// Validate normalizes and checks a probe definition.
func Validate(p *model.Probe) error {
	p.Name = strings.TrimSpace(p.Name)
	p.Target = strings.TrimSpace(p.Target)
	if p.Name == "" {
		return errors.New("请填写名称")
	}
	switch p.Type {
	case "http":
		u, err := url.Parse(p.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("HTTP 监控的地址必须以 http:// 或 https:// 开头")
		}
	case "tcp":
		host, port, err := net.SplitHostPort(p.Target)
		if err != nil || host == "" || port == "" {
			return errors.New("TCP 监控的地址格式为 主机:端口，如 db.example.com:3306")
		}
	default:
		return errors.New("类型必须是 http 或 tcp")
	}
	if p.Interval < 30 {
		p.Interval = 60
	}
	if p.Interval > 86400 {
		p.Interval = 86400
	}
	if p.Timeout <= 0 || p.Timeout > 60 {
		p.Timeout = 10
	}
	if p.CertWarnDays <= 0 {
		p.CertWarnDays = 15
	}
	return nil
}

// Check runs one probe now.
func Check(p model.Probe) Result {
	timeout := time.Duration(p.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	start := time.Now()
	if p.Type == "tcp" {
		c, err := net.DialTimeout("tcp", p.Target, timeout)
		r := Result{LatencyMs: int(time.Since(start).Milliseconds())}
		if err != nil {
			r.Error = shortErr(err)
			return r
		}
		c.Close()
		r.OK = true
		return r
	}
	return checkHTTP(p, timeout)
}

func checkHTTP(p model.Probe, timeout time.Duration) Result {
	var r Result
	u, _ := url.Parse(p.Target)
	host := u.Hostname()
	var mu sync.Mutex
	// Verify the chain ourselves so an expired or mismatched certificate is
	// reported as such (with its expiry) instead of a bare handshake error.
	tlsCfg := &tls.Config{InsecureSkipVerify: true, VerifyConnection: func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return nil
		}
		leaf := cs.PeerCertificates[0]
		pool := x509.NewCertPool()
		for _, c := range cs.PeerCertificates[1:] {
			pool.AddCert(c)
		}
		mu.Lock()
		defer mu.Unlock()
		if r.CertExpire == nil { // the first handshake is with the target itself (redirects come later)
			_, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: pool})
			exp := leaf.NotAfter
			r.CertExpire = &exp
			r.CertIssuer = issuerName(leaf)
			if err != nil {
				r.CertError = certErr(err, leaf)
			}
		}
		return nil
	}}
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment, TLSClientConfig: tlsCfg, DisableKeepAlives: true,
		DialContext: (&net.Dialer{Timeout: timeout}).DialContext, TLSHandshakeTimeout: timeout, ResponseHeaderTimeout: timeout}
	cl := &http.Client{Transport: tr, Timeout: timeout + 5*time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), timeout+5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, p.Target, nil)
	req.Header.Set("User-Agent", "CloudOps-Monitor/"+proto.Version)
	start := time.Now()
	resp, err := cl.Do(req)
	if err != nil {
		r.LatencyMs = int(time.Since(start).Milliseconds())
		r.Error = shortErr(err)
		return r
	}
	defer resp.Body.Close()
	r.Code = resp.StatusCode
	var body []byte
	if p.Keyword != "" {
		body, _ = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	}
	r.LatencyMs = int(time.Since(start).Milliseconds())
	switch {
	case r.CertError != "":
		r.Error = "SSL 证书无效：" + r.CertError
	case p.ExpectCode > 0 && r.Code != p.ExpectCode:
		r.Error = fmt.Sprintf("状态码 %d，期望 %d", r.Code, p.ExpectCode)
	case p.ExpectCode == 0 && r.Code >= 400:
		r.Error = fmt.Sprintf("状态码 %d", r.Code)
	case p.Keyword != "" && !strings.Contains(string(body), p.Keyword):
		r.Error = fmt.Sprintf("页面未包含关键字「%s」", p.Keyword)
	default:
		r.OK = true
	}
	return r
}

func issuerName(c *x509.Certificate) string {
	if len(c.Issuer.Organization) > 0 {
		return c.Issuer.Organization[0] + " · " + c.Issuer.CommonName
	}
	return c.Issuer.CommonName
}

func certErr(err error, leaf *x509.Certificate) string {
	var inv x509.CertificateInvalidError
	var host x509.HostnameError
	var ua x509.UnknownAuthorityError
	switch {
	case errors.As(err, &inv) && inv.Reason == x509.Expired:
		if time.Now().After(leaf.NotAfter) {
			return "已于 " + leaf.NotAfter.Local().Format("2006-01-02") + " 过期"
		}
		return "尚未生效"
	case errors.As(err, &host):
		return "证书域名与访问地址不匹配"
	case errors.As(err, &ua):
		return "证书不受信任（自签名或缺少中间证书）"
	}
	return err.Error()
}

func shortErr(err error) string {
	s := err.Error()
	var ne net.Error
	switch {
	case errors.As(err, &ne) && ne.Timeout():
		return "连接超时"
	case strings.Contains(s, "connection refused"):
		return "连接被拒绝（端口未监听或被防火墙拦截）"
	case strings.Contains(s, "no such host"):
		return "域名解析失败"
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// ---- engine ----

type Engine struct {
	db *gorm.DB

	mu       sync.Mutex
	next     map[uint]time.Time
	fails    map[uint]int
	down     map[uint]uint // probe -> open 站点监控 event
	cert     map[uint]uint // probe -> open 证书到期 event
	inflight map[uint]bool
	sem      chan struct{}
}

func New(db *gorm.DB) *Engine {
	return &Engine{db: db, next: map[uint]time.Time{}, fails: map[uint]int{}, down: map[uint]uint{}, cert: map[uint]uint{},
		inflight: map[uint]bool{}, sem: make(chan struct{}, 10)}
}

func (e *Engine) Run() {
	// pick up events left open by a previous process so they still resolve
	var open []model.AlertEvent
	e.db.Where("probe_id > 0 AND status = ?", "firing").Find(&open)
	for _, ev := range open {
		if ev.RuleName == ruleCert {
			e.cert[ev.ProbeID] = ev.ID
		} else {
			e.down[ev.ProbeID] = ev.ID
			e.fails[ev.ProbeID] = failThreshold
		}
	}
	tick := time.NewTicker(5 * time.Second)
	prune := time.NewTicker(time.Hour)
	e.prune()
	for {
		select {
		case <-tick.C:
			e.tick()
		case <-prune.C:
			e.prune()
		}
	}
}

func (e *Engine) prune() {
	e.db.Where("ts < ?", time.Now().AddDate(0, 0, -keepDays)).Delete(&model.ProbeResult{})
}

func (e *Engine) tick() {
	var probes []model.Probe
	e.db.Where("enabled = ?", true).Find(&probes)
	now := time.Now()
	for i := range probes {
		p := probes[i]
		e.mu.Lock()
		due := !e.inflight[p.ID] && !now.Before(e.next[p.ID])
		if due {
			e.inflight[p.ID] = true
			e.next[p.ID] = now.Add(time.Duration(p.Interval) * time.Second)
		}
		e.mu.Unlock()
		if !due {
			continue
		}
		go func() {
			e.sem <- struct{}{}
			defer func() {
				<-e.sem
				e.mu.Lock()
				delete(e.inflight, p.ID)
				e.mu.Unlock()
			}()
			e.record(&p, Check(p))
		}()
	}
}

// CheckNow runs a probe immediately and records the result.
func (e *Engine) CheckNow(p *model.Probe) Result {
	r := Check(*p)
	e.record(p, r)
	return r
}

func (e *Engine) record(p *model.Probe, r Result) {
	now := time.Now()
	e.db.Create(&model.ProbeResult{ProbeID: p.ID, TS: now, OK: r.OK, LatencyMs: r.LatencyMs, Code: r.Code, Error: r.Error})
	upd := map[string]any{"last_check_at": &now, "last_ok": r.OK, "last_latency_ms": r.LatencyMs, "last_code": r.Code, "last_error": r.Error}
	if r.CertExpire != nil {
		upd["cert_expire_at"] = r.CertExpire
		upd["cert_issuer"] = r.CertIssuer
	}
	e.db.Model(&model.Probe{}).Where("id = ?", p.ID).Updates(upd)

	e.mu.Lock()
	defer e.mu.Unlock()
	if r.OK {
		e.fails[p.ID] = 0
		if id := e.down[p.ID]; id != 0 {
			e.resolve(id)
			delete(e.down, p.ID)
			go alert.NotifyAll(e.db, fmt.Sprintf("[恢复] %s · %s 已恢复正常（%s，%d ms）", ruleDown, p.Name, p.Target, r.LatencyMs))
		}
	} else {
		e.fails[p.ID]++
		if e.fails[p.ID] >= failThreshold && e.down[p.ID] == 0 {
			msg := fmt.Sprintf("[告警] %s · %s：%s 不可用（%s）", ruleDown, p.Name, p.Target, r.Error)
			ev := model.AlertEvent{RuleName: ruleDown, ServerID: p.ServerID, ServerName: p.Name, ProbeID: p.ID, Status: "firing", Value: float64(r.Code), Message: msg}
			e.db.Create(&ev)
			e.down[p.ID] = ev.ID
			go alert.NotifyAll(e.db, msg)
		}
	}
	if r.CertExpire != nil {
		days := time.Until(*r.CertExpire).Hours() / 24
		if days < float64(p.CertWarnDays) {
			if e.cert[p.ID] == 0 {
				msg := fmt.Sprintf("[告警] %s · %s：SSL 证书将于 %s 到期（剩余 %d 天）", ruleCert, p.Name, r.CertExpire.Local().Format("2006-01-02"), int(math.Floor(days)))
				if days < 0 {
					msg = fmt.Sprintf("[告警] %s · %s：SSL 证书已于 %s 过期", ruleCert, p.Name, r.CertExpire.Local().Format("2006-01-02"))
				}
				ev := model.AlertEvent{RuleName: ruleCert, ServerID: p.ServerID, ServerName: p.Name, ProbeID: p.ID, Status: "firing", Value: days, Message: msg}
				e.db.Create(&ev)
				e.cert[p.ID] = ev.ID
				go alert.NotifyAll(e.db, msg)
			}
		} else if id := e.cert[p.ID]; id != 0 {
			e.resolve(id)
			delete(e.cert, p.ID)
			go alert.NotifyAll(e.db, fmt.Sprintf("[恢复] %s · %s 证书已更新，有效期至 %s", ruleCert, p.Name, r.CertExpire.Local().Format("2006-01-02")))
		}
	}
}

func (e *Engine) resolve(eventID uint) {
	t := time.Now()
	e.db.Model(&model.AlertEvent{}).Where("id = ?", eventID).Updates(map[string]any{"status": "resolved", "resolved_at": &t})
}

// Forget closes a deleted or disabled probe's open events and state.
func (e *Engine) Forget(id uint) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, m := range []map[uint]uint{e.down, e.cert} {
		if ev := m[id]; ev != 0 {
			e.resolve(ev)
			delete(m, id)
		}
	}
	delete(e.fails, id)
	delete(e.next, id)
}

// Reschedule makes an edited probe run on the next tick.
func (e *Engine) Reschedule(id uint) {
	e.mu.Lock()
	delete(e.next, id)
	e.mu.Unlock()
}
