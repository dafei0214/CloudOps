package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cloudops/cloudops/internal/alert"
	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
)

// validateRule checks process / port targets before the generic CRUD saves.
func validateRule(rule *model.AlertRule) string {
	switch rule.Metric {
	case "process", "port":
		ts := alert.Targets(rule.Target)
		if len(ts) == 0 {
			return "请填写要监控的进程名或端口"
		}
		if rule.Metric == "port" {
			for _, t := range ts {
				if p, err := strconv.Atoi(t); err != nil || p < 1 || p > 65535 {
					return "端口格式错误：" + t
				}
			}
		}
		rule.Target = strings.Join(ts, ",")
	case "cpu", "mem", "disk", "load1", "offline", "expire_days":
		rule.Target = ""
	default:
		return "未知指标"
	}
	return ""
}

func (a *API) saveRule(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var rule model.AlertRule
	id := pathID(r)
	if id != 0 && a.db.First(&rule, id).Error != nil {
		fail(w, 404, "not found")
		return
	}
	base := rule.Base
	if err := decode(r, &rule); err != nil {
		fail(w, 400, err.Error())
		return
	}
	rule.Base = base
	if m := validateRule(&rule); m != "" {
		fail(w, 400, m)
		return
	}
	if err := a.db.Save(&rule).Error; err != nil {
		fail(w, 400, err.Error())
		return
	}
	act := "create_AlertRule"
	if id != 0 {
		act = "update_AlertRule"
	}
	a.audit(r, c, act, rule.Name, rule)
	ok(w, rule)
}

func (a *API) alertEvents(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var evs []model.AlertEvent
	q := a.db.Order("id desc").Limit(200)
	switch st := r.URL.Query().Get("status"); st {
	case "firing", "resolved":
		q = q.Where("status = ?", st)
	case "unacked":
		q = q.Where("status = ? AND ack_at IS NULL", "firing")
	}
	q.Find(&evs)
	ok(w, evs)
}

// ackEvent marks a firing alert as being handled ("认领"), so the team sees
// someone is on it.
func (a *API) ackEvent(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var body struct {
		Note string `json:"note"`
	}
	decode(r, &body)
	var ev model.AlertEvent
	if a.db.First(&ev, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	if ev.AckAt != nil {
		fail(w, 409, "该告警已由 "+ev.AckBy+" 认领")
		return
	}
	now := time.Now()
	note := []rune(strings.TrimSpace(body.Note))
	if len(note) > 200 {
		note = note[:200]
	}
	a.db.Model(&ev).Updates(map[string]any{"ack_by": c.User, "ack_at": &now, "ack_note": string(note)})
	a.audit(r, c, "alert_ack", ev.ServerName+" · "+ev.RuleName, map[string]any{"event": ev.ID, "note": string(note)})
	ok(w, map[string]bool{"ok": true})
}

func (a *API) listSilences(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var list []model.AlertSilence
	q := a.db.Order("ends_at desc").Limit(100)
	if r.URL.Query().Get("all") == "" {
		q = q.Where("ends_at > ?", time.Now().Add(-7*24*time.Hour))
	}
	q.Find(&list)
	ok(w, list)
}

func (a *API) createSilence(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var s model.AlertSilence
	if err := decode(r, &s); err != nil {
		fail(w, 400, err.Error())
		return
	}
	s.Base = model.Base{}
	s.CreatedBy = c.User
	if s.StartsAt.IsZero() {
		s.StartsAt = time.Now()
	}
	if !s.EndsAt.After(s.StartsAt) {
		fail(w, 400, "结束时间必须晚于开始时间")
		return
	}
	if s.EndsAt.Sub(s.StartsAt) > 31*24*time.Hour {
		fail(w, 400, "静默时长不能超过 31 天")
		return
	}
	if strings.TrimSpace(s.Reason) == "" {
		fail(w, 400, "请填写原因（如：版本发布、机房维护）")
		return
	}
	a.db.Create(&s)
	a.audit(r, c, "alert_silence", s.Reason, s)
	ok(w, s)
}

// endSilence stops a window early (kept for history).
func (a *API) endSilence(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var s model.AlertSilence
	if a.db.First(&s, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	now := time.Now()
	if s.EndsAt.After(now) {
		upd := map[string]any{"ends_at": now}
		if s.StartsAt.After(now) {
			upd["starts_at"] = now
		}
		a.db.Model(&s).Updates(upd)
	}
	a.audit(r, c, "alert_silence_end", s.Reason, map[string]uint{"id": s.ID})
	ok(w, map[string]bool{"ok": true})
}
