// Package cron runs scheduled tasks (BT 计划任务) on managed servers through
// their agents: shell scripts, directory / MySQL backups and URL checks.
package cron

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/alert"
	"github.com/cloudops/cloudops/internal/hub"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/proto"
	"github.com/cloudops/cloudops/internal/settings"
	"github.com/cloudops/cloudops/internal/vault"
	rcron "github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

const (
	keepRuns     = 300      // run history kept per task
	maxOutput    = 64 << 10 // stored output per run
	parallelRuns = 5        // servers executed concurrently per task
)

var parser = rcron.NewParser(rcron.Minute | rcron.Hour | rcron.Dom | rcron.Month | rcron.Dow | rcron.Descriptor)

// Validate checks a 5-field cron expression (or @daily / @every 1h).
func Validate(spec string) error {
	if _, err := parser.Parse(strings.TrimSpace(spec)); err != nil {
		return fmt.Errorf("执行周期格式错误: %v", err)
	}
	return nil
}

// NextRuns previews the next n fire times of spec in loc.
func NextRuns(spec string, n int, loc *time.Location) []time.Time {
	sch, err := parser.Parse(strings.TrimSpace(spec))
	if err != nil {
		return nil
	}
	out := []time.Time{}
	t := time.Now().In(loc)
	for i := 0; i < n; i++ {
		t = sch.Next(t)
		if t.IsZero() {
			break
		}
		out = append(out, t)
	}
	return out
}

func ParseIDs(s string) []uint {
	out := []uint{}
	seen := map[uint]bool{}
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		if n, err := strconv.Atoi(f); err == nil && n > 0 && !seen[uint(n)] {
			seen[uint(n)] = true
			out = append(out, uint(n))
		}
	}
	return out
}

type Scheduler struct {
	db    *gorm.DB
	hub   *hub.Hub
	vault *vault.Vault
	set   *settings.Store
	c     *rcron.Cron
	loc   *time.Location

	mu      sync.Mutex
	entries map[uint]rcron.EntryID
	running map[uint]bool
}

func New(db *gorm.DB, h *hub.Hub, v *vault.Vault, s *settings.Store) *Scheduler {
	loc, _ := s.Location()
	return &Scheduler{db: db, hub: h, vault: v, set: s, loc: loc, c: rcron.New(rcron.WithParser(parser), rcron.WithLocation(loc)),
		entries: map[uint]rcron.EntryID{}, running: map[uint]bool{}}
}

// Location is the zone cron expressions are evaluated in.
func (s *Scheduler) Location() *time.Location {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loc
}

// SetLocation re-schedules every task in a new zone (系统设置 → 时区).
func (s *Scheduler) SetLocation(loc *time.Location) {
	s.mu.Lock()
	old := s.c
	s.c = rcron.New(rcron.WithParser(parser), rcron.WithLocation(loc))
	s.loc = loc
	s.entries = map[uint]rcron.EntryID{}
	s.mu.Unlock()
	<-old.Stop().Done()
	var tasks []model.CronTask
	s.db.Where("enabled = ?", true).Find(&tasks)
	for i := range tasks {
		s.Reload(&tasks[i])
	}
	s.mu.Lock()
	s.c.Start()
	s.mu.Unlock()
	log.Printf("scheduler: time zone set to %s, %d task(s) rescheduled", loc, len(tasks))
}

// Start marks runs interrupted by a restart as failed and schedules all enabled tasks.
func (s *Scheduler) Start() {
	now := time.Now()
	s.db.Model(&model.CronRun{}).Where("status = ?", "running").
		Updates(map[string]any{"status": "failed", "ended_at": &now, "output": "平台重启，执行被中断"})
	s.db.Model(&model.CronTask{}).Where("last_status = ?", "running").Update("last_status", "failed")
	var tasks []model.CronTask
	s.db.Where("enabled = ?", true).Find(&tasks)
	for i := range tasks {
		s.Reload(&tasks[i])
	}
	s.mu.Lock()
	s.c.Start()
	s.mu.Unlock()
	log.Printf("scheduler: %d task(s) scheduled (time zone %s)", len(tasks), s.loc)
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	c := s.c
	s.mu.Unlock()
	<-c.Stop().Done()
}

// Reload (re)schedules one task after it was created, edited or toggled.
func (s *Scheduler) Reload(t *model.CronTask) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.entries[t.ID]; ok {
		s.c.Remove(id)
		delete(s.entries, t.ID)
	}
	if !t.Enabled {
		return
	}
	taskID := t.ID
	id, err := s.c.AddFunc(t.Spec, func() { s.RunAsync(taskID, "schedule") })
	if err != nil {
		log.Printf("scheduler: task %d: %v", t.ID, err)
		return
	}
	s.entries[t.ID] = id
}

