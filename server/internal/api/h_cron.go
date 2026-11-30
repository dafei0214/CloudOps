package api

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/cron"
	"github.com/cloudops/cloudops/internal/model"
)

type cronView struct {
	model.CronTask
	NextRunAt *time.Time `json:"next_run_at"`
	Running   bool       `json:"running"`
}

func isAbsPath(p string) bool {
	return strings.HasPrefix(p, "/") || (len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/'))
}

func (a *API) validateCron(t *model.CronTask) error {
	t.Name = strings.TrimSpace(t.Name)
	t.Spec = strings.TrimSpace(t.Spec)
	if t.Name == "" {
		return errors.New("请填写任务名称")
	}
	if err := cron.Validate(t.Spec); err != nil {
		return err
	}
	ids := cron.ParseIDs(t.ServerIDs)
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(int(id))
	}
	t.ServerIDs = strings.Join(parts, ",")
	if len(ids) == 0 && t.Type != model.TaskURL {
		return errors.New("请选择至少一台服务器")
	}
	if t.Keep <= 0 {
		t.Keep = 7
	}
	if t.Keep > 365 {
		t.Keep = 365
	}
	if t.Timeout < 0 || t.Timeout > 86400 {
		return errors.New("超时时间应为 0–86400 秒（0 = 默认）")
	}
	if d := strings.TrimSpace(t.DestDir); d != "" && !isAbsPath(d) {
		return errors.New("备份目录必须是绝对路径")
	}
	switch t.Type {
	case model.TaskShell:
		if strings.TrimSpace(t.Script) == "" {
			return errors.New("请填写脚本内容")
		}
	case model.TaskBackupDir:
		if !isAbsPath(strings.TrimSpace(t.SrcPath)) {
			return errors.New("请填写要备份的目录（绝对路径）")
		}
	case model.TaskBackupMySQL:
		var cr model.Credential
		if t.CredentialID == 0 || a.db.First(&cr, t.CredentialID).Error != nil {
			return errors.New("请从保险箱选择数据库凭据")
		}
		if strings.TrimSpace(t.DBName) == "" {
			t.DBName = "*"
		}
		if t.DBHost == "" {
			t.DBHost = "127.0.0.1"
		}
		if t.DBPort == 0 {
			t.DBPort = 3306
		}
	case model.TaskURL:
		u, err := url.Parse(strings.TrimSpace(t.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("URL 必须以 http:// 或 https:// 开头")
		}
	default:
		return errors.New("未知任务类型")
	}
	return nil
}

func (a *API) listCron(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var tasks []model.CronTask
	a.db.Order("id").Find(&tasks)
	out := make([]cronView, len(tasks))
	for i, t := range tasks {
		out[i] = cronView{CronTask: t, NextRunAt: a.sched.NextRun(t.ID), Running: a.sched.Running(t.ID)}
	}
	ok(w, out)
}

func (a *API) saveCron(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	var t model.CronTask
	if decode(r, &t) != nil {
		fail(w, 400, "bad request")
		return
	}
	if err := a.validateCron(&t); err != nil {
		fail(w, 400, err.Error())
		return
	}
	action := "cron_create"
	if id := pathID(r); id > 0 {
		var old model.CronTask
		if a.db.First(&old, id).Error != nil {
			fail(w, 404, "任务不存在")
			return
		}
		t.ID, t.CreatedAt, t.CreatedBy, t.LastRunAt, t.LastStatus = old.ID, old.CreatedAt, old.CreatedBy, old.LastRunAt, old.LastStatus
		a.db.Save(&t)
		action = "cron_update"
	} else {
		t.CreatedBy = c.User
		a.db.Create(&t)
	}
	a.sched.Reload(&t)
	a.audit(r, c, action, t.Name, map[string]any{"id": t.ID, "type": t.Type, "spec": t.Spec, "servers": t.ServerIDs, "enabled": t.Enabled})
	ok(w, t)
}

func (a *API) toggleCron(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var t model.CronTask
	if a.db.First(&t, pathID(r)).Error != nil {
		fail(w, 404, "任务不存在")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if decode(r, &req) != nil {
		fail(w, 400, "bad request")
		return
	}
	t.Enabled = req.Enabled
	a.db.Model(&t).Update("enabled", t.Enabled)
	a.sched.Reload(&t)
	a.audit(r, c, "cron_update", t.Name, map[string]any{"enabled": t.Enabled})
	ok(w, t)
}

func (a *API) deleteCron(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var t model.CronTask
	if a.db.First(&t, pathID(r)).Error != nil {
		fail(w, 404, "任务不存在")
		return
	}
	a.sched.Remove(t.ID)
	a.db.Delete(&t)
	a.db.Where("task_id = ?", t.ID).Delete(&model.CronRun{})
	a.audit(r, c, "cron_delete", t.Name, nil)
	ok(w, map[string]bool{"ok": true})
}

func (a *API) runCron(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var t model.CronTask
	if a.db.First(&t, pathID(r)).Error != nil {
		fail(w, 404, "任务不存在")
		return
	}
	if err := a.sched.RunAsync(t.ID, "manual"); err != nil {
		fail(w, 409, err.Error())
		return
	}
	a.audit(r, c, "cron_run", t.Name, nil)
	ok(w, map[string]bool{"ok": true})
}

func (a *API) cronRuns(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 300 {
		limit = 50
	}
	var runs []model.CronRun
	a.db.Omit("output").Where("task_id = ?", pathID(r)).Order("id DESC").Limit(limit).Find(&runs)
	ok(w, runs)
}

func (a *API) cronRun(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var run model.CronRun
	if a.db.First(&run, pathID(r)).Error != nil {
		fail(w, 404, "记录不存在")
		return
	}
	ok(w, run)
}

func (a *API) cronPreview(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req struct {
		Spec string `json:"spec"`
	}
	if decode(r, &req) != nil {
		fail(w, 400, "bad request")
		return
	}
	if err := cron.Validate(req.Spec); err != nil {
		fail(w, 400, err.Error())
		return
	}
	ok(w, map[string]any{"next": cron.NextRuns(req.Spec, 5, a.sched.Location())})
}
