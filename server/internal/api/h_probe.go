package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/probe"
)

type probeView struct {
	model.Probe
	Uptime24h *float64 `json:"uptime_24h"` // % of successful checks
	Checks24h int      `json:"checks_24h"`
}

func (a *API) listProbes(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var probes []model.Probe
	a.db.Order("id").Find(&probes)
	type agg struct {
		ProbeID uint
		Total   int
		Good    int
	}
	var rows []agg
	a.db.Model(&model.ProbeResult{}).Select("probe_id, COUNT(*) AS total, SUM(CASE WHEN ok THEN 1 ELSE 0 END) AS good").
		Where("ts >= ?", time.Now().Add(-24*time.Hour)).Group("probe_id").Scan(&rows)
	byID := map[uint]agg{}
	for _, x := range rows {
		byID[x.ProbeID] = x
	}
	out := make([]probeView, len(probes))
	for i, p := range probes {
		out[i] = probeView{Probe: p}
		if x, ok := byID[p.ID]; ok && x.Total > 0 {
			u := float64(x.Good) * 100 / float64(x.Total)
			out[i].Uptime24h, out[i].Checks24h = &u, x.Total
		}
	}
	ok(w, out)
}

func (a *API) saveProbe(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var p model.Probe
	if decode(r, &p) != nil {
		fail(w, 400, "bad request")
		return
	}
	if err := probe.Validate(&p); err != nil {
		fail(w, 400, err.Error())
		return
	}
	action := "probe_create"
	if id := pathID(r); id > 0 {
		var old model.Probe
		if a.db.First(&old, id).Error != nil {
			fail(w, 404, "监控不存在")
			return
		}
		p.ID, p.CreatedAt = old.ID, old.CreatedAt
		p.LastCheckAt, p.LastOK, p.LastLatencyMs, p.LastCode, p.LastError = old.LastCheckAt, old.LastOK, old.LastLatencyMs, old.LastCode, old.LastError
		if p.Target == old.Target {
			p.CertExpireAt, p.CertIssuer = old.CertExpireAt, old.CertIssuer
		}
		a.db.Save(&p)
		action = "probe_update"
		if !p.Enabled || p.Target != old.Target {
			a.probes.Forget(p.ID)
		}
	} else {
		a.db.Create(&p)
	}
	a.probes.Reschedule(p.ID)
	a.audit(r, c, action, p.Name, map[string]any{"id": p.ID, "type": p.Type, "target": p.Target, "enabled": p.Enabled})
	ok(w, p)
}

func (a *API) deleteProbe(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var p model.Probe
	if a.db.First(&p, pathID(r)).Error != nil {
		fail(w, 404, "监控不存在")
		return
	}
	a.probes.Forget(p.ID)
	a.db.Delete(&p)
	a.db.Where("probe_id = ?", p.ID).Delete(&model.ProbeResult{})
	a.audit(r, c, "probe_delete", p.Name, nil)
	ok(w, map[string]bool{"ok": true})
}

func (a *API) checkProbe(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var p model.Probe
	if a.db.First(&p, pathID(r)).Error != nil {
		fail(w, 404, "监控不存在")
		return
	}
	ok(w, a.probes.CheckNow(&p))
}

func (a *API) probeResults(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if hours <= 0 || hours > 24*7 {
		hours = 24
	}
	var res []model.ProbeResult
	a.db.Where("probe_id = ? AND ts >= ?", pathID(r), time.Now().Add(-time.Duration(hours)*time.Hour)).Order("ts").Limit(20000).Find(&res)
	ok(w, res)
}
