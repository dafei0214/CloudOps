package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/cloudops/cloudops/internal/alert"
	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/hub"
	"github.com/cloudops/cloudops/internal/model"
)

type serverView struct {
	model.Server
	Live hub.Live `json:"live"`
}

func (a *API) serverQuery(c *auth.Claims) []model.Server {
	var list []model.Server
	q := a.db.Order("group_id, name")
	if ids := a.visibleServerIDs(c); ids != nil {
		q = q.Where("id IN ?", ids)
	}
	q.Find(&list)
	return list
}

func (a *API) listServers(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	list := a.serverQuery(c)
	out := make([]serverView, 0, len(list))
	for _, s := range list {
		l := a.hub.Live(s.ID)
		if l.Metrics != nil {
			m := *l.Metrics
			m.TopProcs, m.Services = nil, nil // keep list payload small
			l.Metrics = &m
		}
		out = append(out, serverView{Server: s, Live: l})
	}
	ok(w, out)
}

func (a *API) getServer(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var s model.Server
	if a.db.First(&s, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	if c.Role == model.RoleOperator && !a.canUseServer(c, s.ID) {
		fail(w, 403, "无权访问该服务器")
		return
	}
	var apps []model.Application
	a.db.Where("server_id = ?", s.ID).Find(&apps)
	creds := []model.Credential{}
	if c.Role == model.RoleAdmin || c.Role == model.RoleOperator {
		a.db.Where("server_id = ?", s.ID).Find(&creds)
	}
	ok(w, map[string]any{"server": serverView{Server: s, Live: a.hub.Live(s.ID)}, "apps": apps, "credentials": creds})
}

func (a *API) createServer(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var s model.Server
	if decode(r, &s) != nil || s.Name == "" {
		fail(w, 400, "名称必填")
		return
	}
	s.Base = model.Base{}
	s.AgentSecretHash = ""
	defaults(&s)
	if err := a.db.Create(&s).Error; err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.audit(r, c, "server_create", s.Name, nil)
	ok(w, s)
}

func defaults(s *model.Server) {
	if s.OSType == "" {
		s.OSType = "linux"
	}
	if s.SSHPort == 0 {
		s.SSHPort = 22
	}
	if s.RDPPort == 0 {
		s.RDPPort = 3389
	}
}

func (a *API) updateServer(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var s model.Server
	if a.db.First(&s, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	keep := s
	if decode(r, &s) != nil {
		fail(w, 400, "bad request")
		return
	}
	s.Base, s.AgentSecretHash, s.LastSeenAt = keep.Base, keep.AgentSecretHash, keep.LastSeenAt
	defaults(&s)
	a.db.Save(&s)
	a.audit(r, c, "server_update", s.Name, nil)
	ok(w, s)
}

func (a *API) deleteServer(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	var s model.Server
	if a.db.First(&s, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	a.db.Delete(&s)
	a.db.Where("server_id = ?", s.ID).Delete(&model.MetricPoint{})
	a.audit(r, c, "server_delete", s.Name, nil)
	ok(w, map[string]bool{"ok": true})
}

func (a *API) serverMetrics(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	id := pathID(r)
	if c.Role == model.RoleOperator && !a.canUseServer(c, id) {
		fail(w, 403, "无权访问")
		return
	}
	rng := r.URL.Query().Get("range")
	if rng == "" || rng == "live" {
		ok(w, map[string]any{"kind": "live", "points": a.hub.History(id)})
		return
	}
	dur := map[string]time.Duration{"1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}[rng]
	if dur == 0 {
		dur = 24 * time.Hour
	}
	var pts []model.MetricPoint
	a.db.Where("server_id = ? AND ts >= ?", id, time.Now().Add(-dur)).Order("ts").Find(&pts)
	// downsample to <= 360 points
	if n := len(pts); n > 360 {
		step := n / 360
		out := make([]model.MetricPoint, 0, 361)
		for i := 0; i < n; i += step {
			out = append(out, pts[i])
		}
		pts = out
	}
	ok(w, map[string]any{"kind": "history", "points": pts})
}

func (a *API) serverExec(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
		IDs     []uint `json:"server_ids"` // batch; falls back to path id
	}
	if decode(r, &req) != nil || strings.TrimSpace(req.Command) == "" {
		fail(w, 400, "命令不能为空")
		return
	}
	if req.Timeout <= 0 || req.Timeout > 600 {
		req.Timeout = 60
	}
	ids := req.IDs
	if len(ids) == 0 {
		ids = []uint{pathID(r)}
	}
	type res struct {
		ServerID uint   `json:"server_id"`
		ExitCode int    `json:"exit_code"`
		Output   string `json:"output"`
		Error    string `json:"error,omitempty"`
	}
	results := make([]res, len(ids))
	done := make(chan struct{}, len(ids))
	for i, id := range ids {
		go func(i int, id uint) {
			out, err := a.hub.Exec(id, req.Command, time.Duration(req.Timeout)*time.Second)
			results[i] = res{ServerID: id, ExitCode: out.ExitCode, Output: out.Output, Error: out.Error}
			if err != nil {
				results[i].Error = err.Error()
			}
			done <- struct{}{}
		}(i, id)
	}
	for range ids {
		<-done
	}
	a.audit(r, c, "exec", fmt.Sprint(ids), req.Command)
	ok(w, results)
}

func (a *API) dashboard(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	list := a.serverQuery(c)
	type card struct {
		ID      uint       `json:"id"`
		Name    string     `json:"name"`
		OSType  string     `json:"os_type"`
		OS      string     `json:"os"`
		IP      string     `json:"ip"`
		Online  bool       `json:"online"`
		CPU     float64    `json:"cpu"`
		Mem     float64    `json:"mem"`
		Disk    float64    `json:"disk"`
		NetIn   float64    `json:"net_in"`
		NetOut  float64    `json:"net_out"`
		Load1   float64    `json:"load1"`
		Uptime  uint64     `json:"uptime"`
		Expire  *time.Time `json:"expire_at"`
		Group   uint       `json:"group_id"`
		Desktop bool       `json:"desktop"`
	}
	cards := []card{}
	online, offline, unreg := 0, 0, 0
	var totIn, totOut float64
	for _, s := range list {
		l := a.hub.Live(s.ID)
		cd := card{ID: s.ID, Name: s.Name, OSType: s.OSType, OS: s.OSVersion, IP: s.PublicIP, Online: l.Online, Expire: s.ExpireAt, Group: s.GroupID, Desktop: l.Desktop}
		if cd.IP == "" {
			cd.IP = s.PrivateIP
		}
		if l.Online && l.Metrics != nil {
			m := l.Metrics
			cd.CPU, cd.Mem, cd.Disk, cd.NetIn, cd.NetOut, cd.Load1, cd.Uptime = m.CPU, hub.MemPct(m), hub.MaxDisk(m), m.NetIn, m.NetOut, m.Load1, m.Uptime
			totIn += m.NetIn
			totOut += m.NetOut
		}
		switch {
		case l.Online:
			online++
		case s.AgentSecretHash == "":
			unreg++
		default:
			offline++
		}
		cards = append(cards, cd)
	}
	sort.SliceStable(cards, func(i, j int) bool { return cards[i].Online && !cards[j].Online })
	var firing int64
	a.db.Model(&model.AlertEvent{}).Where("status = ?", "firing").Count(&firing)
	var recentAlerts []model.AlertEvent
	a.db.Order("id desc").Limit(8).Find(&recentAlerts)
	var recentSessions []model.Session
	a.db.Order("id desc").Limit(8).Find(&recentSessions)
	expiring := 0
	for _, s := range list {
		if s.ExpireAt != nil && time.Until(*s.ExpireAt) < 15*24*time.Hour {
			expiring++
		}
	}
	ok(w, map[string]any{
		"total": len(list), "online": online, "offline": offline, "unregistered": unreg, "firing": firing,
		"expiring": expiring, "net_in": totIn, "net_out": totOut,
		"cards": cards, "alerts": recentAlerts, "sessions": recentSessions,
	})
}

func (a *API) alertEvents(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var evs []model.AlertEvent
	q := a.db.Order("id desc").Limit(200)
	if st := r.URL.Query().Get("status"); st != "" {
		q = q.Where("status = ?", st)
	}
	q.Find(&evs)
	ok(w, evs)
}

func (a *API) testChannel(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var ch model.NotifyChannel
	if a.db.First(&ch, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	if err := alert.Send(ch, "[CloudOps] 测试通知："+time.Now().Format("2006-01-02 15:04:05")); err != nil {
		fail(w, 502, "发送失败："+err.Error())
		return
	}
	ok(w, map[string]bool{"ok": true})
}
