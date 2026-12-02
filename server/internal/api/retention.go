package api

import (
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/settings"
)

// RetentionResult counts what one cleanup pass removed.
type RetentionResult struct {
	Audit, Commands, Exec, Recordings int64
	Freed                             int64 // bytes of recordings deleted
}

// applyRetention deletes audit data and recordings older than the configured
// number of days (0 = keep forever). Session rows stay: only their command
// logs and recording files go, so who-connected-where history is never lost
// before the audit window itself expires.
// keepDays reads a retention setting where 0 explicitly means "forever"
// (Store.Int treats 0 as unset).
func (a *API) keepDays(key string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(a.set.Get(key)))
	if err != nil || n < 0 {
		return def
	}
	return n
}

func (a *API) applyRetention(now time.Time) RetentionResult {
	var res RetentionResult
	if days := a.keepDays(settings.AuditKeepDays, 365); days > 0 {
		cut := now.AddDate(0, 0, -days)
		res.Audit = a.db.Where("ts < ?", cut).Delete(&model.AuditLog{}).RowsAffected
		res.Commands = a.db.Where("ts < ?", cut).Delete(&model.CommandLog{}).RowsAffected
		res.Exec = a.db.Unscoped().Where("created_at < ?", cut).Delete(&model.ExecRecord{}).RowsAffected
		a.db.Unscoped().Where("created_at < ? AND status NOT IN ?", cut, []string{"pending", "approved"}).Delete(&model.AccessRequest{})
	}
	if days := a.keepDays(settings.RecordKeepDays, 180); days > 0 {
		cut := now.AddDate(0, 0, -days)
		root := filepath.Clean(a.recDir()) + string(filepath.Separator)
		var ss []model.Session
		a.db.Select("id", "recording_path").Where("started_at < ? AND recording_path <> ''", cut).Find(&ss)
		for _, s := range ss {
			p := filepath.Clean(s.RecordingPath)
			if strings.HasPrefix(p, root) {
				if st, err := os.Stat(p); err == nil {
					if os.Remove(p) == nil {
						res.Freed += st.Size()
					}
				}
			}
			a.db.Model(&model.Session{}).Where("id = ?", s.ID).Update("recording_path", "")
			res.Recordings++
		}
	}
	return res
}

func (a *API) retentionLoop() {
	run := func() {
		r := a.applyRetention(time.Now())
		if r.Audit+r.Commands+r.Exec+r.Recordings > 0 {
			log.Printf("retention: removed %d audit logs, %d command logs, %d exec records, %d recordings (%d MB)",
				r.Audit, r.Commands, r.Exec, r.Recordings, r.Freed>>20)
		}
	}
	time.Sleep(time.Minute) // let startup finish
	run()
	for range time.Tick(6 * time.Hour) {
		run()
	}
}