func (s *Scheduler) Remove(id uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entries[id]; ok {
		s.c.Remove(e)
		delete(s.entries, id)
	}
}

// NextRun returns the scheduled next fire time (nil when not scheduled).
func (s *Scheduler) NextRun(id uint) *time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[id]
	if !ok {
		return nil
	}
	n := s.c.Entry(e).Next
	if n.IsZero() {
		return nil
	}
	return &n
}

func (s *Scheduler) Running(id uint) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[id]
}

// RunAsync executes a task in the background; overlapping runs are skipped.
func (s *Scheduler) RunAsync(id uint, trigger string) error {
	s.mu.Lock()
	if s.running[id] {
		s.mu.Unlock()
		return errors.New("任务正在执行中")
	}
	s.running[id] = true
	s.mu.Unlock()
	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.running, id)
			s.mu.Unlock()
		}()
		var t model.CronTask
		if s.db.First(&t, id).Error != nil {
			return
		}
		s.run(t, trigger)
	}()
	return nil
}

type outcome struct {
	status string
	exit   int
	output string
}

func (s *Scheduler) run(t model.CronTask, trigger string) {
	start := time.Now()
	s.db.Model(&t).Updates(map[string]any{"last_run_at": &start, "last_status": "running"})
	ids := ParseIDs(t.ServerIDs)
	var servers []model.Server
	if len(ids) > 0 {
		s.db.Where("id IN ?", ids).Find(&servers)
	}
	if len(servers) == 0 && !(t.Type == model.TaskURL && len(ids) == 0) {
		s.finish(t, "failed", []string{"没有可执行的目标服务器"})
		return
	}
	if len(servers) == 0 { // URL task run from the platform itself
		servers = []model.Server{{Name: "平台"}}
	}
	var mu sync.Mutex
	failed, okCount := []string{}, 0
	sem := make(chan struct{}, parallelRuns)
	var wg sync.WaitGroup
	for i := range servers {
		srv := servers[i]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			r := model.CronRun{TaskID: t.ID, TaskName: t.Name, ServerID: srv.ID, ServerName: srv.Name, Trigger: trigger, StartedAt: time.Now(), Status: "running"}
			s.db.Create(&r)
			o := s.execOn(&t, &srv)
			end := time.Now()
			if len(o.output) > maxOutput {
				o.output = o.output[:maxOutput] + "\n...[输出过长，已截断]"
			}
			s.db.Model(&r).Updates(map[string]any{"status": o.status, "exit_code": o.exit, "output": o.output, "ended_at": &end})
			mu.Lock()
			if o.status == "success" {
				okCount++
			} else {
				failed = append(failed, fmt.Sprintf("%s：%s", srv.Name, firstLine(o.output)))
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	status := "success"
	if len(failed) > 0 {
		status = "partial"
		if okCount == 0 {
			status = "failed"
		}
	}
	s.finish(t, status, failed)
}

func (s *Scheduler) finish(t model.CronTask, status string, failed []string) {
	s.db.Model(&model.CronTask{}).Where("id = ?", t.ID).Update("last_status", status)
	if status != "success" && t.NotifyFail {
		detail := strings.Join(failed, "\n")
		if len(failed) > 5 {
			detail = strings.Join(failed[:5], "\n") + fmt.Sprintf("\n…等 %d 台", len(failed))
		}
		go alert.NotifyAll(s.db, fmt.Sprintf("[告警] 计划任务失败 · %s\n%s", t.Name, detail))
	}
	// keep the newest keepRuns runs of this task
	var cutoff model.CronRun
	if s.db.Where("task_id = ?", t.ID).Order("id DESC").Offset(keepRuns).Limit(1).Find(&cutoff); cutoff.ID > 0 {
		s.db.Where("task_id = ? AND id <= ?", t.ID, cutoff.ID).Delete(&model.CronRun{})
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120]) + "…"
	}
	return s
}

func (s *Scheduler) timeout(t *model.CronTask, def time.Duration) time.Duration {
	if t.Timeout > 0 {
		return time.Duration(t.Timeout) * time.Second
	}
	return def
}

// BackupDir returns the destination for backups on a server.
func (s *Scheduler) BackupDir(t *model.CronTask, srv *model.Server) string {
	if strings.TrimSpace(t.DestDir) != "" {
		return strings.TrimSpace(t.DestDir)
	}
	if srv.OSType == "windows" {
		return s.set.Get(settings.BackupDirWin)
	}
	return s.set.Get(settings.BackupDirLinux)
}

