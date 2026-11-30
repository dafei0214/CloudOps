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
	db    *gorm.DB
	hub   *hub.Hub
	mu    sync.Mutex
	since map[key]time.Time
	open  map[key]uint // firing event id
}

func New(db *gorm.DB, h *hub.Hub) *Engine {
	return &Engine{db: db, hub: h, since: map[key]time.Time{}, open: map[key]uint{}}
}

func (e *Engine) Run() {
	// restore open events
	var evs []model.AlertEvent
	e.db.Where("status = ?", "firing").Find(&evs)
	for _, ev := range evs {
		e.open[key{ev.RuleID, ev.ServerID}] = ev.ID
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
			v, ok := e.value(r, s)
			breach := false
			if ok {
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
					ev := model.AlertEvent{RuleID: r.ID, RuleName: r.Name, ServerID: s.ID, ServerName: s.Name, Status: "firing", Value: v, Message: msg}
					e.db.Create(&ev)
					e.open[k] = ev.ID
					go e.notify(r, msg)
				}
			} else {
				delete(e.since, k)
				if id := e.open[k]; id != 0 {
					t := now
					e.db.Model(&model.AlertEvent{}).Where("id = ?", id).Updates(map[string]any{"status": "resolved", "resolved_at": &t})
					delete(e.open, k)
					go e.notify(r, fmt.Sprintf("[恢复] %s · %s 已恢复正常", s.Name, r.Name))
				}
			}
		}
	}
}

func metricName(m string) string {
	return map[string]string{"cpu": "CPU 使用率 %", "mem": "内存使用率 %", "disk": "磁盘使用率 %", "load1": "1 分钟负载",
		"offline": "离线时长（分钟）", "expire_days": "距到期（天）"}[m]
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
