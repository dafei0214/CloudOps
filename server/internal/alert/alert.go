// Package alert evaluates alert rules against live metrics and sends
// notifications to WeCom / DingTalk / Feishu / generic webhooks.
package alert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/hub"
	"github.com/cloudops/cloudops/internal/model"
	"gorm.io/gorm"
)

type key struct{ rule, server uint }

type Engine struct {
	db       *gorm.DB
	hub      *hub.Hub
	mu       sync.Mutex
	since    map[key]time.Time
	open     map[key]uint // firing event id
	silenced map[key]bool // firing event was raised during a silence

	cmu      sync.Mutex
	checks   map[uint]*watchCache // process / port check results per server
	inflight map[uint]bool
}

// watchCache holds the latest agent answer for process / port rules.
type watchCache struct {
	at    time.Time
	err   error
	Procs map[string]int  `json:"procs"`
	Ports map[string]bool `json:"ports"`
}

func New(db *gorm.DB, h *hub.Hub) *Engine {
	return &Engine{db: db, hub: h, since: map[key]time.Time{}, open: map[key]uint{}, silenced: map[key]bool{},
		checks: map[uint]*watchCache{}, inflight: map[uint]bool{}}
}

func (e *Engine) Run() {
	// restore open events
	var evs []model.AlertEvent
	e.db.Where("status = ? AND probe_id = 0", "firing").Find(&evs)
	for _, ev := range evs {
		k := key{ev.RuleID, ev.ServerID}
		e.open[k] = ev.ID
		e.silenced[k] = ev.Silenced
	}
	for range time.Tick(15 * time.Second) {
		e.evaluate()
	}
}

func parseIDs(s string) map[uint]bool {
	out := map[uint]bool{}
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out[uint(n)] = true
		}
	}
	return out
}