func (s *Scheduler) op(srv *model.Server, name string, args any, timeout time.Duration) (map[string]any, error) {
	if !s.hub.Online(srv.ID) {
		return nil, errors.New("Agent 离线")
	}
	if v := s.hub.AgentVersion(srv.ID); !proto.VersionAtLeast(v, proto.MinOpsVersion) {
		return nil, fmt.Errorf("Agent 版本 %s 过低，需 %s 以上，请先升级 Agent", v, proto.MinOpsVersion)
	}
	raw, err := s.hub.Op(srv.ID, name, args, timeout)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out, nil
}

func (s *Scheduler) execOn(t *model.CronTask, srv *model.Server) outcome {
	prefix := fmt.Sprintf("cloudops_task%d", t.ID)
	switch t.Type {
	case model.TaskShell:
		if !s.hub.Online(srv.ID) {
			return outcome{"failed", -1, "Agent 离线"}
		}
		res, err := s.hub.Exec(srv.ID, t.Script, s.timeout(t, time.Hour))
		if err != nil {
			return outcome{"failed", -1, err.Error()}
		}
		out := res.Output
		if res.Error != "" {
			out = strings.TrimSpace(out + "\n" + res.Error)
		}
		if res.ExitCode != 0 {
			return outcome{"failed", res.ExitCode, out}
		}
		return outcome{"success", 0, out}
	case model.TaskBackupDir:
		dest := s.BackupDir(t, srv)
		r, err := s.op(srv, "task.backup_dir", map[string]any{"src": t.SrcPath, "dest": dest, "prefix": prefix, "keep": t.Keep}, s.timeout(t, 2*time.Hour))
		if err != nil {
			return outcome{"failed", 1, err.Error()}
		}
		return outcome{"success", 0, backupSummary(r)}
	case model.TaskBackupMySQL:
		var cr model.Credential
		if t.CredentialID == 0 || s.db.First(&cr, t.CredentialID).Error != nil {
			return outcome{"failed", 1, "数据库凭据不存在，请在任务中重新选择"}
		}
		pw, err := s.vault.Decrypt(cr.SecretEnc, cr.DEKEnc)
		if err != nil {
			return outcome{"failed", 1, "凭据解密失败"}
		}
		dest := s.BackupDir(t, srv)
		args := map[string]any{"host": t.DBHost, "port": t.DBPort, "user": cr.Username, "password": pw, "db": t.DBName,
			"dest": dest, "prefix": prefix, "keep": t.Keep, "timeout": int(s.timeout(t, 2*time.Hour).Seconds())}
		r, err := s.op(srv, "task.backup_mysql", args, s.timeout(t, 2*time.Hour)+time.Minute)
		if err != nil {
			return outcome{"failed", 1, err.Error()}
		}
		return outcome{"success", 0, backupSummary(r)}
	case model.TaskURL:
		to := s.timeout(t, time.Minute)
		if srv.ID == 0 {
			return fetchURL(t.URL, to)
		}
		r, err := s.op(srv, "task.url", map[string]any{"url": t.URL, "timeout": int(to.Seconds())}, to+10*time.Second)
		if err != nil {
			return outcome{"failed", 1, err.Error()}
		}
		return outcome{"success", 0, fmt.Sprintf("HTTP %v，耗时 %v ms\n%v", r["status"], r["ms"], r["body"])}
	}
	return outcome{"failed", 1, "未知任务类型: " + t.Type}
}

func backupSummary(r map[string]any) string {
	size, _ := r["size"].(float64)
	sec, _ := r["seconds"].(float64)
	s := fmt.Sprintf("备份完成：%v\n大小 %s，耗时 %.0f 秒", r["file"], human(size), sec)
	if rm, ok := r["removed"].([]any); ok && len(rm) > 0 {
		names := []string{}
		for _, x := range rm {
			names = append(names, fmt.Sprint(x))
		}
		s += fmt.Sprintf("\n按保留份数清理旧备份 %d 个：%s", len(rm), strings.Join(names, "、"))
	}
	return s
}

func human(n float64) string {
	for _, u := range []string{"B", "KB", "MB", "GB"} {
		if n < 1024 {
			return fmt.Sprintf("%.1f %s", n, u)
		}
		n /= 1024
	}
	return fmt.Sprintf("%.1f TB", n)
}

func fetchURL(url string, timeout time.Duration) outcome {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return outcome{"failed", 1, err.Error()}
	}
	req.Header.Set("User-Agent", "CloudOps-Cron/"+proto.Version)
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return outcome{"failed", 1, err.Error()}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	out := fmt.Sprintf("HTTP %d，耗时 %d ms\n%s", resp.StatusCode, time.Since(start).Milliseconds(), body)
	if resp.StatusCode >= 400 {
		return outcome{"failed", resp.StatusCode, out}
	}
	return outcome{"success", 0, out}
}