// Targets splits a rule target list ("nginx, php-fpm" / "80,443").
func Targets(t string) []string {
	var out []string
	for _, p := range strings.Split(t, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// refreshChecks asks agents for process / port state, at most every 30 s
// per server, without blocking the evaluation loop.
func (e *Engine) refreshChecks(rules []model.AlertRule, servers []model.Server) {
	type need struct {
		procs map[string]bool
		ports map[int]bool
	}
	needs := map[uint]*need{}
	for _, r := range rules {
		if r.Metric != "process" && r.Metric != "port" {
			continue
		}
		scope := parseIDs(r.ServerIDs)
		for _, s := range servers {
			if len(scope) > 0 && !scope[s.ID] {
				continue
			}
			n := needs[s.ID]
			if n == nil {
				n = &need{map[string]bool{}, map[int]bool{}}
				needs[s.ID] = n
			}
			for _, t := range Targets(r.Target) {
				if r.Metric == "process" {
					n.procs[t] = true
				} else if p, err := strconv.Atoi(t); err == nil && p > 0 && p < 65536 {
					n.ports[p] = true
				}
			}
		}
	}
	e.cmu.Lock()
	defer e.cmu.Unlock()
	for id, n := range needs {
		if !e.hub.Live(id).Online || e.inflight[id] {
			continue
		}
		if c := e.checks[id]; c != nil && time.Since(c.at) < 30*time.Second {
			continue
		}
		args := map[string]any{"procs": keys(n.procs), "ports": keys(n.ports)}
		e.inflight[id] = true
		go func(id uint) {
			c := &watchCache{}
			raw, err := e.hub.Op(id, "watch.check", args, 20*time.Second)
			if err == nil {
				err = json.Unmarshal(raw, c)
			}
			c.at, c.err = time.Now(), err
			e.cmu.Lock()
			e.checks[id] = c
			delete(e.inflight, id)
			e.cmu.Unlock()
		}(id)
	}
}

func keys[K comparable](m map[K]bool) []K {
	out := make([]K, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// watchValue returns how many targets are down and their names. ok=false
// when there is no fresh answer (agent offline, too old to support the op).
func (e *Engine) watchValue(r *model.AlertRule, s *model.Server) (float64, string, bool) {
	e.cmu.Lock()
	c := e.checks[s.ID]
	e.cmu.Unlock()
	if c == nil || c.err != nil || time.Since(c.at) > 2*time.Minute || !e.hub.Live(s.ID).Online {
		return 0, "", false
	}
	var down []string
	for _, t := range Targets(r.Target) {
		if r.Metric == "process" {
			n, seen := c.Procs[t]
			if seen && n == 0 {
				down = append(down, t)
			}
		} else if up, seen := c.Ports[t]; seen && !up {
			down = append(down, t)
		}
	}
	return float64(len(down)), strings.Join(down, ", "), true
}

func (e *Engine) value(r *model.AlertRule, s *model.Server) (float64, bool) {
	live := e.hub.Live(s.ID)
	switch r.Metric {
	case "offline":
		if live.Online {
			return 0, false
		}
		if s.LastSeenAt == nil {
			return 0, false // never connected: not an outage
		}
		mins := time.Since(*s.LastSeenAt).Minutes()
		return mins, true
	case "expire_days":
		if s.ExpireAt == nil {
			return 0, false
		}
		return time.Until(*s.ExpireAt).Hours() / 24, true
	}
	if !live.Online || live.Metrics == nil {
		return 0, false
	}
	m := live.Metrics
	switch r.Metric {
	case "cpu":
		return m.CPU, true
	case "mem":
		return hub.MemPct(m), true
	case "disk":
		return hub.MaxDisk(m), true
	case "load1":
		return m.Load1, true
	}
	return 0, false
}

func (e *Engine) evaluate() {
	var rules []model.AlertRule
	e.db.Where("enabled = ?", true).Find(&rules)
	var servers []model.Server
	e.db.Find(&servers)
	now := time.Now()
	e.refreshChecks(rules, servers)
	var silences []model.AlertSilence
	e.db.Where("starts_at <= ? AND ends_at > ?", now, now).Find(&silences)
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range rules {
		r := &rules[i]
		scope := parseIDs(r.ServerIDs)
		for j := range servers {
			s := &servers[j]
			if len(scope) > 0 && !scope[s.ID] {
				continue
			}
			k := key{r.ID, s.ID}
			var v float64
			var ok bool
			detail := ""
			watch := r.Metric == "process" || r.Metric == "port"
			if watch {
				v, detail, ok = e.watchValue(r, s)
			} else {
				v, ok = e.value(r, s)
			}
			breach := false
			if watch {
				breach = ok && v > 0
			} else if ok {
				// offline: threshold is minutes; duration ignored
				if r.Op == "<" {
					breach = v < r.Threshold
				} else {
					breach = v > r.Threshold
				}
			}
			if breach {
				if _, seen := e.since[k]; !seen {
					e.since[k] = now
				}
				held := now.Sub(e.since[k]) >= time.Duration(r.Duration)*time.Second
				if held && e.open[k] == 0 {
					msg := fmt.Sprintf("[告警] %s · %s：%s 当前值 %.1f（阈值 %s %.1f）", s.Name, r.Name, metricName(r.Metric), v, r.Op, r.Threshold)
					if r.Metric == "process" {
						msg = fmt.Sprintf("[告警] %s · %s：进程未运行：%s", s.Name, r.Name, detail)
					} else if r.Metric == "port" {
						msg = fmt.Sprintf("[告警] %s · %s：端口未监听：%s", s.Name, r.Name, detail)
					}
					quiet := Silenced(silences, r.ID, s.ID)
					ev := model.AlertEvent{RuleID: r.ID, RuleName: r.Name, ServerID: s.ID, ServerName: s.Name, Status: "firing", Value: v, Message: msg, Silenced: quiet}
					e.db.Create(&ev)
					e.open[k] = ev.ID
					e.silenced[k] = quiet
					if !quiet {
						go e.notify(r, msg)
					}
				}
			} else if !ok && watch && e.open[k] != 0 {
				// no fresh answer for a firing process / port alert: keep it open
			} else {
				delete(e.since, k)
				if id := e.open[k]; id != 0 {
					t := now
					e.db.Model(&model.AlertEvent{}).Where("id = ?", id).Updates(map[string]any{"status": "resolved", "resolved_at": &t})
					delete(e.open, k)
					quiet := e.silenced[k] || Silenced(silences, r.ID, s.ID)
					delete(e.silenced, k)
					if !quiet {
						go e.notify(r, fmt.Sprintf("[恢复] %s · %s 已恢复正常", s.Name, r.Name))
					}
				}
			}
		}
	}
}

// Silenced reports whether an active maintenance window covers rule/server.
func Silenced(list []model.AlertSilence, ruleID, serverID uint) bool {
	for _, si := range list {
		rs, ss := parseIDs(si.RuleIDs), parseIDs(si.ServerIDs)
		if (len(rs) == 0 || rs[ruleID]) && (len(ss) == 0 || ss[serverID]) {
			return true
		}
	}
	return false
}

func metricName(m string) string {
	return map[string]string{"cpu": "CPU 使用率 %", "mem": "内存使用率 %", "disk": "磁盘使用率 %", "load1": "1 分钟负载",
		"offline": "离线时长（分钟）", "expire_days": "距到期（天）", "process": "进程", "port": "端口"}[m]
}

func (e *Engine) notify(r *model.AlertRule, msg string) {
	var chans []model.NotifyChannel
	q := e.db.Where("enabled = ?", true)
	if ids := parseIDs(r.ChannelIDs); len(ids) > 0 {
		list := []uint{}
		for id := range ids {
			list = append(list, id)
		}
		q = q.Where("id IN ?", list)
	}
	q.Find(&chans)
	for _, c := range chans {
		if err := Send(c, msg); err != nil {
			log.Printf("notify %s failed: %v", c.Name, err)
		}
	}
}

// Send posts msg to a channel using the channel's expected payload format.
func Send(c model.NotifyChannel, msg string) error {
	var body any
	switch c.Type {
	case "wecom":
		body = map[string]any{"msgtype": "text", "text": map[string]string{"content": msg}}
	case "dingtalk":
		body = map[string]any{"msgtype": "text", "text": map[string]string{"content": msg}}
	case "feishu":
		body = map[string]any{"msg_type": "text", "content": map[string]string{"text": msg}}
	default:
		body = map[string]any{"text": msg, "time": time.Now().Format(time.RFC3339)}
	}
	b, _ := json.Marshal(body)
	cl := &http.Client{Timeout: 10 * time.Second}
	resp, err := cl.Post(c.URL, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("http %d", resp.StatusCode)
	}
	return nil
}

// NotifyAll sends msg to every enabled channel (scheduled-task failures,
// site monitoring). Messages should contain 告警 or 恢复 so DingTalk
// keyword-protected robots accept them.
func NotifyAll(db *gorm.DB, msg string) {
	var chans []model.NotifyChannel
	db.Where("enabled = ?", true).Find(&chans)
	for _, c := range chans {
		if err := Send(c, msg); err != nil {
			log.Printf("notify %s failed: %v", c.Name, err)
		}
	}
}
